package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/provision"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/recorder"
)

type apiReconciler struct {
	client.Client
	APIReader      client.Reader
	Scheme         *runtime.Scheme
	NewClient      func(multicaapi.Config) *multicaapi.Client
	NewProvisioner func(databaseURL string) provision.Provisioner
	Recorder       recorder.EventRecorder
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

// workspaceAPI returns a client acting as the server's admin token, and the
// referenced workspace's ID.
func (r *apiReconciler) workspaceAPI(ctx context.Context, namespace string, server v1alpha1.MulticaServerRef, ws v1alpha1.MulticaWorkspaceRef) (*multicaapi.Client, string, error) {
	api, err := r.api(ctx, namespace, server)
	if err != nil {
		return nil, "", err
	}
	wsID, err := r.workspaceID(ctx, namespace, ws)
	return api, wsID, err
}

// actAs returns a client acting as account, or else as server's admin
// token in workspace ws, and the workspace ID.
func (r *apiReconciler) actAs(ctx context.Context, namespace string, account *v1alpha1.MulticaAccountRef,
	server *v1alpha1.MulticaServerRef, ws *v1alpha1.MulticaWorkspaceRef,
) (*multicaapi.Client, string, error) {
	api, wsID, err := r.actor(ctx, namespace, account, server)
	if err != nil || account != nil {
		return api, wsID, err
	}
	wsID, err = r.workspaceID(ctx, namespace, *ws)
	return api, wsID, err
}

// actor returns a client acting as account, and its workspace ID, or else
// as server's admin token.
func (r *apiReconciler) actor(ctx context.Context, namespace string, account *v1alpha1.MulticaAccountRef,
	server *v1alpha1.MulticaServerRef,
) (*multicaapi.Client, string, error) {
	if account == nil {
		api, err := r.api(ctx, namespace, *server)
		return api, "", err
	}
	sa, err := r.account(ctx, namespace, account.Name)
	if err != nil {
		return nil, "", err
	}
	if sa.Status.WorkspaceID == "" || sa.Status.ControlTokenSecretRef == nil {
		return nil, "", parked(v1alpha1.ReasonAccountUnresolved, retryUnresolved, "MulticaServiceAccount %q is not ready", account.Name)
	}
	srv, err := r.server(ctx, namespace, sa.Spec.ServerRef.Name)
	if err != nil {
		return nil, "", err
	}
	token, _, err := secretValue(ctx, r.Client, namespace, *sa.Status.ControlTokenSecretRef, v1alpha1.SecretDataToken, v1alpha1.ReasonAccountUnresolved)
	if err != nil {
		return nil, "", fmt.Errorf("control token of MulticaServiceAccount %q: %w", account.Name, err)
	}
	return r.NewClient(multicaapi.Config{BaseURL: srv.Status.ServiceURL, Token: token}), sa.Status.WorkspaceID, nil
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

// secretValue reads a Secret key, with def as the default key, and the
// Secret's resourceVersion. A missing Secret or key is parked with reason.
func secretValue(ctx context.Context, c client.Reader, namespace string, ref v1alpha1.KeySelector, def, reason string) (string, string, error) {
	var secret corev1.Secret
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &secret); err != nil {
		if apierrors.IsNotFound(err) {
			return "", "", parked(reason, retryUnresolved, "Secret %q not found", ref.Name)
		}
		return "", "", err
	}
	v := secret.Data[ref.KeyOr(def)]
	if len(v) == 0 {
		return "", "", parked(reason, retryUnresolved, "Secret %q has no %q key", ref.Name, ref.KeyOr(def))
	}
	return string(v), secret.ResourceVersion, nil
}

func adminToken(ctx context.Context, c client.Reader, srv *v1alpha1.MulticaServer) (string, error) {
	token, _, err := secretValue(ctx, c, srv.Namespace, adminTokenRef(srv), v1alpha1.SecretDataToken, v1alpha1.ReasonAdminTokenUnavailable)
	if err != nil {
		return "", fmt.Errorf("admin token: %w", err)
	}
	return token, nil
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
	kind := kindOf(obj)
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

// liveID returns obj's remote ID, reading past the cache if it has none.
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

func (r *apiReconciler) workspaceID(ctx context.Context, namespace string, ref v1alpha1.MulticaWorkspaceRef) (string, error) {
	if ref.WorkspaceID != "" {
		return ref.WorkspaceID, nil
	}
	var ws v1alpha1.MulticaWorkspace
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &ws); err != nil {
		if apierrors.IsNotFound(err) {
			return "", parked(v1alpha1.ReasonWorkspaceUnavailable, retryUnresolved, "MulticaWorkspace %q not found", ref.Name)
		}
		return "", err
	}
	if ws.Status.WorkspaceID == "" {
		return "", parked(v1alpha1.ReasonWorkspaceUnresolved, retryUnresolved, "MulticaWorkspace %q has no workspace ID yet", ref.Name)
	}
	return ws.Status.WorkspaceID, nil
}

// older reports whether a was created before b, breaking ties by name. Of
// resources that claim the same remote object, the oldest manages it.
func older(a, b metav1.Object) bool {
	ta, tb := a.GetCreationTimestamp(), b.GetCreationTimestamp()
	if !ta.Equal(&tb) {
		return ta.Before(&tb)
	}
	return a.GetName() < b.GetName()
}
