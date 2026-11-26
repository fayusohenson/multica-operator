package controller

import (
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

func workflow(name string) *v1alpha1.MulticaIssueWorkflow {
	return &v1alpha1.MulticaIssueWorkflow{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaIssueWorkflowSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "Delivery",
			// Out of board order and without done or cancelled, as people write it.
			Steps: &[]v1alpha1.WorkflowStep{
				{Status: "qa", Handler: &v1alpha1.WorkflowHandler{Type: v1alpha1.WorkflowHandlerAgent, Name: "lead"}, Instructions: "Test it.", Next: "done"},
				{Status: "todo"},
				{Status: "in_progress", Handler: &v1alpha1.WorkflowHandler{Type: v1alpha1.WorkflowHandlerProjectLead}},
			},
		},
	}
}

func TestIssueWorkflowStepsConverge(t *testing.T) {
	e := newEnv(t, workflow("delivery"), readyAgent("lead", "agent-lead"), readyWorkspace())
	r := &IssueWorkflowReconciler{e.base()}
	e.mustReconcile(r, "delivery")
	e.mustReconcile(r, "delivery")

	var wf v1alpha1.MulticaIssueWorkflow
	e.get("delivery", &wf)
	wantReady(t, &wf, v1alpha1.ReasonReady)
	remote, _ := e.srv.IssueWorkflow(wf.Status.WorkflowID)
	var keys []string
	for _, s := range remote.Steps {
		keys = append(keys, s.StatusKey)
	}
	if len(keys) != 5 || keys[0] != "todo" || keys[1] != "qa" || keys[3] != "done" || remote.Steps[1].Handler.ID != "agent-lead" {
		t.Fatalf("steps %+v", remote.Steps)
	}
	if n := e.count(http.MethodPatch, "/api/issue-workflows"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
}

func TestIssueWorkflowNeedsStatusMapping(t *testing.T) {
	e := newEnv(t, workflow("delivery"), readyAgent("lead", "agent-lead"), readyWorkspace(), project("q4"))
	r := &IssueWorkflowReconciler{e.base()}
	e.mustReconcile(r, "delivery")

	// A project uses the workflow, and its issues are on qa.
	pr := &ProjectReconciler{e.base()}
	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	prj.Spec.WorkflowRef = &v1alpha1.MulticaRef{Name: "delivery"}
	e.update(&prj)
	e.mustReconcile(pr, "q4")
	e.get("q4", &prj)
	if remote, _ := e.srv.Project(prj.Status.ProjectID); remote.WorkflowID == "" {
		t.Fatal("project not switched to the workflow")
	}
	e.srv.MarkInUse("qa")

	var wf v1alpha1.MulticaIssueWorkflow
	e.get("delivery", &wf)
	steps := (*wf.Spec.Steps)[1:]
	wf.Spec.Steps = &steps
	e.update(&wf)
	e.mustReconcile(r, "delivery")
	e.get("delivery", &wf)
	wantReady(t, &wf, v1alpha1.ReasonStatusMappingRequired)

	wf.Spec.StatusMapping = map[string]string{"qa": "in_progress"}
	e.update(&wf)
	e.mustReconcile(r, "delivery")
	e.get("delivery", &wf)
	wantReady(t, &wf, v1alpha1.ReasonReady)

	// Deletion waits for the project.
	wf.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e.update(&wf)
	e.delete(&wf)
	e.mustReconcile(r, "delivery")
	e.get("delivery", &wf)
	wantReady(t, &wf, v1alpha1.ReasonInUse)
}

func TestIssueWorkflowFollowsRecreatedSquad(t *testing.T) {
	wf := workflow("delivery")
	wf.Spec.Steps = &[]v1alpha1.WorkflowStep{{Status: "qa", Handler: &v1alpha1.WorkflowHandler{Type: v1alpha1.WorkflowHandlerSquad, Name: "reviews"}}}
	e := newEnv(t, wf, squadObj("reviews"), readyAgent("lead", "agent-lead"), readyWorkspace())
	sr, wr := &SquadReconciler{e.base()}, &IssueWorkflowReconciler{e.base()}
	e.mustReconcile(sr, "reviews")
	e.mustReconcile(wr, "delivery")

	// Archiving the squad out of band hands its steps to the leader.
	var sq v1alpha1.MulticaSquad
	e.get("reviews", &sq)
	if err := e.api().ArchiveSquad(t.Context(), "ws-1", sq.Status.SquadID); err != nil {
		t.Fatal(err)
	}
	e.get("delivery", wf)
	if remote, _ := e.srv.IssueWorkflow(wf.Status.WorkflowID); remote.Steps[1].Handler.ID != "agent-lead" {
		t.Fatalf("steps %+v", remote.Steps)
	}

	e.mustReconcile(sr, "reviews")
	e.mustReconcile(wr, "delivery")
	e.get("reviews", &sq)
	if remote, _ := e.srv.IssueWorkflow(wf.Status.WorkflowID); remote.Steps[1].Handler != (multicaapi.WorkflowHandler{Type: "squad", ID: sq.Status.SquadID}) {
		t.Fatalf("steps %+v, squad %s", remote.Steps, sq.Status.SquadID)
	}
}
