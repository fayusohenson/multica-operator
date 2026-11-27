package controller

import (
	"context"
	"strings"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const issueStatusFinalizer = "multica-operator.dev/issuestatus"

// IssueStatusReconciler reconciles a MulticaIssueStatus.
type IssueStatusReconciler struct{ apiReconciler }

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicaissuestatuses/finalizers,verbs=update

// Reconcile creates, adopts, or updates the status, identified by key.
func (r *IssueStatusReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaIssueStatus{}, issueStatusFinalizer, r.apply, r.cleanup)
}

func (r *IssueStatusReconciler) apply(ctx context.Context, st *v1alpha1.MulticaIssueStatus) error {
	api, wsID, err := r.workspaceAPI(ctx, st.Namespace, st.Spec.ServerRef, st.Spec.WorkspaceRef)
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

	got, _, err := ensureRemote(ctx, &r.apiReconciler, st, remoteOps[multicaapi.IssueStatus]{
		// The API has no single-status read.
		get: func(id string) (multicaapi.IssueStatus, error) {
			list, err := api.ListIssueStatuses(ctx, wsID)
			return findByID(list, err, id)
		},
		create: func() (multicaapi.IssueStatus, error) {
			create := desired
			create.Key, create.Category = st.Spec.Key, wire(st.Spec.Category)
			return api.CreateIssueStatus(ctx, wsID, create)
		},
		adopt: &adoption[multicaapi.IssueStatus]{
			policy: st.Spec.AdoptionPolicy, adopted: &st.Status.Adopted, kind: "status", key: st.Spec.Key,
			list:   func() ([]multicaapi.IssueStatus, error) { return api.ListIssueStatuses(ctx, wsID) },
			keyOf:  func(o multicaapi.IssueStatus) string { return o.Key },
			hidden: "is free, but another status has its name",
		},
	})
	if err != nil {
		return err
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
	return err
}

// SetupWithManager registers the controller.
func (r *IssueStatusReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaIssueStatus{}).Complete(r)
}
