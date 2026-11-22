package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const memberFinalizer = "multica-operator.dev/member"

// MemberReconciler reconciles a MulticaMember.
type MemberReconciler struct{ apiReconciler }

// NewMemberReconciler returns a MemberReconciler.
func NewMemberReconciler(mgr ctrl.Manager) *MemberReconciler {
	return &MemberReconciler{newAPIReconciler(mgr)}
}

// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamembers,verbs=get;list;watch;update
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamembers/status,verbs=get;patch
// +kubebuilder:rbac:groups=multica-operator.dev,resources=multicamembers/finalizers,verbs=update

// Reconcile invites the person until they are a member, then keeps their
// role. Multica cannot add a person directly; they must accept.
func (r *MemberReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return reconcileObject(ctx, r.Client, r.Recorder, req, &v1alpha1.MulticaMember{}, memberFinalizer, r.apply, r.cleanup)
}

func (r *MemberReconciler) apply(ctx context.Context, m *v1alpha1.MulticaMember) error {
	api, err := r.api(ctx, m.Namespace, m.Spec.ServerRef)
	if err != nil {
		return err
	}
	wsID, err := r.workspaceID(ctx, m.Namespace, m.Spec.WorkspaceRef)
	if err != nil {
		return err
	}
	peers, err := r.peers(ctx, m, wsID)
	if err != nil {
		return err
	}
	m.Status.WorkspaceID = wsID
	// Duplicates share what any of them owns here, so the oldest manages it
	// and deleting one hands it to the rest.
	for i := range peers {
		if peers[i].Status.WorkspaceID == wsID && owns(&peers[i]) {
			m.Status.Adopted = true
		}
	}
	for i := range peers {
		if older(&peers[i], m) {
			return parked(v1alpha1.ReasonConflict, retryUnresolved, "MulticaMember %q already declares %s in this workspace", peers[i].Name, m.Spec.Email)
		}
	}
	email := strings.ToLower(m.Spec.Email)
	// Unset invites as a member and then leaves the role alone.
	role := wire(m.Spec.Role)
	if role == "" {
		role = wire(v1alpha1.MemberRoleMember)
	}

	if done, err := r.keepMember(ctx, api, m, wsID); done {
		return err
	}

	// A pending invitation keeps the role it was sent with; the role is
	// corrected once it is accepted.
	invs, err := api.ListInvitations(ctx, wsID)
	if err != nil {
		return err
	}
	inv, ok := findInvitation(invs, email)
	if ok && !owns(m) {
		if err := r.adopt(m, "a pending invitation for %s exists", email); err != nil {
			return err
		}
	}
	if !ok {
		// None pending: never sent, expired, declined, or revoked. Only the
		// expiry tells them apart; resending before it would mail the person
		// at every resync.
		if exp := m.Status.InvitationExpiresAt; m.Status.InvitationID != "" && exp != nil && time.Now().Before(exp.Time) && !specChanged(m) {
			return parked(v1alpha1.ReasonInvitationDeclined, min(resync, time.Until(exp.Time)+time.Second),
				"the invitation for %s was declined or revoked; it is re-sent after %s or when the spec changes", email, exp.UTC().Format(time.RFC3339))
		}
		inv, err = api.CreateInvitation(ctx, wsID, multicaapi.InvitationRequest{Email: email, Role: role})
		if multicaapi.IsConflict(err) {
			// The person may have just accepted.
			if done, err := r.keepMember(ctx, api, m, wsID); done {
				return err
			}
			m.Status.InvitationID, m.Status.InvitationExpiresAt = "", nil
			return readyAs(v1alpha1.ReasonInvited, "the server reports a pending invitation or membership for %s: %v", email, err)
		}
		if err != nil {
			return err
		}
	}
	m.Status.InvitationID, m.Status.InvitationExpiresAt = inv.ID, nil
	if t, err := time.Parse(time.RFC3339, inv.ExpiresAt); err == nil {
		m.Status.InvitationExpiresAt = &metav1.Time{Time: t}
	}
	return readyAs(v1alpha1.ReasonInvited, "invited as %s until %s signs in and accepts; expires %s", inv.Role, email, inv.ExpiresAt)
}

// owns reports whether the resource sent the invitation or holds the
// membership it found: it recorded either, or adopted them.
func owns(m *v1alpha1.MulticaMember) bool {
	return m.Status.MemberID != "" || m.Status.InvitationID != "" || m.Status.Adopted
}

// adopt records adopting a membership or invitation the resource did not
// create, or reports Conflict under adoptionPolicy Never.
func (r *MemberReconciler) adopt(m *v1alpha1.MulticaMember, format string, args ...any) error {
	if m.Spec.AdoptionPolicy != v1alpha1.AdoptionPolicyAdopt {
		return parked(v1alpha1.ReasonConflict, retryUnresolved,
			"%s and was not created by this resource; set adoptionPolicy: Adopt to manage it", fmt.Sprintf(format, args...))
	}
	m.Status.Adopted = true
	return nil
}

// keepMember converges a declared role if the email is a member, reporting
// whether it is.
func (r *MemberReconciler) keepMember(ctx context.Context, api *multicaapi.Client, m *v1alpha1.MulticaMember, wsID string) (bool, error) {
	members, err := api.ListMembers(ctx, wsID)
	if err != nil {
		return true, err
	}
	mem, ok := findMember(members, m.Spec.Email)
	if !ok {
		m.Status.MemberID, m.Status.UserID = "", ""
		return false, nil
	}
	if !owns(m) {
		if err := r.adopt(m, "%s is already a member of the workspace", m.Spec.Email); err != nil {
			return true, err
		}
	}
	m.Status.MemberID, m.Status.UserID = mem.ID, mem.UserID
	m.Status.InvitationID, m.Status.InvitationExpiresAt = "", nil
	if m.Spec.Role == "" {
		return true, nil
	}
	if mem.Role == "owner" {
		return true, parked(v1alpha1.ReasonNotConverged, resync, "%s is the workspace owner; the operator does not change an owner's role", m.Spec.Email)
	}
	desired := multicaapi.MemberRequest{Role: wire(m.Spec.Role)}
	return true, converge(desired, mem, func() (multicaapi.Member, error) { return api.UpdateMember(ctx, wsID, mem.ID, desired) })
}

// specChanged reports a spec change since the last reconcile.
func specChanged(m *v1alpha1.MulticaMember) bool {
	cond := apiMeta.FindStatusCondition(m.Status.Conditions, v1alpha1.ConditionReady)
	return cond == nil || cond.ObservedGeneration != m.Generation
}

func (r *MemberReconciler) cleanup(ctx context.Context, m *v1alpha1.MulticaMember) error {
	if m.Status.WorkspaceID == "" || !owns(m) {
		return nil
	}
	api, err := r.api(ctx, m.Namespace, m.Spec.ServerRef)
	if err != nil {
		return err
	}
	return r.release(ctx, api, m, m.Status.WorkspaceID)
}

// release revokes pending invitations for the email in a workspace and, with
// deletionPolicy Delete, removes the membership unless it is the owner's. It
// leaves both to another MulticaMember that still declares them.
func (r *MemberReconciler) release(ctx context.Context, api *multicaapi.Client, m *v1alpha1.MulticaMember, wsID string) error {
	peers, err := r.peers(ctx, m, wsID)
	if err != nil {
		return err
	}
	// A peer that already holds ownership here keeps the membership.
	for _, p := range peers {
		if p.Status.WorkspaceID == wsID && owns(&p) {
			return nil
		}
	}
	// A deleted workspace, or one the admin left, returns 404.
	invs, err := api.ListInvitations(ctx, wsID)
	if multicaapi.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, inv := range invs {
		if strings.EqualFold(inv.InviteeEmail, m.Spec.Email) {
			if err := api.RevokeInvitation(ctx, wsID, inv.ID); err != nil && !multicaapi.IsNotFound(err) {
				return err
			}
		}
	}
	if m.Spec.DeletionPolicy == v1alpha1.DeletionPolicyOrphan {
		return nil
	}
	members, err := api.ListMembers(ctx, wsID)
	if multicaapi.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	mem, ok := findMember(members, m.Spec.Email)
	if !ok {
		return nil
	}
	if mem.Role == "owner" {
		r.Recorder.Eventf(m, nil, corev1.EventTypeWarning, "OwnerKept", "Delete",
			"%s is the workspace owner, so the membership was left in place", m.Spec.Email)
		return nil
	}
	if err := api.DeleteMember(ctx, wsID, mem.ID); !multicaapi.IsNotFound(err) {
		return err
	}
	return nil
}

// peers returns the other live MulticaMembers in the namespace that declare
// the same email in workspace wsID of the same server.
func (r *MemberReconciler) peers(ctx context.Context, m *v1alpha1.MulticaMember, wsID string) ([]v1alpha1.MulticaMember, error) {
	var list v1alpha1.MulticaMemberList
	if err := r.List(ctx, &list, client.InNamespace(m.Namespace)); err != nil {
		return nil, err
	}
	var peers []v1alpha1.MulticaMember
	for _, p := range list.Items {
		if p.UID == m.UID || !p.DeletionTimestamp.IsZero() ||
			!strings.EqualFold(p.Spec.Email, m.Spec.Email) || p.Spec.ServerRef != m.Spec.ServerRef {
			continue
		}
		if p.Spec.WorkspaceRef == m.Spec.WorkspaceRef || p.Status.WorkspaceID == wsID {
			peers = append(peers, p)
		}
	}
	return peers, nil
}

// older reports whether a was created before b, breaking ties by name.
func older(a, b *v1alpha1.MulticaMember) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.CreationTimestamp.Before(&b.CreationTimestamp)
	}
	return a.Name < b.Name
}

func findMember(members []multicaapi.Member, email string) (multicaapi.Member, bool) {
	for _, mem := range members {
		if strings.EqualFold(mem.Email, email) {
			return mem, true
		}
	}
	return multicaapi.Member{}, false
}

func findInvitation(invs []multicaapi.Invitation, email string) (multicaapi.Invitation, bool) {
	for _, inv := range invs {
		if strings.EqualFold(inv.InviteeEmail, email) {
			return inv, true
		}
	}
	return multicaapi.Invitation{}, false
}

// SetupWithManager registers the controller.
func (r *MemberReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&v1alpha1.MulticaMember{}).Complete(r)
}
