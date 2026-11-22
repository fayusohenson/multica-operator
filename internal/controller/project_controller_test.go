package controller

import (
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
)

func project(name string) *v1alpha1.MulticaProject {
	return &v1alpha1.MulticaProject{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaProjectSpec{
			ServerRef:    serverRef(),
			WorkspaceRef: v1alpha1.MulticaWorkspaceRef{Name: "ops"},
			Title:        "Q4 launch",
			Lead:         &v1alpha1.ProjectLead{Type: v1alpha1.ProjectLeadTypeAgent, ID: "agent-1"},
			DueDate:      "2026-12-31",
		},
	}
}

func readyWorkspace() *v1alpha1.MulticaWorkspace {
	ws := workspace("ops")
	ws.Status.WorkspaceID = "ws-1"
	return ws
}

func TestProjectCreateIsIdempotent(t *testing.T) {
	e := newEnv(t, project("q4"), readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	wantReady(t, &prj, v1alpha1.ReasonReady)
	remote, _ := e.srv.Project(prj.Status.ProjectID)
	if remote.Title != "Q4 launch" || remote.LeadType != "agent" || remote.LeadID != "agent-1" || remote.DueDate != "2026-12-31" {
		t.Fatalf("remote %+v", remote)
	}
	if e.count(http.MethodPost, "/api/projects") != 1 || e.count(http.MethodPut, "/api/projects") != 0 {
		t.Fatal("second reconcile created or updated again")
	}
}

func TestProjectWaitsForWorkspace(t *testing.T) {
	e := newEnv(t, project("q4"), workspace("ops"))
	res, err := e.reconcile(&ProjectReconciler{e.base()}, "q4")
	if err != nil || res.RequeueAfter == 0 {
		t.Fatalf("want a parked retry, got %+v %v", res, err)
	}
	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	wantReady(t, &prj, v1alpha1.ReasonWorkspaceUnresolved)
}

func TestProjectDriftIsCorrected(t *testing.T) {
	e := newEnv(t, project("q4"), readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	prj.Spec.Status = v1alpha1.ProjectStatusInProgress
	e.update(&prj)
	e.mustReconcile(r, "q4")

	if remote, _ := e.srv.Project(prj.Status.ProjectID); remote.Status != "in_progress" {
		t.Fatalf("status %q", remote.Status)
	}
}

func TestProjectRecreatedWhenRemoteMissing(t *testing.T) {
	e := newEnv(t, project("q4"), readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	if err := e.api().DeleteProject(t.Context(), "ws-1", prj.Status.ProjectID); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "q4")

	old := prj.Status.ProjectID
	e.get("q4", &prj)
	if _, ok := e.srv.Project(prj.Status.ProjectID); !ok || prj.Status.ProjectID == old {
		t.Fatal("project not recreated")
	}
}

func TestProjectDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy     v1alpha1.DeletionPolicy
		wantRemote bool
	}{{v1alpha1.DeletionPolicyOrphan, true}, {v1alpha1.DeletionPolicyDelete, false}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := project("q4")
			obj.Spec.DeletionPolicy = tc.policy
			e := newEnv(t, obj, readyWorkspace())
			r := &ProjectReconciler{e.base()}
			e.mustReconcile(r, "q4")

			var prj v1alpha1.MulticaProject
			e.get("q4", &prj)
			// The workspace may be gone first, e.g. during namespace deletion.
			e.delete(readyWorkspace())
			e.delete(&prj)
			e.mustReconcile(r, "q4")

			if _, ok := e.srv.Project(prj.Status.ProjectID); ok != tc.wantRemote {
				t.Fatalf("remote exists = %v, want %v", ok, tc.wantRemote)
			}
			if e.exists("q4", &v1alpha1.MulticaProject{}) {
				t.Fatal("finalizer not released")
			}
		})
	}
}
