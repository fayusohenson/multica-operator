package controller

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const (
	mcpServerFinalizer  = "multica-operator.dev/mcpserver"
	defaultMCPConfigKey = "config"
)

// MCPServerReconciler reconciles a MulticaMCPServer.
type MCPServerReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamcpservers/finalizers,verbs=update

// Reconcile creates, adopts, or updates the MCP server. Its config is
// written when it changes, since the server never returns it.
func (r *MCPServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaMCPServer{}, mcpServerFinalizer, r.apply, r.cleanup)
}

func (r *MCPServerReconciler) apply(ctx context.Context, srv *v1alpha1.MulticaMCPServer) error {
	api, wsID, err := r.workspaceAPI(ctx, srv.Namespace, srv.Spec.ServerRef, srv.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	srv.Status.WorkspaceID = wsID
	config, fingerprint, err := r.config(ctx, srv)
	if err != nil {
		return err
	}
	desired := multicaapi.MCPServerRequest{Name: srv.Spec.Name}
	list := func() ([]multicaapi.MCPServer, error) { return api.ListMCPServers(ctx, wsID) }
	got, created, err := ensureRemote(ctx, &r.apiReconciler, srv, remoteOps[multicaapi.MCPServer]{
		get: func(id string) (multicaapi.MCPServer, error) {
			servers, err := list()
			return findByID(servers, err, id)
		},
		create: func() (multicaapi.MCPServer, error) {
			create := desired
			create.Config = config
			return api.CreateMCPServer(ctx, wsID, create)
		},
		adopt: &adoption[multicaapi.MCPServer]{
			policy: srv.Spec.AdoptionPolicy, adopted: &srv.Status.Adopted, kind: "MCP server", key: srv.Spec.Name, list: list,
			keyOf: func(o multicaapi.MCPServer) string { return o.Name }, caseInsensitive: true,
		},
	})
	if err != nil {
		return err
	}
	hash := hashOf(got.ID, fingerprint)
	if created {
		// A created server holds the config; an adopted one may not.
		srv.Status.ConfigHash = ""
		if !srv.Status.Adopted {
			srv.Status.ConfigHash = hash
		}
	}
	if hash != srv.Status.ConfigHash {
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
	value, rv, err := secretValue(ctx, r.Client, srv.Namespace, from.SecretKeyRef, defaultMCPConfigKey, v1alpha1.ReasonSecretUnavailable)
	if err != nil {
		return nil, "", fmt.Errorf("config: %w", err)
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
	return api.DeleteMCPServer(ctx, srv.Status.WorkspaceID, srv.Status.MCPServerID)
}

// SetupWithManager registers the controller.
func (r *MCPServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaMCPServer{}).Complete(r)
}
