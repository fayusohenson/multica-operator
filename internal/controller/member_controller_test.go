package controller

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func member(name string) *v1alpha1.MulticaMember {
	return &v1alpha1.MulticaMember{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaMemberSpec{
			ServerRef:    serverRef(),
			WorkspaceRef: v1alpha1.MulticaWorkspaceRef{Name: "ops"},
			Email:        "Ada@Example.com",
			Role:         v1alpha1.MemberRoleAdmin,
		},
	}
}

// newMemberEnv is newEnv with the MulticaWorkspace "ops" for ws-1, and the
// remote workspaces ws-1 and ws-2.
func newMemberEnv(t *testing.T, objs ...client.Object) *env {
	t.Helper()
	e := newEnv(t, append(objs, readyWorkspace())...)
	e.srv.AddWorkspace("ws-1")
	e.srv.AddWorkspace("ws-2")
	return e
}

// seedMember makes ada a member of ws-1 with role.
func seedMember(e *env, role string) string {
	e.t.Helper()
	userID, _ := e.srv.EnsureUser(e.t.Context(), "ada@example.com", "Ada")
	if err := e.srv.SetMember(e.t.Context(), "ws-1", userID, role); err != nil {
		e.t.Fatal(err)
	}
	return userID
}

func TestMemberInvitedUntilAccepted(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonInvited)
	inv, ok := e.srv.Invitation(m.Status.InvitationID)
	if !ok || inv.InviteeEmail != "ada@example.com" || inv.Role != "admin" || m.Status.WorkspaceID != "ws-1" {
		t.Fatalf("invitation %+v, status %+v", inv, m.Status)
	}
	if n := e.count(http.MethodPost, "/api/workspaces/ws-1/members"); n != 1 {
		t.Fatalf("%d invitations sent, want 1", n)
	}

	memberID, ok := e.srv.AcceptInvitation(inv.ID)
	if !ok {
		t.Fatal("accept failed")
	}
	e.mustReconcile(r, "ada")
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonReady)
	if m.Status.MemberID != memberID || m.Status.UserID == "" || m.Status.InvitationID != "" {
		t.Fatalf("status %+v", m.Status)
	}
	if role, _ := e.srv.Member("ws-1", m.Status.UserID); role != "admin" {
		t.Fatalf("role %q", role)
	}
}

// adopting is member with adoptionPolicy Adopt.
func adopting(name string) *v1alpha1.MulticaMember {
	m := member(name)
	m.Spec.AdoptionPolicy = v1alpha1.AdoptionPolicyAdopt
	return m
}

func TestMemberExistingConflicts(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	userID := seedMember(e, "member")
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if role, ok := e.srv.Member("ws-1", userID); !ok || role != "member" {
		t.Fatalf("a membership this resource did not create was changed: %q %v", role, ok)
	}
}

func TestMemberExistingInvitationConflicts(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	inv, err := e.api().CreateInvitation(t.Context(), "ws-1", multicaapi.InvitationRequest{Email: "ada@example.com", Role: "member"})
	if err != nil {
		t.Fatal(err)
	}
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if got, _ := e.srv.Invitation(inv.ID); got.Status != "pending" {
		t.Fatalf("an invitation this resource did not send was revoked: %+v", got)
	}
}

func TestMemberUnsetRoleIsLeftAlone(t *testing.T) {
	obj := adopting("ada")
	obj.Spec.Role = ""
	e := newMemberEnv(t, obj)
	userID := seedMember(e, "admin")
	e.mustReconcile(&MemberReconciler{e.base()}, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonReady)
	if role, _ := e.srv.Member("ws-1", userID); role != "admin" || !m.Status.Adopted {
		t.Fatalf("role %q, adopted %v", role, m.Status.Adopted)
	}
}

func TestMemberRoleDriftIsCorrected(t *testing.T) {
	e := newMemberEnv(t, adopting("ada"))
	userID := seedMember(e, "member")
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonReady)
	if role, _ := e.srv.Member("ws-1", userID); role != "admin" || m.Status.UserID != userID {
		t.Fatalf("role %q, status %+v", role, m.Status)
	}
	if e.count(http.MethodPost, "/api/workspaces/ws-1/members") != 0 {
		t.Fatal("invited an existing member")
	}
	e.mustReconcile(r, "ada")
	if n := e.count(http.MethodPatch, "/api/workspaces/ws-1/members/"); n != 1 {
		t.Fatalf("%d role updates, want 1", n)
	}
}

func TestMemberOwnerIsLeftAlone(t *testing.T) {
	e := newMemberEnv(t, adopting("ada"))
	userID := seedMember(e, "owner")
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonNotConverged)
	if e.count(http.MethodPatch, "/api/workspaces/") != 0 {
		t.Fatal("changed the owner's role")
	}

	e.delete(&m)
	e.mustReconcile(r, "ada")
	if role, _ := e.srv.Member("ws-1", userID); role != "owner" {
		t.Fatal("removed the owner")
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "OwnerKept") {
		t.Fatalf("event %q", ev)
	}
	if e.exists("ada", &v1alpha1.MulticaMember{}) {
		t.Fatal("finalizer not released")
	}
}

func TestMemberReinvitedAfterExpiry(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	old := m.Status.InvitationID
	if m.Status.InvitationExpiresAt == nil || time.Until(m.Status.InvitationExpiresAt.Time) < 6*24*time.Hour {
		t.Fatalf("expiry %v", m.Status.InvitationExpiresAt)
	}
	e.srv.ExpireInvitation(old)
	expire(e, &m)

	e.mustReconcile(r, "ada")
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonInvited)
	if inv, _ := e.srv.Invitation(m.Status.InvitationID); m.Status.InvitationID == old || inv.Status != "pending" {
		t.Fatalf("not re-invited: %+v", inv)
	}
}

// expire moves the recorded expiry into the past, as time passing would.
func expire(e *env, m *v1alpha1.MulticaMember) {
	e.t.Helper()
	m.Status.InvitationExpiresAt = &metav1.Time{Time: time.Now().Add(-time.Minute)}
	if err := e.c.Status().Update(e.t.Context(), m); err != nil {
		e.t.Fatal(err)
	}
}

func TestMemberDeclinedNotResent(t *testing.T) {
	for name, end := range map[string]func(e *env, id string){
		"declined": func(e *env, id string) { e.srv.DeclineInvitation(id) },
		"revoked": func(e *env, id string) {
			if err := e.api().RevokeInvitation(e.t.Context(), "ws-1", id); err != nil {
				e.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newMemberEnv(t, member("ada"))
			r := &MemberReconciler{e.base()}
			e.mustReconcile(r, "ada")
			var m v1alpha1.MulticaMember
			e.get("ada", &m)
			old := m.Status.InvitationID
			end(e, old)

			res, err := e.reconcile(r, "ada")
			e.get("ada", &m)
			wantReady(t, &m, v1alpha1.ReasonInvitationDeclined)
			if err != nil || res.RequeueAfter == 0 || e.count(http.MethodPost, "/api/workspaces/ws-1/members") != 1 {
				t.Fatalf("re-sent a declined invitation: %+v %v", res, err)
			}

			// A spec change re-sends it.
			m.Spec.Role = v1alpha1.MemberRoleMember
			m.Generation++
			e.update(&m)
			e.mustReconcile(r, "ada")
			e.get("ada", &m)
			wantReady(t, &m, v1alpha1.ReasonInvited)
			if inv, _ := e.srv.Invitation(m.Status.InvitationID); m.Status.InvitationID == old || inv.Role != "member" {
				t.Fatalf("not re-invited: %+v", inv)
			}
		})
	}
}

func TestMemberRateLimited(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	r := &MemberReconciler{e.base()}
	for range 6 {
		inv, err := e.api().CreateInvitation(t.Context(), "ws-2", multicaapi.InvitationRequest{Email: "ada@example.com"})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.api().RevokeInvitation(t.Context(), "ws-2", inv.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.reconcile(r, "ada"); err == nil {
		t.Fatal("want an error")
	}
	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonRemoteError)
}

func TestMemberDeletionAfterWorkspace(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	var m v1alpha1.MulticaMember
	e.get("ada", &m)

	if err := e.api().DeleteWorkspace(t.Context(), "ws-1"); err != nil {
		t.Fatal(err)
	}
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if e.exists("ada", &v1alpha1.MulticaMember{}) {
		t.Fatal("finalizer not released after the workspace was deleted")
	}
}

func TestMemberDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy     v1alpha1.DeletionPolicy
		wantMember bool
	}{{v1alpha1.DeletionPolicyOrphan, true}, {v1alpha1.DeletionPolicyDelete, false}, {"", false}} {
		t.Run("invited/"+string(tc.policy), func(t *testing.T) {
			obj := member("ada")
			obj.Spec.DeletionPolicy = tc.policy
			e := newMemberEnv(t, obj)
			r := &MemberReconciler{e.base()}
			e.mustReconcile(r, "ada")
			var m v1alpha1.MulticaMember
			e.get("ada", &m)
			// The workspace may be gone first, e.g. during namespace deletion.
			e.delete(readyWorkspace())
			e.delete(&m)
			e.mustReconcile(r, "ada")
			if inv, _ := e.srv.Invitation(m.Status.InvitationID); inv.Status != "revoked" {
				t.Fatalf("invitation %+v not revoked", inv)
			}
			if e.exists("ada", &v1alpha1.MulticaMember{}) {
				t.Fatal("finalizer not released")
			}
		})
		t.Run("member/"+string(tc.policy), func(t *testing.T) {
			obj := adopting("ada")
			obj.Spec.DeletionPolicy = tc.policy
			e := newMemberEnv(t, obj)
			userID := seedMember(e, "admin")
			r := &MemberReconciler{e.base()}
			e.mustReconcile(r, "ada")
			var m v1alpha1.MulticaMember
			e.get("ada", &m)
			e.delete(&m)
			e.mustReconcile(r, "ada")
			if _, ok := e.srv.Member("ws-1", userID); ok != tc.wantMember {
				t.Fatalf("member exists = %v, want %v", ok, tc.wantMember)
			}
		})
	}
}

func TestMemberDeletionWithoutAdminToken(t *testing.T) {
	e := newMemberEnv(t, member("ada"))
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	var m v1alpha1.MulticaMember
	e.get("ada", &m)

	e.delete(&corev1.Secret{ObjectMeta: meta("admin")})
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if ev := <-e.events.Events; !strings.Contains(ev, "Orphaned") {
		t.Fatalf("event %q", ev)
	}
	if inv, _ := e.srv.Invitation(m.Status.InvitationID); inv.Status != "pending" || e.exists("ada", &v1alpha1.MulticaMember{}) {
		t.Fatalf("invitation %+v, or finalizer not released", inv)
	}
}

// Two MulticaMembers for the same person and workspace: the older one manages
// the membership, and deleting it hands the membership to the other.
func TestMemberConflict(t *testing.T) {
	// Only the older adopts the existing membership; the other takes it over.
	first, second := adopting("ada"), member("ada-again")
	first.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	second.CreationTimestamp = metav1.NewTime(time.Now())
	second.Spec.Email, second.Spec.Role = "ada@example.com", v1alpha1.MemberRoleMember
	e := newMemberEnv(t, first, second)
	userID := seedMember(e, "admin")
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	e.mustReconcile(r, "ada-again")
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada-again", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	if role, _ := e.srv.Member("ws-1", userID); role != "admin" {
		t.Fatalf("role %q, want the older resource's admin", role)
	}
	if n := e.count(http.MethodPatch, "/api/workspaces/ws-1/members"); n != 0 {
		t.Fatalf("%d role changes; the resources fought", n)
	}

	e.get("ada", &m)
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if _, ok := e.srv.Member("ws-1", userID); !ok {
		t.Fatal("deleting the older resource removed a membership the other declares")
	}
	e.mustReconcile(r, "ada-again")
	e.get("ada-again", &m)
	wantReady(t, &m, v1alpha1.ReasonReady)
	if role, _ := e.srv.Member("ws-1", userID); role != "member" {
		t.Fatalf("role %q after hand-over, want member", role)
	}
}

// An older resource that owns nothing hands nothing over: the younger then
// reports Conflict, and deleting either keeps a membership neither created.
func TestMemberConflictWithoutOwnership(t *testing.T) {
	first, second := member("ada"), member("ada-again")
	first.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	second.CreationTimestamp = metav1.NewTime(time.Now())
	e := newMemberEnv(t, first, second)
	userID := seedMember(e, "admin")
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada")
	e.mustReconcile(r, "ada-again")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	e.delete(&m)
	e.mustReconcile(r, "ada")

	e.mustReconcile(r, "ada-again")
	e.get("ada-again", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	if m.Status.Adopted {
		t.Fatal("ownership was handed over by a resource that owned nothing")
	}
	e.delete(&m)
	e.mustReconcile(r, "ada-again")
	if _, ok := e.srv.Member("ws-1", userID); !ok {
		t.Fatal("deleting the resources removed a membership neither created")
	}
}

// A younger resource that has not yet inherited ownership gets nothing handed
// over: the older one releases its own invitation, and the younger re-invites.
func TestMemberHandOverNeedsInheritedOwnership(t *testing.T) {
	first, second := member("ada"), member("ada-again")
	first.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	second.CreationTimestamp = metav1.NewTime(time.Now())
	e := newMemberEnv(t, first, second)
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada-again") // the older owns nothing yet
	e.mustReconcile(r, "ada")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonInvited)
	invitation := m.Status.InvitationID
	e.delete(&m)
	e.mustReconcile(r, "ada")
	if inv, _ := e.srv.Invitation(invitation); inv.Status != "revoked" {
		t.Fatalf("invitation %+v was left for a resource that did not own it", inv)
	}

	e.mustReconcile(r, "ada-again")
	e.get("ada-again", &m)
	wantReady(t, &m, v1alpha1.ReasonInvited)
}

// Duplicates naming the workspace differently converge: the older manages
// what the younger created first, and the younger reports Conflict.
func TestMemberDuplicatesConverge(t *testing.T) {
	first, second := member("ada"), member("ada-again")
	first.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	second.CreationTimestamp = metav1.NewTime(time.Now())
	second.Spec.WorkspaceRef = v1alpha1.MulticaWorkspaceRef{WorkspaceID: "ws-1"}
	e := newMemberEnv(t, first, second)
	r := &MemberReconciler{e.base()}
	e.mustReconcile(r, "ada-again") // invites before the older has a status
	e.mustReconcile(r, "ada")
	e.mustReconcile(r, "ada-again")

	var m v1alpha1.MulticaMember
	e.get("ada", &m)
	wantReady(t, &m, v1alpha1.ReasonInvited)
	e.get("ada-again", &m)
	wantReady(t, &m, v1alpha1.ReasonConflict)
	if n := e.count(http.MethodPost, "/api/workspaces/ws-1/members"); n != 1 {
		t.Fatalf("%d invitations sent, want 1", n)
	}
}
