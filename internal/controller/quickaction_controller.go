package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
)

const quickActionFinalizer = "multica-operator.dev/quickaction"

// QuickActionReconciler reconciles a MulticaQuickAction.
type QuickActionReconciler struct{ apiReconciler }

// NewQuickActionReconciler returns a QuickActionReconciler.
func NewQuickActionReconciler(mgr ctrl.Manager) *QuickActionReconciler {
	return &QuickActionReconciler{newAPIReconciler(mgr)}
}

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
	api, err := r.api(ctx, qa.Namespace, qa.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, qa.Namespace, qa.Spec.WorkspaceRef)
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

	if qa.Status.QuickActionID, err = r.liveID(ctx, qa); err != nil {
		return err
	}
	var got multicaapi.QuickAction
	if id := qa.Status.QuickActionID; id != "" {
		all, err := api.ListQuickActions(ctx, wsID)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(all, func(a multicaapi.QuickAction) bool { return a.ID == id }); i >= 0 {
			got = all[i]
		} else {
			qa.Status.QuickActionID = ""
		}
	}
	if qa.Status.QuickActionID == "" {
		create := desired
		create.Status = ""
		if got, err = api.CreateQuickAction(ctx, wsID, create); err != nil {
			return err
		}
		qa.Status.QuickActionID = got.ID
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
		err = api.DeleteQuickAction(ctx, wsID, id)
	} else {
		_, err = api.UpdateQuickAction(ctx, wsID, id, multicaapi.QuickActionRequest{Status: "archived"})
		// Archiving revalidates the assignee, which fails once it is archived
		// or no longer public; deleting does not.
		if rejected(err) && !multicaapi.IsNotFound(err) {
			err = api.DeleteQuickAction(ctx, wsID, id)
			if rejected(err) && !multicaapi.IsNotFound(err) {
				r.Recorder.Eventf(qa, nil, corev1.EventTypeWarning, "Orphaned", "Delete",
					"Multica refused to archive or delete quick action %s, so it was left in place: %s", id, refusal(err))
				return nil
			}
		}
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *QuickActionReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaQuickAction{}).Complete(r)
}
