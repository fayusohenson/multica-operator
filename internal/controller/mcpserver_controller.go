package controller

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	mcpServerFinalizer  = "multica-operator.dev/mcpserver"
	defaultMCPConfigKey = "config"
)

// MCPServerReconciler reconciles a MulticaMCPServer.
type MCPServerReconciler struct{ apiReconciler }

// NewMCPServerReconciler returns an MCPServerReconciler.
func NewMCPServerReconciler(mgr ctrl.Manager) *MCPServerReconciler {
	return &MCPServerReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers/finalizers,verbs=update

// Reconcile creates, adopts, or updates the MCP server. Its config is
// written when it changes, since the server never returns it.
func (r *MCPServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaMCPServer{}, mcpServerFinalizer, r.apply, r.cleanup)
}

func (r *MCPServerReconciler) apply(ctx context.Context, srv *v1alpha1.MulticaMCPServer) error {
	api, err := r.api(ctx, srv.Namespace, srv.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, srv.Namespace, srv.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	srv.Status.WorkspaceID = wsID
	config, fingerprint, err := r.config(ctx, srv)
	if err != nil {
		return err
	}
	list := func() ([]multicaapi.MCPServer, error) { return api.ListMCPServers(ctx, wsID) }

	if srv.Status.MCPServerID, err = r.liveID(ctx, srv); err != nil {
		return err
	}
	var got multicaapi.MCPServer
	if id := srv.Status.MCPServerID; id != "" {
		servers, err := list()
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(servers, func(s multicaapi.MCPServer) bool { return s.ID == id }); i >= 0 {
			got = servers[i]
		} else {
			srv.Status.MCPServerID = ""
		}
	}
	desired := multicaapi.MCPServerRequest{Name: srv.Spec.Name}
	if srv.Status.MCPServerID == "" {
		create := desired
		create.Config = config
		got, err = api.CreateMCPServer(ctx, wsID, create)
		adopted := multicaapi.IsConflict(err)
		if adopted {
			got, err = adoptByName(srv.Spec.AdoptionPolicy, "MCP server", srv.Spec.Name, list, func(s multicaapi.MCPServer) string { return s.Name })
		}
		if err != nil {
			return err
		}
		srv.Status.MCPServerID, srv.Status.Adopted, srv.Status.ConfigHash = got.ID, adopted, ""
		if !adopted {
			srv.Status.ConfigHash = hashOf(got.ID, fingerprint)
		}
	}
	if hash := hashOf(got.ID, fingerprint); hash != srv.Status.ConfigHash {
		update := desired
		update.Config = config
		if got, err = api.UpdateMCPServer(ctx, wsID, got.ID, update); err != nil {
			return err
		}
		srv.Status.ConfigHash = hash
	}
	return converge(desired, got, func() (multicaapi.MCPServer, error) { return api.UpdateMCPServer(ctx, wsID, got.ID, desired) })
}

// config returns spec.config, or the JSON object spec.configFrom names.
// fingerprint changes with spec.config, or with spec.configFrom and its Secret.
func (r *MCPServerReconciler) config(ctx context.Context, srv *v1alpha1.MulticaMCPServer) (config json.RawMessage, fingerprint string, err error) {
	from := srv.Spec.ConfigFrom
	if from == nil {
		return srv.Spec.Config.Raw, hashOf(srv.Spec.Config), nil
	}
	value, rv, err := secretValue(ctx, r.Client, srv.Namespace, from.SecretKeyRef, defaultMCPConfigKey)
	if errors.As(err, new(missingKeyError)) {
		return nil, "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved, "config: %v", err)
	}
	if err != nil {
		return nil, "", err
	}
	// Never echo the value, which holds credentials.
	var entry map[string]json.RawMessage
	if json.Unmarshal([]byte(value), &entry) != nil || len(entry) == 0 {
		return nil, "", parked(v1alpha1.ReasonSecretUnavailable, retryUnresolved,
			"config: Secret %q key %q is not a JSON object", from.SecretKeyRef.Name, from.SecretKeyRef.KeyOr(defaultMCPConfigKey))
	}
	return json.RawMessage(value), hashOf(from, rv), nil
}

func (r *MCPServerReconciler) cleanup(ctx context.Context, srv *v1alpha1.MulticaMCPServer) error {
	if srv.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || srv.Status.MCPServerID == "" {
		return nil
	}
	api, err := r.api(ctx, srv.Namespace, srv.Spec.ServerRef)
	if err != nil {
		return err
	}
	err = api.DeleteMCPServer(ctx, srv.Status.WorkspaceID, srv.Status.MCPServerID)
	if multicaapi.IsForbidden(err) {
		r.Recorder.Eventf(srv, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
			"the admin account may not delete MCP server %s, so it was left in place", srv.Status.MCPServerID)
		return nil
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *MCPServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaMCPServer{}).Complete(r)
}
