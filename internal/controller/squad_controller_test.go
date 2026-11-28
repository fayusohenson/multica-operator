package controller

import (
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func squadObj(name string) *v1alpha1.MulticaSquad {
	return &v1alpha1.MulticaSquad{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaSquadSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "Reviews", Instructions: "Split the work.", HandoffMode: v1alpha1.SquadHandoffModeDirect,
			Leader: v1alpha1.MulticaRef{Name: "lead"},
			Members: &[]v1alpha1.SquadMember{
				{Agent: &v1alpha1.MulticaRef{ID: "agent-x"}, Role: "reviewer"},
				{User: &v1alpha1.MulticaRef{ID: "user-1"}},
			},
		},
	}
}

func roles(members []multicaapi.SquadMember) map[string]string {
	out := map[string]string{}
	for _, m := range members {
		out[m.MemberType+"/"+m.MemberID] = m.Role
	}
	return out
}

func TestSquadMembersConverge(t *testing.T) {
	e := newEnv(t, squadObj("reviews"), readyAgent("lead", "agent-lead"), readyWorkspace())
	r := &SquadReconciler{e.base()}
	e.mustReconcile(r, "reviews")

	var sq v1alpha1.MulticaSquad
	e.get("reviews", &sq)
	wantReady(t, &sq, v1alpha1.ReasonReady)
	remote, members, _ := e.srv.Squad(sq.Status.SquadID)
	got := roles(members)
	if remote.Instructions != "Split the work." || remote.HandoffMode != "direct" || remote.LeaderID != "agent-lead" || len(got) != 3 ||
		got["agent/agent-lead"] != "leader" || got["agent/agent-x"] != "reviewer" || got["member/user-1"] != "" {
		t.Fatalf("remote %+v, members %v", remote, got)
	}

	// A new leader takes over; the old one and user-1 are dropped.
	sq.Spec.Leader = v1alpha1.MulticaRef{ID: "agent-x"}
	sq.Spec.Members = &[]v1alpha1.SquadMember{}
	e.update(&sq)
	e.mustReconcile(r, "reviews")
	_, members, _ = e.srv.Squad(sq.Status.SquadID)
	if got := roles(members); len(got) != 1 || got["agent/agent-x"] != "leader" {
		t.Fatalf("members %v", got)
	}
}

func TestSquadRecreatedWhenArchivedRemotely(t *testing.T) {
	e := newEnv(t, squadObj("reviews"), readyAgent("lead", "agent-lead"), readyWorkspace())
	r := &SquadReconciler{e.base()}
	e.mustReconcile(r, "reviews")

	var sq v1alpha1.MulticaSquad
	e.get("reviews", &sq)
	old := sq.Status.SquadID
	if err := e.api().ArchiveSquad(t.Context(), "ws-1", old); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "reviews")
	e.get("reviews", &sq)
	if remote, _, ok := e.srv.Squad(sq.Status.SquadID); sq.Status.SquadID == old || !ok || remote.ArchivedAt != nil {
		t.Fatal("archived squad not recreated")
	}
}

func TestSquadArchivedOnDelete(t *testing.T) {
	obj := squadObj("reviews")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyArchive
	e := newEnv(t, obj, readyAgent("lead", "agent-lead"), readyWorkspace())
	r := &SquadReconciler{e.base()}
	e.mustReconcile(r, "reviews")

	var sq v1alpha1.MulticaSquad
	e.get("reviews", &sq)
	e.delete(&sq)
	e.mustReconcile(r, "reviews")
	if remote, _, _ := e.srv.Squad(sq.Status.SquadID); remote.ArchivedAt == nil {
		t.Fatal("squad not archived")
	}
	if e.exists("reviews", &v1alpha1.MulticaSquad{}) {
		t.Fatal("finalizer not released")
	}
}

func TestSquadWaitsForLeader(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
		objs   []client.Object
	}{
		{"missing", v1alpha1.ReasonReferenceUnavailable, nil},
		{"without ID", v1alpha1.ReasonReferenceUnresolved, []client.Object{agent("lead")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, append(tc.objs, squadObj("reviews"), readyWorkspace())...)
			e.mustReconcile(&SquadReconciler{e.base()}, "reviews")
			var sq v1alpha1.MulticaSquad
			e.get("reviews", &sq)
			wantReady(t, &sq, tc.reason)
		})
	}
}
