package controller

import (
	"context"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const quickActionFinalizer = "multica-operator.dev/quickaction"

// QuickActionReconciler reconciles a MulticaQuickAction.
type QuickActionReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaquickactions,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaquickactions/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaquickactions/finalizers,verbs=update

// Reconcile creates or updates the quick action, restoring one archived out
// of band. Quick actions have no unique key, so nothing is adopted, and a
// lost status.quickActionID creates a second one.
func (r *QuickActionReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaQuickAction{}, quickActionFinalizer, r.apply, r.cleanup)
}

func (r *QuickActionReconciler) apply(ctx context.Context, qa *v1alpha1.MulticaQuickAction) error {
	api, wsID, err := r.workspaceAPI(ctx, qa.Namespace, qa.Spec.ServerRef, qa.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	qa.Status.WorkspaceID = wsID

	// Trimmed, as the server stores them.
	desired := multicaapi.QuickActionRequest{
		Name:        strings.TrimSpace(qa.Spec.Name),
		Description: strings.TrimSpace(qa.Spec.Description),
		Prompt:      strings.TrimSpace(qa.Spec.Prompt),
		Status:      "active",
	}
	if a := qa.Spec.Assignee; a != nil {
		if desired.AssigneeType, desired.AssigneeID, err = r.assignee(ctx, qa.Namespace, *a); err != nil {
			return err
		}
	}
	got, _, err := ensureRemote(ctx, &r.apiReconciler, qa, remoteOps[multicaapi.QuickAction]{
		get: func(id string) (multicaapi.QuickAction, error) {
			all, err := api.ListQuickActions(ctx, wsID)
			return findByID(all, err, id)
		},
		create: func() (multicaapi.QuickAction, error) {
			create := desired
			create.Status = ""
			return api.CreateQuickAction(ctx, wsID, create)
		},
	})
	if err != nil {
		return err
	}
	return converge(desired, got, func() (multicaapi.QuickAction, error) { return api.UpdateQuickAction(ctx, wsID, got.ID, desired) })
}

func (r *QuickActionReconciler) cleanup(ctx context.Context, qa *v1alpha1.MulticaQuickAction) error {
	if qa.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan || qa.Status.QuickActionID == "" {
		return nil
	}
	api, err := r.api(ctx, qa.Namespace, qa.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, id := qa.Status.WorkspaceID, qa.Status.QuickActionID
	if qa.Spec.DeletionPolicy == v1alpha1.DeletionPolicyDelete {
		return api.DeleteQuickAction(ctx, wsID, id)
	}
	_, err = api.UpdateQuickAction(ctx, wsID, id, multicaapi.QuickActionRequest{Status: "archived"})
	// Archiving revalidates the assignee, which fails once it is archived or
	// no longer public; deleting does not.
	if multicaapi.IsRejected(err) && !multicaapi.IsNotFound(err) {
		if err = api.DeleteQuickAction(ctx, wsID, id); multicaapi.IsRejected(err) && !multicaapi.IsNotFound(err) {
			return orphaned(err)
		}
	}
	return err
}

// SetupWithManager registers the controller.
func (r *QuickActionReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaQuickAction{}).Complete(r)
}
