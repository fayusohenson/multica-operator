package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/recorder"
)

const retryUnresolved = time.Minute

type apiReconciler struct {
	client.Client
	APIReader      client.Reader
	Scheme         *runtime.Scheme
	NewClient      func(multicaapi.Config) *multicaapi.Client
	NewProvisioner func(databaseURL string) provision.Provisioner
	Recorder       recorder.EventRecorder
}

// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

func newAPIReconciler(mgr ctrl.Manager) apiReconciler {
	return apiReconciler{
		Client:         mgr.GetClient(),
		APIReader:      mgr.GetAPIReader(),
		Scheme:         mgr.GetScheme(),
		NewClient:      multicaapi.New,
		NewProvisioner: newPostgres,
		Recorder:       mgr.GetEventRecorder("multica-operator"),
	}
}

func newPostgres(databaseURL string) provision.Provisioner {
	return provision.Postgres{URL: databaseURL}
}

// server returns the named MulticaServer once it is ready.
func (r *apiReconciler) server(ctx context.Context, namespace, name string) (*v1alpha1.MulticaServer, error) {
	var srv v1alpha1.MulticaServer
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &srv); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, parked(v1alpha1.ReasonServerUnavailable, retryUnresolved, "MulticaServer %q not found", name)
		}
		return nil, err
	}
	if srv.Status.ServiceURL == "" {
		return nil, parked(v1alpha1.ReasonServerUnresolved, retryUnresolved, "MulticaServer %q is not ready", name)
	}
	return &srv, nil
}

// accountAPI returns a client acting as a MulticaServiceAccount, and the
// account's workspace ID.
func (r *apiReconciler) accountAPI(ctx context.Context, namespace, name string) (*multicaapi.Client, string, error) {
	sa, err := r.account(ctx, namespace, name)
	if err != nil {
		return nil, "", err
	}
	if sa.Status.WorkspaceID == "" || sa.Status.ControlTokenSecretRef == nil {
		return nil, "", parked(v1alpha1.ReasonAccountUnresolved, retryUnresolved, "MulticaServiceAccount %q is not ready", name)
	}
	srv, err := r.server(ctx, namespace, sa.Spec.ServerRef.Name)
	if err != nil {
		return nil, "", err
	}
	ref := *sa.Status.ControlTokenSecretRef
	token, err := secretKey(ctx, r.Client, namespace, ref, v1alpha1.SecretDataToken)
	if errors.As(err, new(missingKeyError)) {
		return nil, "", parked(v1alpha1.ReasonAccountUnresolved, retryUnresolved, "MulticaServiceAccount %q has no control token: %v", name, err)
	}
	if err != nil {
		return nil, "", err
	}
	api := r.NewClient(multicaapi.Config{BaseURL: srv.Status.ServiceURL, Token: token})
	return api, sa.Status.WorkspaceID, nil
}

// actAs returns a client acting as account, or else as server's admin
// token in workspace ws, and the workspace ID.
func (r *apiReconciler) actAs(ctx context.Context, namespace string, account *v1alpha1.MulticaAccountRef,
	server *v1alpha1.MulticaServerRef, ws *v1alpha1.MulticaWorkspaceRef,
) (*multicaapi.Client, string, error) {
	if account != nil {
		return r.accountAPI(ctx, namespace, account.Name)
	}
	api, err := r.api(ctx, namespace, *server)
	if err != nil {
		return nil, "", err
	}
	wsID, err := r.workspaceID(ctx, namespace, *ws)
	return api, wsID, err
}

// account returns the named MulticaServiceAccount once it has a user ID.
func (r *apiReconciler) account(ctx context.Context, namespace, name string) (*v1alpha1.MulticaServiceAccount, error) {
	var sa v1alpha1.MulticaServiceAccount
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &sa); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, parked(v1alpha1.ReasonAccountUnavailable, retryUnresolved, "MulticaServiceAccount %q not found", name)
		}
		return nil, err
	}
	if sa.Status.UserID == "" {
		return nil, parked(v1alpha1.ReasonAccountUnresolved, retryUnresolved, "MulticaServiceAccount %q has no user ID yet", name)
	}
	return &sa, nil
}

// missingKeyError reports a Secret or key that does not exist.
type missingKeyError struct{ msg string }

func (e missingKeyError) Error() string { return e.msg }

// secretKey reads a Secret key, with def as the default key. A missing
// Secret or key returns missingKeyError.
func secretKey(ctx context.Context, c client.Reader, namespace string, ref v1alpha1.KeySelector, def string) (string, error) {
	v, _, err := secretValue(ctx, c, namespace, ref, def)
	return v, err
}

// secretValue is secretKey, also returning the Secret's resourceVersion.
func secretValue(ctx context.Context, c client.Reader, namespace string, ref v1alpha1.KeySelector, def string) (string, string, error) {
	var secret corev1.Secret
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return "", "", missingKeyError{fmt.Sprintf("Secret %q not found", ref.Name)}
		}
		return "", "", err
	}
	v := secret.Data[ref.KeyOr(def)]
	if len(v) == 0 {
		return "", "", missingKeyError{fmt.Sprintf("Secret %q has no %q key", ref.Name, ref.KeyOr(def))}
	}
	return string(v), secret.ResourceVersion, nil
}

// adminToken reads a server's admin token, reporting AdminTokenUnavailable.
func adminToken(ctx context.Context, c client.Reader, srv *v1alpha1.MulticaServer) (string, error) {
	token, err := secretKey(ctx, c, srv.Namespace, adminTokenRef(srv), v1alpha1.SecretDataToken)
	if errors.As(err, new(missingKeyError)) {
		return "", parked(v1alpha1.ReasonAdminTokenUnavailable, retryUnresolved, "admin token: %v", err)
	}
	return token, err
}

// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;create;update

// runtimeIDFrom reads a ConfigMap key, trimmed of surrounding space. The key
// defaults to "runtimeID".
func (r *apiReconciler) runtimeIDFrom(ctx context.Context, namespace string, from *v1alpha1.ConfigMapValueFrom) (string, error) {
	sel := from.ConfigMapKeyRef
	var cm corev1.ConfigMap
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: sel.Name}, &cm); err != nil {
		if apierrors.IsNotFound(err) {
			return "", parked(v1alpha1.ReasonRuntimeIDUnavailable, retryUnresolved, "ConfigMap %q not found", sel.Name)
		}
		return "", err
	}
	key := sel.KeyOr(v1alpha1.DefaultRuntimeIDKey)
	v := strings.TrimSpace(cm.Data[key])
	if v == "" {
		return "", parked(v1alpha1.ReasonRuntimeIDUnavailable, retryUnresolved, "ConfigMap %q has no key %q yet", sel.Name, key)
	}
	return v, nil
}

// provisioner returns a Provisioner for the database of the named
// MulticaServer, which must be deployed.
func (r *apiReconciler) provisioner(ctx context.Context, namespace, server string) (provision.Provisioner, error) {
	srv, err := r.server(ctx, namespace, server)
	if err != nil {
		return nil, err
	}
	if srv.Spec.External != nil {
		return nil, parked(v1alpha1.ReasonProvisioningUnsupported, resync,
			"MulticaServer %q is external; service accounts are written to the database of a deployed MulticaServer", server)
	}
	env, _, err := backendEnv(ctx, r.Client, srv)
	if err != nil {
		return nil, err
	}
	u, err := databaseURL(srv, env)
	if err != nil {
		return nil, err
	}
	return r.NewProvisioner(u), nil
}

// provisionError reports an unsupported database schema as a condition.
func provisionError(err error) error {
	if errors.Is(err, provision.ErrUnsupported) {
		return parked(v1alpha1.ReasonProvisioningUnsupported, resync, "%v", err)
	}
	return err
}

// api returns a client acting as the referenced server's admin token.
func (r *apiReconciler) api(ctx context.Context, namespace string, ref v1alpha1.MulticaServerRef) (*multicaapi.Client, error) {
	srv, err := r.server(ctx, namespace, ref.Name)
	if err != nil {
		return nil, err
	}
	token, err := adminToken(ctx, r.Client, srv)
	if err != nil {
		return nil, err
	}
	return r.NewClient(multicaapi.Config{BaseURL: srv.Status.ServiceURL, Token: token}), nil
}

// foreign reports an existing object that owner does not control.
func foreign(obj, owner client.Object) bool {
	ref := metav1.GetControllerOf(obj)
	return obj.GetResourceVersion() != "" && (ref == nil || ref.UID != owner.GetUID())
}

// remote is a custom resource that references can name.
type remote interface {
	client.Object
	RemoteID() string
}

// refID returns ref's literal ID, or the remote ID of the named obj once it
// has one.
func (r *apiReconciler) refID(ctx context.Context, namespace string, ref v1alpha1.MulticaRef, obj remote) (string, error) {
	if ref.ID != "" {
		return ref.ID, nil
	}
	kind := reflect.TypeOf(obj).Elem().Name()
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, obj); err != nil {
		if apierrors.IsNotFound(err) {
			return "", parked(v1alpha1.ReasonReferenceUnavailable, retryUnresolved, "%s %q not found", kind, ref.Name)
		}
		return "", err
	}
	if id := obj.RemoteID(); id != "" {
		return id, nil
	}
	return "", parked(v1alpha1.ReasonReferenceUnresolved, retryUnresolved, "%s %q has no ID yet", kind, ref.Name)
}

// liveID returns obj's remote ID, reading past the cache if it has none. A
// cache that missed an ID just recorded would otherwise create a second
// remote object, which nothing catches for kinds without a unique key.
func (r *apiReconciler) liveID(ctx context.Context, obj remote) (string, error) {
	if id := obj.RemoteID(); id != "" {
		return id, nil
	}
	live := obj.DeepCopyObject().(remote)
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(obj), live); err != nil {
		return "", err
	}
	return live.RemoteID(), nil
}

// refIDs returns ids and the remote IDs of refs, of the kind newObj
// returns, sorted and deduplicated, or nil if both are unset.
func (r *apiReconciler) refIDs(ctx context.Context, namespace string, ids *[]string, refs []v1alpha1.LocalObjectReference, newObj func() remote) (*[]string, error) {
	if ids == nil && refs == nil {
		return nil, nil
	}
	out := slices.Clone(ptr.Deref(ids, []string{}))
	for _, ref := range refs {
		id, err := r.refID(ctx, namespace, v1alpha1.MulticaRef{Name: ref.Name}, newObj())
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return &out, nil
}

// assignee returns the assignee's type and ID.
func (r *apiReconciler) assignee(ctx context.Context, namespace string, a v1alpha1.Assignee) (string, string, error) {
	if a.Agent != nil {
		id, err := r.refID(ctx, namespace, *a.Agent, &v1alpha1.MulticaAgent{})
		return "agent", id, err
	}
	id, err := r.refID(ctx, namespace, *a.Squad, &v1alpha1.MulticaSquad{})
	return "squad", id, err
}

func (r *apiReconciler) workspace(ctx context.Context, namespace, name string) (*v1alpha1.MulticaWorkspace, error) {
	var ws v1alpha1.MulticaWorkspace
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &ws); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, parked(v1alpha1.ReasonWorkspaceUnavailable, retryUnresolved, "MulticaWorkspace %q not found", name)
		}
		return nil, err
	}
	if ws.Status.WorkspaceID == "" {
		return nil, parked(v1alpha1.ReasonWorkspaceUnresolved, retryUnresolved, "MulticaWorkspace %q has no workspace ID yet", name)
	}
	return &ws, nil
}

func (r *apiReconciler) workspaceID(ctx context.Context, namespace string, ref v1alpha1.MulticaWorkspaceRef) (string, error) {
	if ref.WorkspaceID != "" {
		return ref.WorkspaceID, nil
	}
	ws, err := r.workspace(ctx, namespace, ref.Name)
	if err != nil {
		return "", err
	}
	return ws.Status.WorkspaceID, nil
}
