package controller

import (
	"context"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	ctrl "sigs.k8s.io/controller-runtime"
)

const squadFinalizer = "multica-operator.dev/squad"

// SquadReconciler reconciles a MulticaSquad.
type SquadReconciler struct{ apiReconciler }

// NewSquadReconciler returns a SquadReconciler.
func NewSquadReconciler(mgr ctrl.Manager) *SquadReconciler {
	return &SquadReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicasquads,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicasquads/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicasquads/finalizers,verbs=update

// Reconcile creates or updates the squad and its members. Squads have no
// unique key, so nothing is adopted; one archived out of band is created
// again, as archived squads cannot be restored.
func (r *SquadReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaSquad{}, squadFinalizer, r.apply, r.cleanup)
}

func (r *SquadReconciler) apply(ctx context.Context, sq *v1alpha1.MulticaSquad) error {
	api, err := r.api(ctx, sq.Namespace, sq.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, sq.Namespace, sq.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	sq.Status.WorkspaceID = wsID
	leader, err := r.refID(ctx, sq.Namespace, sq.Spec.Leader, &v1alpha1.MulticaAgent{})
	if err != nil {
		return err
	}
	members, err := r.members(ctx, sq, leader)
	if err != nil {
		return err
	}
	desired := multicaapi.SquadRequest{Name: sq.Spec.Name, Description: sq.Spec.Description, Instructions: sq.Spec.Instructions, LeaderID: leader}

	if sq.Status.SquadID, err = r.liveID(ctx, sq); err != nil {
		return err
	}
	var got multicaapi.Squad
	if sq.Status.SquadID != "" {
		got, err = api.GetSquad(ctx, wsID, sq.Status.SquadID)
		if multicaapi.IsNotFound(err) || err == nil && got.ArchivedAt != nil {
			sq.Status.SquadID = ""
		} else if err != nil {
			return err
		}
	}
	if sq.Status.SquadID == "" {
		if got, err = api.CreateSquad(ctx, wsID, desired); err != nil {
			return err
		}
		sq.Status.SquadID = got.ID
	}
	if err := converge(desired, got, func() (multicaapi.Squad, error) { return api.UpdateSquad(ctx, wsID, got.ID, desired) }); err != nil {
		return err
	}
	if members == nil {
		return nil
	}
	current, err := api.ListSquadMembers(ctx, wsID, got.ID)
	if err != nil {
		return err
	}
	have := map[[2]string]string{}
	for _, m := range current {
		have[[2]string{m.MemberType, m.MemberID}] = m.Role
	}
	for k, role := range members {
		m := multicaapi.SquadMember{MemberType: k[0], MemberID: k[1], Role: role}
		cur, ok := have[k]
		switch {
		case !ok:
			err = api.AddSquadMember(ctx, wsID, got.ID, m)
		case cur != role:
			err = api.SetSquadMemberRole(ctx, wsID, got.ID, m)
		}
		if err != nil {
			return err
		}
	}
	for k := range have {
		if _, ok := members[k]; !ok {
			if err := api.RemoveSquadMember(ctx, wsID, got.ID, multicaapi.SquadMember{MemberType: k[0], MemberID: k[1]}); err != nil {
				return err
			}
		}
	}
	return nil
}

// members returns the desired members' roles by type and ID, the leader
// included, or nil when they are left alone.
func (r *SquadReconciler) members(ctx context.Context, sq *v1alpha1.MulticaSquad, leader string) (map[[2]string]string, error) {
	if sq.Spec.Members == nil {
		return nil, nil
	}
	out := map[[2]string]string{{"agent", leader}: "leader"}
	for _, m := range *sq.Spec.Members {
		typ, ref, obj := "agent", m.Agent, remote(&v1alpha1.MulticaAgent{})
		if m.User != nil {
			typ, ref, obj = "member", m.User, &v1alpha1.MulticaMember{}
		}
		id, err := r.refID(ctx, sq.Namespace, *ref, obj)
		if err != nil {
			return nil, err
		}
		out[[2]string{typ, id}] = m.Role
	}
	return out, nil
}

func (r *SquadReconciler) cleanup(ctx context.Context, sq *v1alpha1.MulticaSquad) error {
	if sq.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan || sq.Status.SquadID == "" {
		return nil
	}
	api, err := r.api(ctx, sq.Namespace, sq.Spec.ServerRef)
	if err != nil {
		return err
	}
	got, err := api.GetSquad(ctx, sq.Status.WorkspaceID, sq.Status.SquadID)
	if multicaapi.IsNotFound(err) || err == nil && got.ArchivedAt != nil {
		return nil
	} else if err != nil {
		return err
	}
	return api.ArchiveSquad(ctx, sq.Status.WorkspaceID, sq.Status.SquadID)
}

// SetupWithManager registers the controller.
func (r *SquadReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaSquad{}).Complete(r)
}
