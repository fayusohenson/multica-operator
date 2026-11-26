package controller

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

const workspaceFinalizer = "multica-operator.dev/workspace"

// WorkspaceReconciler reconciles a MulticaWorkspace.
type WorkspaceReconciler struct{ apiReconciler }

// NewWorkspaceReconciler returns a WorkspaceReconciler.
func NewWorkspaceReconciler(mgr ctrl.Manager) *WorkspaceReconciler {
	return &WorkspaceReconciler{newAPIReconciler(mgr)}
}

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

	var got multicaapi.Workspace
	if ws.Status.WorkspaceID != "" {
		got, err = api.GetWorkspace(ctx, ws.Status.WorkspaceID)
		if multicaapi.IsNotFound(err) {
			ws.Status.WorkspaceID = ""
		} else if err != nil {
			return err
		}
	}
	if ws.Status.WorkspaceID == "" {
		var adopted bool
		if got, adopted, err = r.create(ctx, api, ws, desired); err != nil {
			return err
		}
		ws.Status.WorkspaceID, ws.Status.Adopted = got.ID, adopted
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

// create creates the workspace, or with adoptionPolicy Adopt returns the one
// holding its slug, reporting whether it adopted one.
func (r *WorkspaceReconciler) create(ctx context.Context, api *multicaapi.Client, ws *v1alpha1.MulticaWorkspace, req multicaapi.WorkspaceRequest) (multicaapi.Workspace, bool, error) {
	req.Slug = ws.Spec.Slug
	if req.Slug == "" {
		req.Slug = ws.Name
	}
	created, err := api.CreateWorkspace(ctx, req)
	if !multicaapi.IsConflict(err) {
		return created, false, err
	}
	list, err := api.ListWorkspaces(ctx)
	if err != nil {
		return multicaapi.Workspace{}, false, err
	}
	for _, w := range list {
		if w.Slug != req.Slug {
			continue
		}
		if ws.Spec.AdoptionPolicy != v1alpha1.AdoptionPolicyAdopt {
			return multicaapi.Workspace{}, false, parked(v1alpha1.ReasonConflict, retryUnresolved,
				"workspace %q exists and was not created by this resource; set adoptionPolicy: Adopt to manage it", req.Slug)
		}
		return w, true, nil
	}
	return multicaapi.Workspace{}, false, parked(v1alpha1.ReasonConflict, retryUnresolved,
		"slug %q is taken by a workspace the admin account cannot access", req.Slug)
}

func (r *WorkspaceReconciler) cleanup(ctx context.Context, ws *v1alpha1.MulticaWorkspace) error {
	if ws.Spec.DeletionPolicy != v1alpha1.DeletionPolicyDelete || ws.Status.WorkspaceID == "" {
		return nil
	}
	api, err := r.api(ctx, ws.Namespace, ws.Spec.ServerRef)
	if err != nil {
		return err
	}
	err = api.DeleteWorkspace(ctx, ws.Status.WorkspaceID)
	if multicaapi.IsForbidden(err) {
		// Only the owner may delete a workspace, e.g. after adoption.
		r.Recorder.Eventf(ws, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
			"the admin account may not delete workspace %s, so it was left in place", ws.Status.WorkspaceID)
		return nil
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *WorkspaceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaWorkspace{}).Complete(r)
}
