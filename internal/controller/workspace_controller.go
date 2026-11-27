package controller

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const workspaceFinalizer = "multica-operator.dev/workspace"

// WorkspaceReconciler reconciles a MulticaWorkspace.
type WorkspaceReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaworkspaces,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaworkspaces/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaworkspaces/finalizers,verbs=update

// Reconcile creates, adopts, or updates the workspace.
//
// A workspace in status that the server no longer returns (HTTP 404) is
// created again under the same slug, empty: it was deleted out of band. If
// it still exists but the admin account lost access, the create is refused
// with HTTP 409 and the resource reports Conflict without touching it. A
// workspace with the slug that this resource did not create is adopted only
// with adoptionPolicy Adopt.
func (r *WorkspaceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaWorkspace{}, workspaceFinalizer, r.apply, r.cleanup)
}

func (r *WorkspaceReconciler) apply(ctx context.Context, ws *v1alpha1.MulticaWorkspace) error {
	api, err := r.api(ctx, ws.Namespace, ws.Spec.ServerRef)
	if err != nil {
		return err
	}
	desired := multicaapi.WorkspaceRequest{
		Name:        ws.Spec.Name,
		IssuePrefix: ws.Spec.IssuePrefix,
		Description: ws.Spec.Description,
		Context:     ws.Spec.Context,
	}
	if repos := ws.Spec.Repositories; repos != nil {
		out := []multicaapi.WorkspaceRepo{}
		for _, repo := range *repos {
			out = append(out, multicaapi.WorkspaceRepo(repo))
		}
		desired.Repos = &out
	}

	slug := ws.Spec.Slug
	if slug == "" {
		slug = ws.Name
	}
	got, _, err := ensureRemote(ctx, &r.apiReconciler, ws, remoteOps[multicaapi.Workspace]{
		get: func(id string) (multicaapi.Workspace, error) { return api.GetWorkspace(ctx, id) },
		create: func() (multicaapi.Workspace, error) {
			create := desired
			create.Slug = slug
			return api.CreateWorkspace(ctx, create)
		},
		adopt: &adoption[multicaapi.Workspace]{
			policy: ws.Spec.AdoptionPolicy, adopted: &ws.Status.Adopted, kind: "workspace", key: slug,
			list:   func() ([]multicaapi.Workspace, error) { return api.ListWorkspaces(ctx) },
			keyOf:  func(o multicaapi.Workspace) string { return o.Slug },
			hidden: "is taken by a workspace the admin account cannot access",
		},
	})
	if err != nil {
		return err
	}
	ws.Status.Slug = got.Slug

	// Settings replace every key, so the managed keys are merged into the
	// current ones and only they are compared.
	req := desired
	if len(ws.Spec.Settings) > 0 {
		desired.Settings = map[string]json.RawMessage{}
		for k, v := range ws.Spec.Settings {
			desired.Settings[k] = v.Raw
		}
		req.Settings = maps.Clone(got.Settings)
		if req.Settings == nil {
			req.Settings = map[string]json.RawMessage{}
		}
		maps.Copy(req.Settings, desired.Settings)
	}
	managed := func(w multicaapi.Workspace) multicaapi.Workspace {
		w.Settings = managedSettings(w.Settings, desired.Settings)
		return w
	}
	return converge(desired, managed(got), func() (multicaapi.Workspace, error) {
		w, err := api.UpdateWorkspace(ctx, got.ID, req)
		return managed(w), err
	})
}

// managedSettings returns the settings whose keys desired sets, or nil if it
// sets none.
func managedSettings(settings, desired map[string]json.RawMessage) map[string]json.RawMessage {
	if desired == nil {
		return nil
	}
	out := map[string]json.RawMessage{}
	for k := range desired {
		if v, ok := settings[k]; ok {
			out[k] = v
		}
	}
	return out
}

func (r *WorkspaceReconciler) cleanup(ctx context.Context, ws *v1alpha1.MulticaWorkspace) error {
	if ws.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || ws.Status.WorkspaceID == "" {
		return nil
	}
	api, err := r.api(ctx, ws.Namespace, ws.Spec.ServerRef)
	if err != nil {
		return err
	}
	return api.DeleteWorkspace(ctx, ws.Status.WorkspaceID)
}

// SetupWithManager registers the controller.
func (r *WorkspaceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaWorkspace{}).Complete(r)
}
