package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	backendPort  = 8080
	webPort      = 3000
	postgresPort = 5432
	postgresDB   = "multica"
	postgresUser = "multica"

	secretHashAnnotation = "multica-operator.dev/secret-hash"
)

// ServerReconciler renders a MulticaServer into Deployments, Services, and
// PersistentVolumeClaims, or checks the connection to an external one.
type ServerReconciler struct{ apiReconciler }

// NewServerReconciler returns a ServerReconciler.
func NewServerReconciler(mgr ctrl.Manager) *ServerReconciler {
	return &ServerReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaservers,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaservers/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaservers/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=create
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update

// Reconcile renders the installation and reports Ready once every Deployment
// is available, or, for an external server, once its admin token
// authenticates.
func (r *ServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaServer{}, "", r.apply, nil)
}

func (r *ServerReconciler) apply(ctx context.Context, srv *v1alpha1.MulticaServer) error {
	ref := adminTokenRef(srv)
	ref.Key = ref.KeyOr(v1alpha1.SecretDataToken)
	srv.Status.AdminTokenSecretRef = &ref
	u := fmt.Sprintf("http://%s.%s.svc:%d", srv.Name, srv.Namespace, backendPort)
	public := srv.Spec.PublicURL
	if ext := srv.Spec.External; ext != nil {
		u = strings.TrimRight(ext.URL, "/")
		public = u
	}
	// Once Ready, the URLs are kept through outages and rollouts, so
	// dependents do not flap; each is dropped only when it changes.
	if srv.Status.ServiceURL != u {
		srv.Status.ServiceURL = ""
	}
	if srv.Status.PublicURL != public {
		srv.Status.PublicURL = ""
	}
	if srv.Spec.External != nil {
		srv.Status.AdminUserID = ""
		return r.connect(ctx, srv, u)
	}
	return r.deploy(ctx, srv, u)
}

// connect checks that an external server at u accepts its admin token.
func (r *ServerReconciler) connect(ctx context.Context, srv *v1alpha1.MulticaServer, u string) error {
	token, err := adminToken(ctx, r.Client, srv)
	if err != nil {
		return err
	}
	if _, err := r.NewClient(multicaapi.Config{BaseURL: u, Token: token}).ListWorkspaces(ctx); err != nil {
		return err
	}
	srv.Status.ServiceURL, srv.Status.PublicURL = u, u
	return nil
}

func (r *ServerReconciler) deploy(ctx context.Context, srv *v1alpha1.MulticaServer, u string) error {
	env, hash, err := backendEnv(ctx, r.Client, srv)
	if err != nil {
		return err
	}

	var deployments []*appsv1.Deployment
	if pg := srv.Spec.Postgres; pg != nil {
		if err := r.applyClaim(ctx, srv, "postgres", pg.Storage); err != nil {
			return err
		}
		d, err := r.applyDeployment(ctx, srv, postgresDeployment(srv))
		if err != nil {
			return err
		}
		deployments = append(deployments, d)
		if err := r.applyService(ctx, srv, "postgres", servicePort("postgres", postgresPort)); err != nil {
			return err
		}
	}
	if u := srv.Spec.Uploads; u != nil {
		if err := r.applyClaim(ctx, srv, "uploads", *u); err != nil {
			return err
		}
	}
	d, err := r.applyDeployment(ctx, srv, backendDeployment(srv, hash))
	if err != nil {
		return err
	}
	deployments = append(deployments, d)
	ports := []corev1.ServicePort{servicePort("http", backendPort)}
	if m := srv.Spec.Metrics; m != nil {
		ports = append(ports, servicePort("metrics", m.Port))
	}
	if err := r.applyService(ctx, srv, "backend", ports...); err != nil {
		return err
	}
	if srv.Spec.Web != nil {
		d, err := r.applyDeployment(ctx, srv, webDeployment(srv))
		if err != nil {
			return err
		}
		deployments = append(deployments, d)
		if err := r.applyService(ctx, srv, "web", servicePort("http", webPort)); err != nil {
			return err
		}
	}

	for _, d := range deployments {
		if !available(d) {
			return parked(v1alpha1.ReasonPending, 0, "Deployment %q is not available yet", d.Name)
		}
	}
	srv.Status.ServiceURL, srv.Status.PublicURL = u, srv.Spec.PublicURL
	return r.bootstrap(ctx, srv, env)
}

// adminTokenRef selects the Secret key holding a server's admin token. An
// unset key means "token".
func adminTokenRef(srv *v1alpha1.MulticaServer) v1alpha1.KeySelector {
	switch {
	case srv.Spec.External != nil:
		return srv.Spec.External.AdminTokenSecretRef
	case srv.Spec.AdminTokenSecretRef != nil:
		return *srv.Spec.AdminTokenSecretRef
	}
	return v1alpha1.KeySelector{Name: srv.Name + "-admin"}
}

// bootstrap creates the operator's account and its admin token Secret, unless
// the Secret exists. The account's earlier tokens are revoked, as no Secret
// holds them.
func (r *ServerReconciler) bootstrap(ctx context.Context, srv *v1alpha1.MulticaServer, env map[string]string) error {
	ref := adminTokenRef(srv)
	admin := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: srv.Namespace}}
	if err := r.Get(ctx, client.ObjectKeyFromObject(admin), admin); err == nil {
		return r.stampAdmin(ctx, srv, admin)
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	u, err := databaseURL(srv, env)
	if err != nil {
		return err
	}
	p := r.NewProvisioner(u)
	var email, name string
	if a := srv.Spec.AdminAccount; a != nil {
		email, name = a.Email, a.Name
	}
	if email == "" {
		email = "operator@multica-operator.invalid"
	}
	if name == "" {
		name = "multica-operator"
	}
	userID, err := p.EnsureUser(ctx, email, name)
	if err != nil {
		return provisionError(err)
	}
	srv.Status.AdminUserID = userID
	if err := p.RevokeTokens(ctx, userID); err != nil {
		return provisionError(err)
	}
	t, err := p.CreateToken(ctx, userID, "multica-operator", 0)
	if err != nil {
		return provisionError(err)
	}
	admin.Labels = map[string]string{"app.kubernetes.io/managed-by": "multica-operator"}
	admin.Annotations = map[string]string{v1alpha1.TokenIDAnnotation: t.ID}
	applyTemplate(&admin.ObjectMeta, srv.Spec.AdminTokenSecretTemplate)
	admin.Data = map[string][]byte{ref.KeyOr(v1alpha1.SecretDataToken): []byte(t.Value)}
	if err := controllerutil.SetControllerReference(srv, admin, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, admin); err != nil {
		_ = p.RevokeToken(ctx, t.ID)
		return err
	}
	return nil
}

// stampAdmin keeps the template on an admin Secret the operator created.
func (r *ServerReconciler) stampAdmin(ctx context.Context, srv *v1alpha1.MulticaServer, admin *corev1.Secret) error {
	if foreign(admin, srv) {
		return nil
	}
	labels, annotations := maps.Clone(admin.Labels), maps.Clone(admin.Annotations)
	applyTemplate(&admin.ObjectMeta, srv.Spec.AdminTokenSecretTemplate)
	if maps.Equal(labels, admin.Labels) && maps.Equal(annotations, admin.Annotations) {
		return nil
	}
	return r.Update(ctx, admin)
}

func available(d *appsv1.Deployment) bool {
	want := ptr.Deref(d.Spec.Replicas, 1)
	return want > 0 && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas >= want
}

// backendEnv resolves the backend's environment as the kubelet does: the
// secretRef Secret, then each env entry in order. hash covers the Secret data
// it read, so a change rolls the backend.
func backendEnv(ctx context.Context, c client.Reader, srv *v1alpha1.MulticaServer) (env map[string]string, hash string, err error) {
	secrets := map[string]*corev1.Secret{}
	get := func(name string) (*corev1.Secret, error) {
		if s, ok := secrets[name]; ok {
			return s, nil
		}
		s := &corev1.Secret{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: srv.Namespace, Name: name}, s); err != nil {
			if !apierrors.IsNotFound(err) {
				return nil, err
			}
			s = nil
		}
		secrets[name] = s
		return s, nil
	}
	name := secretRefName(srv)
	secret, err := get(name)
	if err != nil {
		return nil, "", err
	}
	if secret == nil {
		return nil, "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "Secret %q not found", name)
	}
	env = map[string]string{}
	for k, v := range secret.Data {
		env[k] = string(v)
	}
	refs := map[string][]byte{}
	for _, v := range backendEnvVars(srv) {
		switch {
		case v.ValueFrom == nil:
			env[v.Name] = expand(v.Value, env)
		case v.ValueFrom.SecretKeyRef != nil:
			ref := v.ValueFrom.SecretKeyRef
			s, err := get(ref.Name)
			if err != nil {
				return nil, "", err
			}
			var val []byte
			ok := false
			if s != nil {
				val, ok = s.Data[ref.Key]
			}
			if !ok {
				if ptr.Deref(ref.Optional, false) {
					delete(env, v.Name)
					continue
				}
				return nil, "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "env %s: Secret %q has no key %q", v.Name, ref.Name, ref.Key)
			}
			env[v.Name] = string(val)
			refs[ref.Name+"/"+ref.Key] = val
		default:
			// The operator does not read ConfigMap, field, or resource values.
			delete(env, v.Name)
		}
	}
	return env, hashOf(secret.Data, refs), nil
}

// secretRefName is the name of the backend's environment Secret.
func secretRefName(srv *v1alpha1.MulticaServer) string {
	if srv.Spec.SecretRef == nil {
		return ""
	}
	return srv.Spec.SecretRef.Name
}

// expand replaces $(VAR) references with values from env as the kubelet does:
// $$ escapes a $, and undefined references are left as written.
func expand(s string, env map[string]string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch s[i+1] {
		case '$':
			b.WriteByte('$')
			i++
		case '(':
			end := strings.IndexByte(s[i+2:], ')')
			if end < 0 {
				b.WriteByte('$')
				continue
			}
			ref := s[i : i+3+end]
			if v, ok := env[ref[2:len(ref)-1]]; ok {
				b.WriteString(v)
			} else {
				b.WriteString(ref)
			}
			i += 2 + end
		default:
			b.WriteByte('$')
		}
	}
	return b.String()
}

// databaseURL returns the URL of a MulticaServer's database, given the
// backend's environment.
func databaseURL(srv *v1alpha1.MulticaServer, env map[string]string) (string, error) {
	if srv.Spec.Postgres == nil {
		if u := env["DATABASE_URL"]; u != "" {
			return u, nil
		}
		return "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "neither Secret %q nor env sets DATABASE_URL", secretRefName(srv))
	}
	password := env["POSTGRES_PASSWORD"]
	if password == "" {
		return "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "Secret %q has no POSTGRES_PASSWORD", secretRefName(srv))
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(postgresUser, password),
		Host:     fmt.Sprintf("%s.%s.svc:%d", componentName(srv, "postgres"), srv.Namespace, postgresPort),
		Path:     postgresDB,
		RawQuery: "sslmode=disable",
	}
	return u.String(), nil
}

func hashOf(data ...map[string][]byte) string {
	b, _ := json.Marshal(data)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func componentName(srv *v1alpha1.MulticaServer, component string) string {
	if component == "backend" {
		return srv.Name
	}
	return srv.Name + "-" + component
}

func componentLabels(srv *v1alpha1.MulticaServer, component string) map[string]string {
	return map[string]string{
		"app.kubernetes.io/name":       "multica",
		"app.kubernetes.io/instance":   srv.Name,
		"app.kubernetes.io/component":  component,
		"app.kubernetes.io/managed-by": "multica-operator",
	}
}

func (r *ServerReconciler) applyDeployment(ctx context.Context, srv *v1alpha1.MulticaServer, desired *appsv1.Deployment) (*appsv1.Deployment, error) {
	d := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: desired.Name, Namespace: srv.Namespace}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, d, func() error {
		d.Labels = desired.Labels
		d.Spec = desired.Spec
		return controllerutil.SetControllerReference(srv, d, r.Scheme)
	})
	return d, err
}

func servicePort(name string, port int32) corev1.ServicePort {
	return corev1.ServicePort{Name: name, Port: port, TargetPort: intstr.FromInt32(port), Protocol: corev1.ProtocolTCP}
}

func (r *ServerReconciler) applyService(ctx context.Context, srv *v1alpha1.MulticaServer, component string, ports ...corev1.ServicePort) error {
	svc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: componentName(srv, component), Namespace: srv.Namespace}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, svc, func() error {
		svc.Labels = componentLabels(srv, component)
		svc.Spec.Selector = componentLabels(srv, component)
		svc.Spec.Ports = ports
		return controllerutil.SetControllerReference(srv, svc, r.Scheme)
	})
	return err
}

// applyClaim leaves claims unowned so data outlives the MulticaServer.
func (r *ServerReconciler) applyClaim(ctx context.Context, srv *v1alpha1.MulticaServer, component string, s v1alpha1.MulticaStorageSpec) error {
	size := s.Size
	if size.IsZero() {
		size = resource.MustParse("10Gi")
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      componentName(srv, component),
			Namespace: srv.Namespace,
			Labels:    componentLabels(srv, component),
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: s.StorageClassName,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: size},
			},
		},
	}
	err := r.Create(ctx, pvc)
	if err == nil {
		r.Recorder.Eventf(srv, pvc, corev1.EventTypeNormal, "ClaimCreated", "Create",
			"PersistentVolumeClaim %s is kept when the MulticaServer is deleted", pvc.Name)
	}
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

func deployment(srv *v1alpha1.MulticaServer, component string, replicas *int32, annotations map[string]string, pod corev1.PodSpec) *appsv1.Deployment {
	labels := componentLabels(srv, component)
	// The upstream images run as root, so only these restrictions apply.
	pod.AutomountServiceAccountToken = new(false)
	pod.EnableServiceLinks = new(false)
	pod.SecurityContext = &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}}
	caps := &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}
	if component == "postgres" {
		// The entrypoint chowns PGDATA and switches from root to postgres.
		caps.Add = []corev1.Capability{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"}
	}
	for i := range pod.Containers {
		pod.Containers[i].SecurityContext = &corev1.SecurityContext{AllowPrivilegeEscalation: new(false), Capabilities: caps}
	}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: componentName(srv, component), Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: replicas,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			// Single-attach volumes cannot move to a surge pod.
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations},
				Spec:       pod,
			},
		},
	}
}

func httpProbe(path string, port int32) corev1.ProbeHandler {
	return corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: path, Port: intstr.FromInt32(port)}}
}

// backendEnvVars is the backend's env, which follows the secretRef Secret.
func backendEnvVars(srv *v1alpha1.MulticaServer) []corev1.EnvVar {
	env := []corev1.EnvVar{{Name: "PORT", Value: strconv.Itoa(backendPort)}}
	if srv.Spec.Postgres != nil {
		// $(POSTGRES_PASSWORD) expands from the Secret loaded by envFrom.
		env = append(env, corev1.EnvVar{
			Name: "DATABASE_URL",
			Value: fmt.Sprintf("postgres://%s:$(POSTGRES_PASSWORD)@%s:%d/%s?sslmode=disable",
				postgresUser, componentName(srv, "postgres"), postgresPort, postgresDB),
		})
	}
	if u := srv.Spec.PublicURL; u != "" {
		env = append(env, corev1.EnvVar{Name: "MULTICA_APP_URL", Value: u}, corev1.EnvVar{Name: "FRONTEND_ORIGIN", Value: u})
	}
	if m := srv.Spec.Metrics; m != nil {
		env = append(env, corev1.EnvVar{Name: "METRICS_ADDR", Value: fmt.Sprintf(":%d", m.Port)})
	}
	return append(env, srv.Spec.Env...)
}

func backendDeployment(srv *v1alpha1.MulticaServer, secretHash string) *appsv1.Deployment {
	uploads := corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}
	if srv.Spec.Uploads != nil {
		uploads = corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: componentName(srv, "uploads")}}
	}

	ports := []corev1.ContainerPort{{Name: "http", ContainerPort: backendPort}}
	if m := srv.Spec.Metrics; m != nil {
		ports = append(ports, corev1.ContainerPort{Name: "metrics", ContainerPort: m.Port})
	}
	pod := corev1.PodSpec{
		Containers: []corev1.Container{{
			Name:      "backend",
			Image:     srv.Spec.Image,
			Ports:     ports,
			EnvFrom:   []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: secretRefName(srv)}}}},
			Env:       backendEnvVars(srv),
			Resources: ptr.Deref(srv.Spec.Resources, corev1.ResourceRequirements{}),
			// Migrations run before the server listens; allow up to 10 minutes.
			StartupProbe:   &corev1.Probe{ProbeHandler: httpProbe("/healthz", backendPort), PeriodSeconds: 10, FailureThreshold: 60},
			ReadinessProbe: &corev1.Probe{ProbeHandler: httpProbe("/healthz", backendPort), PeriodSeconds: 10},
			// /health ignores PostgreSQL, so a database outage does not restart the API.
			LivenessProbe: &corev1.Probe{ProbeHandler: httpProbe("/health", backendPort), PeriodSeconds: 30},
			VolumeMounts:  []corev1.VolumeMount{{Name: "uploads", MountPath: "/app/data/uploads"}},
		}},
		Volumes: []corev1.Volume{{Name: "uploads", VolumeSource: uploads}},
	}
	return deployment(srv, "backend", srv.Spec.Replicas, map[string]string{secretHashAnnotation: secretHash}, pod)
}

func webDeployment(srv *v1alpha1.MulticaServer) *appsv1.Deployment {
	web := srv.Spec.Web
	env := append([]corev1.EnvVar{
		{Name: "HOSTNAME", Value: "0.0.0.0"},
		{Name: "PORT", Value: strconv.Itoa(webPort)},
		{Name: "REMOTE_API_URL", Value: fmt.Sprintf("http://%s:%d", srv.Name, backendPort)},
	}, web.Env...)
	return deployment(srv, "web", web.Replicas, nil, corev1.PodSpec{
		Containers: []corev1.Container{{
			Name:           "web",
			Image:          web.Image,
			Ports:          []corev1.ContainerPort{{Name: "http", ContainerPort: webPort}},
			Env:            env,
			Resources:      ptr.Deref(web.Resources, corev1.ResourceRequirements{}),
			ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(webPort)}}, PeriodSeconds: 10},
		}},
	})
}

func postgresDeployment(srv *v1alpha1.MulticaServer) *appsv1.Deployment {
	pg := srv.Spec.Postgres
	image := pg.Image
	if image == "" {
		image = "pgvector/pgvector:pg17"
	}
	return deployment(srv, "postgres", ptr.To[int32](1), nil, corev1.PodSpec{
		Containers: []corev1.Container{{
			Name:  "postgres",
			Image: image,
			Ports: []corev1.ContainerPort{{Name: "postgres", ContainerPort: postgresPort}},
			Env: []corev1.EnvVar{
				{Name: "POSTGRES_DB", Value: postgresDB},
				{Name: "POSTGRES_USER", Value: postgresUser},
				{Name: "POSTGRES_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secretRefName(srv)},
					Key:                  "POSTGRES_PASSWORD",
				}}},
				// The volume root may hold lost+found, which initdb rejects.
				{Name: "PGDATA", Value: "/var/lib/postgresql/data/pgdata"},
			},
			Resources: ptr.Deref(pg.Resources, corev1.ResourceRequirements{}),
			ReadinessProbe: &corev1.Probe{
				ProbeHandler:  corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"pg_isready", "-U", postgresUser, "-d", postgresDB}}},
				PeriodSeconds: 5,
			},
			VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/var/lib/postgresql/data"}},
		}},
		Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: componentName(srv, "postgres")},
		}}},
	})
}

// SetupWithManager registers the controller.
func (r *ServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.MulticaServer{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		// A deleted admin Secret is re-bootstrapped right away.
		Owns(&corev1.Secret{}).
		Complete(r)
}
