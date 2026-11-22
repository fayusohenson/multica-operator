package controller

import (
	"net/http"
	"slices"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

func skill(name string) *v1alpha1.MulticaSkill {
	return &v1alpha1.MulticaSkill{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaSkillSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "Triage", Content: "# Triage",
			Files: &[]v1alpha1.SkillFile{{Path: "b.md", Content: "b"}, {Path: "a.md", Content: "a"}},
		},
	}
}

func TestSkillCreateIsIdempotent(t *testing.T) {
	e := newEnv(t, skill("triage"), readyWorkspace())
	r := &SkillReconciler{e.base()}
	e.mustReconcile(r, "triage")
	e.mustReconcile(r, "triage")

	var sk v1alpha1.MulticaSkill
	e.get("triage", &sk)
	wantReady(t, &sk, v1alpha1.ReasonReady)
	remote, _ := e.srv.Skill(sk.Status.SkillID)
	if remote.Content != "# Triage" || len(remote.Files) != 2 {
		t.Fatalf("remote %+v", remote)
	}
	// Files listed and returned in other orders are not drift.
	if n := e.count(http.MethodPut, "/api/skills"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}

	sk.Spec.Files = &[]v1alpha1.SkillFile{}
	e.update(&sk)
	e.mustReconcile(r, "triage")
	if remote, _ := e.srv.Skill(sk.Status.SkillID); len(remote.Files) != 0 {
		t.Fatalf("files not replaced: %+v", remote.Files)
	}
}

func TestSkillAdoption(t *testing.T) {
	for _, tc := range []struct {
		policy v1alpha1.AdoptionPolicy
		reason string
	}{{v1alpha1.AdoptionPolicyNever, v1alpha1.ReasonConflict}, {v1alpha1.AdoptionPolicyAdopt, v1alpha1.ReasonReady}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := skill("triage")
			obj.Spec.AdoptionPolicy = tc.policy
			e := newEnv(t, obj, readyWorkspace())
			existing, err := e.api().CreateSkill(t.Context(), "ws-1", multicaapi.SkillRequest{Name: "Triage"})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = e.reconcile(&SkillReconciler{e.base()}, "triage")

			var sk v1alpha1.MulticaSkill
			e.get("triage", &sk)
			wantReady(t, &sk, tc.reason)
			remote, _ := e.srv.Skill(existing.ID)
			if adopted := remote.Content == "# Triage"; adopted != (tc.policy == v1alpha1.AdoptionPolicyAdopt) || sk.Status.Adopted != adopted {
				t.Fatalf("remote %+v, status %+v", remote, sk.Status)
			}
		})
	}
}

func TestSkillDeletionPolicyDelete(t *testing.T) {
	obj := skill("triage")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newEnv(t, obj, readyWorkspace())
	r := &SkillReconciler{e.base()}
	e.mustReconcile(r, "triage")

	var sk v1alpha1.MulticaSkill
	e.get("triage", &sk)
	e.delete(&sk)
	e.mustReconcile(r, "triage")
	if _, ok := e.srv.Skill(sk.Status.SkillID); ok {
		t.Fatal("skill not deleted")
	}
}

func TestAgentSkillRefs(t *testing.T) {
	obj := agent("reviewer")
	obj.Spec.SkillIDs = &[]string{"s-literal"}
	obj.Spec.SkillRefs = []v1alpha1.LocalObjectReference{{Name: "triage"}}
	e := newEnv(t, obj, skill("triage"), readyWorkspace())
	r := &AgentReconciler{e.base()}
	if _, err := e.reconcile(r, "reviewer"); err != nil {
		t.Fatal(err)
	}
	var agt v1alpha1.MulticaAgent
	e.get("reviewer", &agt)
	wantReady(t, &agt, v1alpha1.ReasonReferenceUnresolved)

	e.mustReconcile(&SkillReconciler{e.base()}, "triage")
	e.mustReconcile(r, "reviewer")
	var sk v1alpha1.MulticaSkill
	e.get("triage", &sk)
	e.get("reviewer", &agt)
	remote, _ := e.srv.Agent(agt.Status.AgentID)
	if len(remote.Skills) != 2 || !slices.Contains(skillIDs(remote), "s-literal") {
		t.Fatalf("skills %+v, want s-literal and %s", remote.Skills, sk.Status.SkillID)
	}
	e.mustReconcile(r, "reviewer")
	if n := e.count(http.MethodPut, "/api/agents/"+agt.Status.AgentID+"/skills"); n != 0 {
		t.Fatalf("%d skill updates without drift", n)
	}
}
