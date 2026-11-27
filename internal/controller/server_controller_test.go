package controller

import (
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func server(name string) *v1alpha1.MulticaServer {
	return &v1alpha1.MulticaServer{
		ObjectMeta: meta(name),
		Spec:       v1alpha1.MulticaServerSpec{Image: "ghcr.io/multica-ai/multica-backend:v1", SecretRef: &v1alpha1.LocalObjectReference{Name: "multica"}},
	}
}

func serverSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "multica", Namespace: ns},
		Data:       map[string][]byte{"JWT_SECRET": []byte("s"), "POSTGRES_PASSWORD": []byte("p"), "DATABASE_URL": []byte("postgres://db/multica")},
	}
}

func (e *env) markAvailable() {
	e.t.Helper()
	var list appsv1.DeploymentList
	if err := e.c.List(e.t.Context(), &list); err != nil {
		e.t.Fatal(err)
	}
	for i := range list.Items {
		d := &list.Items[i]
		d.Status.ObservedGeneration = d.Generation
		d.Status.AvailableReplicas = ptr.Deref(d.Spec.Replicas, 1)
		if err := e.c.Status().Update(e.t.Context(), d); err != nil {
			e.t.Fatal(err)
		}
	}
}

func env0(c corev1.Container, name string) string {
	for _, v := range c.Env {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

func TestServerRendersBackend(t *testing.T) {
	obj := server("core")
	obj.Spec.Replicas = new(int32(1))
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")

	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonPending)
	if srv.Status.ServiceURL != "" {
		t.Fatal("serviceURL set before the backend is available")
	}

	var d appsv1.Deployment
	e.get("core", &d)
	c := d.Spec.Template.Spec.Containers[0]
	if c.Image != obj.Spec.Image || c.EnvFrom[0].SecretRef.Name != "multica" || env0(c, "DATABASE_URL") != "" {
		t.Fatalf("backend container %+v", c)
	}
	if d.Spec.Template.Spec.Volumes[0].EmptyDir == nil {
		t.Fatal("uploads should default to emptyDir")
	}
	if d.Spec.Strategy.Type != appsv1.RecreateDeploymentStrategyType ||
		c.ReadinessProbe.HTTPGet.Path != "/healthz" || c.LivenessProbe.HTTPGet.Path != "/health" || c.StartupProbe.HTTPGet.Path != "/healthz" {
		t.Fatalf("strategy %s, probes %+v %+v", d.Spec.Strategy.Type, c.ReadinessProbe, c.LivenessProbe)
	}
	if !e.exists("core", &corev1.Service{}) || e.exists("core-postgres", &appsv1.Deployment{}) || e.exists("core-web", &appsv1.Deployment{}) {
		t.Fatal("unexpected set of objects")
	}

	e.markAvailable()
	e.mustReconcile(r, "core")
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonReady)
	if srv.Status.ServiceURL != "http://core.default.svc:8080" {
		t.Fatalf("serviceURL %q", srv.Status.ServiceURL)
	}
}

func TestServerRendersPostgresUploadsAndWeb(t *testing.T) {
	obj := server("core")
	obj.Spec.Postgres = &v1alpha1.MulticaPostgresSpec{Image: "pgvector/pgvector:pg17"}
	obj.Spec.Uploads = &v1alpha1.MulticaStorageSpec{}
	obj.Spec.Web = &v1alpha1.MulticaWebSpec{Image: "ghcr.io/multica-ai/multica-web:v1"}
	obj.Spec.Metrics = &v1alpha1.MulticaMetricsSpec{Port: 9090}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")

	for _, name := range []string{"core", "core-postgres", "core-web"} {
		var d appsv1.Deployment
		e.get(name, &d)
		pod := d.Spec.Template.Spec
		if ptr.Deref(pod.AutomountServiceAccountToken, true) || ptr.Deref(pod.EnableServiceLinks, true) ||
			pod.SecurityContext.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault ||
			ptr.Deref(pod.Containers[0].SecurityContext.AllowPrivilegeEscalation, true) ||
			pod.Containers[0].SecurityContext.Capabilities.Drop[0] != "ALL" ||
			(len(pod.Containers[0].SecurityContext.Capabilities.Add) > 0) != (name == "core-postgres") {
			t.Fatalf("%s pod not hardened: %+v", name, pod)
		}
	}
	var svc corev1.Service
	e.get("core", &svc)
	if len(svc.Spec.Ports) != 2 || svc.Spec.Ports[1].Name != "metrics" || svc.Spec.Ports[1].Port != 9090 {
		t.Fatalf("backend ports %+v", svc.Spec.Ports)
	}
	if got := strings.Count(strings.Join(e.drainEvents(), "\n"), "ClaimCreated"); got != 2 {
		t.Fatalf("%d claim events, want 2", got)
	}

	var backend, web appsv1.Deployment
	e.get("core", &backend)
	if got := env0(backend.Spec.Template.Spec.Containers[0], "METRICS_ADDR"); got != ":9090" {
		t.Fatalf("METRICS_ADDR %q", got)
	}
	if got := env0(backend.Spec.Template.Spec.Containers[0], "DATABASE_URL"); got != "postgres://multica:$(POSTGRES_PASSWORD)@core-postgres:5432/multica?sslmode=disable" {
		t.Fatalf("DATABASE_URL %q", got)
	}
	if backend.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim.ClaimName != "core-uploads" {
		t.Fatal("uploads claim not mounted")
	}
	e.get("core-web", &web)
	if got := env0(web.Spec.Template.Spec.Containers[0], "REMOTE_API_URL"); got != "http://core:8080" {
		t.Fatalf("REMOTE_API_URL %q", got)
	}
	for _, name := range []string{"core-postgres", "core-uploads"} {
		var pvc corev1.PersistentVolumeClaim
		e.get(name, &pvc)
		if len(pvc.OwnerReferences) != 0 {
			t.Fatalf("claim %s must outlive the MulticaServer", name)
		}
	}
	if !e.exists("core-postgres", &corev1.Service{}) || !e.exists("core-web", &corev1.Service{}) {
		t.Fatal("services missing")
	}

	e.markAvailable()
	e.mustReconcile(r, "core")
	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonReady)
}

func TestServerSecretChangeRollsBackend(t *testing.T) {
	e := newEnv(t, server("core"), serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")

	var d appsv1.Deployment
	e.get("core", &d)
	before := d.Spec.Template.Annotations[secretHashAnnotation]

	s := serverSecret()
	e.get("multica", s)
	s.Data["JWT_SECRET"] = []byte("rotated")
	e.update(s)
	e.mustReconcile(r, "core")

	e.get("core", &d)
	if after := d.Spec.Template.Annotations[secretHashAnnotation]; after == before || after == "" {
		t.Fatalf("secret hash %q -> %q", before, after)
	}
}

func TestServerMissingSecret(t *testing.T) {
	e := newEnv(t, server("core"))
	e.mustReconcile(&ServerReconciler{e.base()}, "core")

	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonSecretUnavailable)
	if e.exists("core", &appsv1.Deployment{}) {
		t.Fatal("rendered without the Secret")
	}
}

func TestServerScaledToZeroIsNotReady(t *testing.T) {
	obj := server("core")
	obj.Spec.Replicas = new(int32(0))
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	e.markAvailable()
	e.mustReconcile(r, "core")

	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonPending)
	if srv.Status.ServiceURL != "" {
		t.Fatal("serviceURL published for a backend with no replicas")
	}
}

func TestServerBootstrapsAdminToken(t *testing.T) {
	obj := server("core")
	obj.Spec.Postgres = &v1alpha1.MulticaPostgresSpec{}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	if e.exists("core-admin", &corev1.Secret{}) {
		t.Fatal("bootstrapped before the backend was available")
	}
	e.markAvailable()
	e.mustReconcile(r, "core")
	e.mustReconcile(r, "core")

	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonReady)
	var s corev1.Secret
	e.get("core-admin", &s)
	rec, ok := e.srv.Token(s.Annotations[v1alpha1.TokenIDAnnotation])
	if !ok || rec.Value != string(s.Data[v1alpha1.SecretDataToken]) || rec.UserID != srv.Status.AdminUserID || srv.Status.AdminUserID == "" ||
		srv.Status.AdminTokenSecretRef.Name != "core-admin" {
		t.Fatalf("token %+v, Secret %v, status %+v", rec, s.Data, srv.Status)
	}
	if n := len(e.srv.Requests()); n != 0 {
		t.Fatalf("bootstrap must not call the API, made %d requests", n)
	}

	// A lost Secret is replaced, and the token it held revoked.
	old := rec.ID
	e.delete(&s)
	e.mustReconcile(r, "core")
	e.get("core-admin", &s)
	if rec, _ := e.srv.Token(old); !rec.Revoked {
		t.Fatal("the lost admin token was not revoked")
	}
	if rec, _ := e.srv.Token(s.Annotations[v1alpha1.TokenIDAnnotation]); rec.Revoked || rec.ID == old {
		t.Fatalf("new admin token %+v", rec)
	}
}

func TestServerAdminSecretTemplate(t *testing.T) {
	obj := server("core")
	obj.Spec.AdminTokenSecretTemplate = &v1alpha1.MetadataTemplate{Labels: map[string]string{"mirror": "yes"}}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	e.markAvailable()
	e.mustReconcile(r, "core")

	var s corev1.Secret
	e.get("core-admin", &s)
	if s.Labels["mirror"] != "yes" {
		t.Fatalf("labels %v", s.Labels)
	}

	// A later template change reaches the existing Secret.
	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	srv.Spec.AdminTokenSecretTemplate = nil
	e.update(&srv)
	e.mustReconcile(r, "core")
	e.get("core-admin", &s)
	if _, ok := s.Labels["mirror"]; ok {
		t.Fatalf("stale label kept: %v", s.Labels)
	}
}

func TestServerKeepsURLDuringRollout(t *testing.T) {
	obj := server("core")
	obj.Spec.AdminTokenSecretRef = &v1alpha1.KeySelector{Name: "admin"}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	e.markAvailable()
	e.mustReconcile(r, "core")

	var d appsv1.Deployment
	e.get("core", &d)
	d.Status.AvailableReplicas = 0
	if err := e.c.Status().Update(t.Context(), &d); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "core")
	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonPending)
	if srv.Status.ServiceURL != "http://core.default.svc:8080" {
		t.Fatalf("serviceURL %q dropped during a rollout", srv.Status.ServiceURL)
	}
}

func TestServerPublicURL(t *testing.T) {
	obj := server("core")
	obj.Spec.AdminTokenSecretRef = &v1alpha1.KeySelector{Name: "admin"}
	obj.Spec.PublicURL = "https://multica.example.com"
	obj.Spec.Env = []corev1.EnvVar{{Name: "FRONTEND_ORIGIN", Value: "https://app.example.com"}}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")

	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	if srv.Status.PublicURL != "" {
		t.Fatal("publicURL set before the backend is available")
	}
	env, _, err := backendEnv(t.Context(), e.c, &srv)
	if err != nil {
		t.Fatal(err)
	}
	if env["MULTICA_APP_URL"] != "https://multica.example.com" || env["FRONTEND_ORIGIN"] != "https://app.example.com" {
		t.Fatalf("env %v", env)
	}

	e.markAvailable()
	e.mustReconcile(r, "core")
	e.get("core", &srv)
	if srv.Status.PublicURL != "https://multica.example.com" || srv.Status.ServiceURL != "http://core.default.svc:8080" {
		t.Fatalf("status %+v", srv.Status)
	}

	srv.Spec.PublicURL = "https://moved.example.com"
	e.update(&srv)
	e.mustReconcile(r, "core")
	var d appsv1.Deployment
	e.get("core", &d)
	if got := env0(d.Spec.Template.Spec.Containers[0], "MULTICA_APP_URL"); got != "https://moved.example.com" {
		t.Fatalf("MULTICA_APP_URL %q", got)
	}
	e.markAvailable()
	e.mustReconcile(r, "core")
	e.get("core", &srv)
	if srv.Status.PublicURL != "https://moved.example.com" {
		t.Fatalf("publicURL %q", srv.Status.PublicURL)
	}
}

func TestServerBootstrapKeepsExistingSecret(t *testing.T) {
	obj := server("core")
	obj.Spec.AdminTokenSecretRef = &v1alpha1.KeySelector{Name: "admin"}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	e.markAvailable()
	e.mustReconcile(r, "core")

	var s corev1.Secret
	e.get("admin", &s)
	if string(s.Data[v1alpha1.SecretDataToken]) != "mul_admin" {
		t.Fatal("an existing admin token Secret was replaced")
	}
}

func TestDatabaseURL(t *testing.T) {
	embedded := server("core")
	embedded.Spec.Postgres = &v1alpha1.MulticaPostgresSpec{}
	env := map[string]string{"POSTGRES_PASSWORD": "p@ss/word"}
	if got, err := databaseURL(embedded, env); err != nil || got != "postgres://multica:p%40ss%2Fword@core-postgres.default.svc:5432/multica?sslmode=disable" {
		t.Fatalf("embedded: %q %v", got, err)
	}
	if _, err := databaseURL(server("core"), env); err == nil {
		t.Fatal("an external database without DATABASE_URL must fail")
	}
	env["DATABASE_URL"] = "postgres://db.example.com/multica"
	if got, _ := databaseURL(server("core"), env); got != "postgres://db.example.com/multica" {
		t.Fatalf("external: %q", got)
	}
}

func TestExpand(t *testing.T) {
	env := map[string]string{"PASSWORD": "pw", "HOST": "df"}
	for in, want := range map[string]string{
		"redis://:$(PASSWORD)@$(HOST):6379/0": "redis://:pw@df:6379/0",
		"$(MISSING)/$$(PASSWORD)/$$":          "$(MISSING)/$(PASSWORD)/$",
		"$(unterminated $x $":                 "$(unterminated $x $",
	} {
		if got := expand(in, env); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestServerEnvSecretRefs covers Secrets other operators manage: a
// CloudNativePG URL used whole, and a Dragonfly password composed into a URL.
func TestServerEnvSecretRefs(t *testing.T) {
	obj := server("core")
	obj.Spec.Env = []corev1.EnvVar{
		{Name: "DATABASE_URL", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: "pg-app"}, Key: "uri"}}},
		{Name: "REDIS_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: "dragonfly"}, Key: "password", Optional: new(true)}}},
		{Name: "REDIS_URL", Value: "redis://:$(REDIS_PASSWORD)@dragonfly:6379/0"},
	}
	e := newEnv(t, obj, serverSecret())
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "core")
	var srv v1alpha1.MulticaServer
	e.get("core", &srv)
	wantReady(t, &srv, v1alpha1.ReasonSecretUnavailable)

	pg := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "pg-app", Namespace: ns}, Data: map[string][]byte{"uri": []byte("postgresql://app:pw@pg-rw:5432/app")}}
	if err := e.c.Create(t.Context(), pg); err != nil {
		t.Fatal(err)
	}
	var d appsv1.Deployment
	hash := ""
	wantRolled := func(what string) {
		t.Helper()
		e.mustReconcile(r, "core")
		e.get("core", &d)
		got := d.Spec.Template.Annotations[secretHashAnnotation]
		if got == hash {
			t.Fatalf("%s did not roll the backend", what)
		}
		hash = got
	}
	wantRolled("the database Secret appearing")

	// The optional Dragonfly Secret is missing until now.
	df := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "dragonfly", Namespace: ns}, Data: map[string][]byte{"password": []byte("pw")}}
	if err := e.c.Create(t.Context(), df); err != nil {
		t.Fatal(err)
	}
	wantRolled("the Dragonfly Secret appearing")

	pg.Data["uri"] = []byte("postgresql://app:rotated@pg-rw:5432/app")
	if err := e.c.Update(t.Context(), pg); err != nil {
		t.Fatal(err)
	}
	wantRolled("a rotated database password")

	env, _, err := backendEnv(t.Context(), e.c, &srv)
	if err != nil {
		t.Fatal(err)
	}
	if env["REDIS_URL"] != "redis://:pw@dragonfly:6379/0" || env["DATABASE_URL"] != "postgresql://app:rotated@pg-rw:5432/app" {
		t.Fatalf("env %v", env)
	}
}

func TestExternalServerConnects(t *testing.T) {
	obj := externalServer()
	obj.Name, obj.Status = "remote", v1alpha1.MulticaServerStatus{}
	e := newEnv(t, obj)
	r := &ServerReconciler{e.base()}
	e.mustReconcile(r, "remote")

	var srv v1alpha1.MulticaServer
	e.get("remote", &srv)
	wantReady(t, &srv, v1alpha1.ReasonReady)
	if srv.Status.ServiceURL != fake.URL || srv.Status.PublicURL != fake.URL || *srv.Status.AdminTokenSecretRef != (v1alpha1.KeySelector{Name: "admin", Key: "token"}) {
		t.Fatalf("status %+v", srv.Status)
	}
	if e.exists("remote", &appsv1.Deployment{}) || e.exists("remote-admin", &corev1.Secret{}) {
		t.Fatal("an external server was deployed or bootstrapped")
	}

	// A moved server is unresolved until it is reached at its new URL.
	srv.Spec.External = &v1alpha1.MulticaExternalServerSpec{URL: "http://moved.test", AdminTokenSecretRef: v1alpha1.KeySelector{Name: "missing"}}
	e.update(&srv)
	e.mustReconcile(r, "remote")
	e.get("remote", &srv)
	wantReady(t, &srv, v1alpha1.ReasonAdminTokenUnavailable)
	if srv.Status.ServiceURL != "" || srv.Status.PublicURL != "" {
		t.Fatalf("status %+v kept after the URL changed", srv.Status)
	}
}

func TestExternalServerReportsConnection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		secret *corev1.Secret
		reason string
	}{
		{"missing secret", nil, v1alpha1.ReasonAdminTokenUnavailable},
		{"missing key", &corev1.Secret{ObjectMeta: meta("remote-token"), Data: map[string][]byte{"other": []byte("mul_x")}}, v1alpha1.ReasonAdminTokenUnavailable},
		{"rejected token", &corev1.Secret{ObjectMeta: meta("remote-token"), Data: map[string][]byte{"pat": []byte("bogus")}}, v1alpha1.ReasonRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := externalServer()
			obj.Name = "remote"
			obj.Spec.External.AdminTokenSecretRef = v1alpha1.KeySelector{Name: "remote-token", Key: "pat"}
			objs := []client.Object{obj}
			if tc.secret != nil {
				objs = append(objs, tc.secret)
			}
			e := newEnv(t, objs...)
			r := &ServerReconciler{e.base()}
			_, _ = e.reconcile(r, "remote")

			var srv v1alpha1.MulticaServer
			e.get("remote", &srv)
			wantReady(t, &srv, tc.reason)
			if srv.Status.ServiceURL != fake.URL {
				t.Fatal("serviceURL dropped while the URL is unchanged")
			}
		})
	}
}
