package controller

import (
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
)

func issueStatus(name string) *v1alpha1.MulticaIssueStatus {
	return &v1alpha1.MulticaIssueStatus{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaIssueStatusSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Key: "qa", Name: "QA",
			Category: v1alpha1.IssueStatusCategoryStarted, Color: "#ff8800", Icon: "ThreeQuarters",
		},
	}
}

func TestIssueStatusCreateIsIdempotent(t *testing.T) {
	e := newEnv(t, issueStatus("qa"), readyWorkspace())
	r := &IssueStatusReconciler{e.base()}
	e.mustReconcile(r, "qa")
	e.mustReconcile(r, "qa")

	var st v1alpha1.MulticaIssueStatus
	e.get("qa", &st)
	wantReady(t, &st, v1alpha1.ReasonReady)
	if remote, _ := e.srv.IssueStatus(st.Status.StatusID); remote.Key != "qa" || remote.Icon != "three_quarters" {
		t.Fatalf("remote %+v", remote)
	}
	if n := e.count(http.MethodPatch, "/api/issue-statuses"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
}

func TestIssueStatusAdoptsKey(t *testing.T) {
	obj := issueStatus("qa")
	obj.Spec.AdoptionPolicy = v1alpha1.AdoptionPolicyAdopt
	e := newEnv(t, obj, readyWorkspace())
	existing, err := e.api().CreateIssueStatus(t.Context(), "ws-1", multicaapi.IssueStatusRequest{Key: "qa", Name: "Old", Category: "started", Color: "#000000"})
	if err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(&IssueStatusReconciler{e.base()}, "qa")
	var st v1alpha1.MulticaIssueStatus
	e.get("qa", &st)
	if remote, _ := e.srv.IssueStatus(existing.ID); !st.Status.Adopted || remote.Name != "QA" {
		t.Fatalf("remote %+v, status %+v", remote, st.Status)
	}
}

func TestIssueStatusArchiveWaitsWhileInUse(t *testing.T) {
	obj := issueStatus("qa")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyArchive
	e := newEnv(t, obj, readyWorkspace())
	r := &IssueStatusReconciler{e.base()}
	e.mustReconcile(r, "qa")
	e.srv.MarkInUse("qa")

	var st v1alpha1.MulticaIssueStatus
	e.get("qa", &st)
	e.delete(&st)
	e.mustReconcile(r, "qa")
	e.get("qa", &st)
	wantReady(t, &st, v1alpha1.ReasonInUse)
}

func TestIssueStatusArchivedRemotelyConflicts(t *testing.T) {
	e := newEnv(t, issueStatus("qa"), readyWorkspace())
	r := &IssueStatusReconciler{e.base()}
	e.mustReconcile(r, "qa")
	var st v1alpha1.MulticaIssueStatus
	e.get("qa", &st)
	if err := e.api().ArchiveIssueStatus(t.Context(), "ws-1", st.Status.StatusID); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "qa")
	e.get("qa", &st)
	wantReady(t, &st, v1alpha1.ReasonConflict)
}
