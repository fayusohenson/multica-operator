package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const issueStatusFinalizer = "multica-operator.dev/issuestatus"

// IssueStatusReconciler reconciles a MulticaIssueStatus.
type IssueStatusReconciler struct{ apiReconciler }

// NewIssueStatusReconciler returns an IssueStatusReconciler.
func NewIssueStatusReconciler(mgr ctrl.Manager) *IssueStatusReconciler {
	return &IssueStatusReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses/finalizers,verbs=update

// Reconcile creates, adopts, or updates the status, identified by key.
func (r *IssueStatusReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaIssueStatus{}, issueStatusFinalizer, r.apply, r.cleanup)
}

func (r *IssueStatusReconciler) apply(ctx context.Context, st *v1alpha1.MulticaIssueStatus) error {
	api, err := r.api(ctx, st.Namespace, st.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, st.Namespace, st.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	st.Status.WorkspaceID = wsID
	desired := multicaapi.IssueStatusRequest{
		Name:        strings.TrimSpace(st.Spec.Name),
		Description: strings.TrimSpace(st.Spec.Description),
		Color:       st.Spec.Color,
		Icon:        wire(st.Spec.Icon),
	}

	// The API has no single-status read.
	list, err := api.ListIssueStatuses(ctx, wsID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(s multicaapi.IssueStatus) bool { return s.Key == st.Spec.Key })
	if i >= 0 && list[i].ID != st.Status.StatusID {
		if st.Spec.AdoptionPolicy != v1alpha1.AdoptionPolicyAdopt {
			return parked(v1alpha1.ReasonConflict, retryUnresolved,
				"status %q exists and was not created by this resource; set adoptionPolicy: Adopt to manage it", st.Spec.Key)
		}
		st.Status.StatusID, st.Status.Adopted = list[i].ID, true
	}
	var got multicaapi.IssueStatus
	if i < 0 {
		create := desired
		create.Key, create.Category = st.Spec.Key, wire(st.Spec.Category)
		if got, err = api.CreateIssueStatus(ctx, wsID, create); err != nil {
			return err
		}
		st.Status.StatusID, st.Status.Adopted = got.ID, false
	} else {
		got = list[i]
	}
	if got.ArchivedAt != nil {
		return parked(v1alpha1.ReasonConflict, resync, "status %q is archived, and its key cannot be reused", st.Spec.Key)
	}
	return converge(desired, got, func() (multicaapi.IssueStatus, error) {
		return api.UpdateIssueStatus(ctx, wsID, got.ID, desired)
	})
}

func (r *IssueStatusReconciler) cleanup(ctx context.Context, st *v1alpha1.MulticaIssueStatus) error {
	if st.Spec.DeletionPolicy != v1alpha1.DeletionPolicyArchive || st.Status.StatusID == "" {
		return nil
	}
	api, err := r.api(ctx, st.Namespace, st.Spec.ServerRef)
	if err != nil {
		return err
	}
	err = api.ArchiveIssueStatus(ctx, st.Status.WorkspaceID, st.Status.StatusID)
	if multicaapi.IsConflict(err) {
		return parked(v1alpha1.ReasonInUse, retryUnresolved, "%v", err)
	}
	if !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// SetupWithManager registers the controller.
func (r *IssueStatusReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaIssueStatus{}).Complete(r)
}
