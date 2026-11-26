package controller

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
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

func TestProjectPrivateMembers(t *testing.T) {
	obj := project("q4")
	obj.Spec.Lead = &v1alpha1.ProjectLead{Type: v1alpha1.ProjectLeadTypeMember, ID: "user-lead"}
	obj.Spec.Visibility = v1alpha1.ProjectVisibilityPrivate
	obj.Spec.Members = &[]v1alpha1.MulticaRef{{Name: "alice"}, {ID: "user-bob"}}
	alice := member("alice")
	alice.Status.UserID = "user-alice"
	e := newEnv(t, obj, alice, readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	wantReady(t, &prj, v1alpha1.ReasonReady)
	id := prj.Status.ProjectID
	if err := e.api().AddProjectMembers(t.Context(), "ws-1", id, []string{"user-eve"}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "q4")
	got := e.srv.ProjectMembers(id)
	slices.Sort(got)
	if want := []string{fake.AdminUserID, "user-alice", "user-bob", "user-lead"}; !slices.Equal(got, want) {
		t.Fatalf("members %v, want %v", got, want)
	}

	// An owner rejoins a private project it was removed from.
	e.srv.RemoveProjectMember(id, fake.AdminUserID)
	e.mustReconcile(r, "q4")
	e.get("q4", &prj)
	if prj.Status.ProjectID != id || !slices.Contains(e.srv.ProjectMembers(id), fake.AdminUserID) {
		t.Fatalf("project %s not rejoined: %+v", id, prj.Status)
	}

	// An admin cannot rejoin, and must not create a second project.
	e.srv.DisownWorkspace("ws-1")
	e.srv.RemoveProjectMember(id, fake.AdminUserID)
	e.mustReconcile(r, "q4")
	e.get("q4", &prj)
	wantReady(t, &prj, v1alpha1.ReasonConflict)
	creates := 0
	for _, req := range e.srv.Requests() {
		if req.Method == http.MethodPost && req.Path == "/api/projects" {
			creates++
		}
	}
	if prj.Status.ProjectID != id || creates != 1 {
		t.Fatalf("project recreated: %+v", prj.Status)
	}
}

func TestProjectRepositories(t *testing.T) {
	obj := project("q4")
	obj.Spec.Repositories = &[]v1alpha1.ProjectRepository{{URL: "https://github.com/acme/api"}, {URL: "https://github.com/acme/web", Ref: "main"}}
	e := newEnv(t, obj, readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	path := "/api/projects/" + prj.Status.ProjectID + "/resources"
	if e.count(http.MethodPost, path) != 2 || e.count(http.MethodPut, path) != 0 {
		t.Fatal("second reconcile created or updated again")
	}

	prj.Spec.Repositories = &[]v1alpha1.ProjectRepository{{URL: "https://github.com/acme/web", Label: "Web"}}
	e.update(&prj)
	e.mustReconcile(r, "q4")
	res := e.srv.ProjectResources(prj.Status.ProjectID)
	if len(res) != 1 || string(res[0].ResourceRef) != `{"url":"https://github.com/acme/web"}` || res[0].Label != "Web" || res[0].Position != 0 {
		t.Fatalf("resources %+v", res)
	}
}

// A project the admin account neither created nor may delete is left in
// place, releasing the finalizer.
func TestProjectDeleteForbidden(t *testing.T) {
	e := newEnv(t, readyWorkspace())
	for _, u := range []string{"user-bob", fake.AdminUserID} {
		if err := e.srv.SetMember(t.Context(), "ws-1", u, "member"); err != nil {
			t.Fatal(err)
		}
	}
	bob, _ := e.srv.CreateToken(t.Context(), "user-bob", "bob", 0)
	asBob := multicaapi.New(multicaapi.Config{BaseURL: fake.URL, Token: bob.Value, HTTPClient: e.srv.Client()})
	remote, err := asBob.CreateProject(t.Context(), "ws-1", multicaapi.ProjectRequest{Title: "Q4 launch"})
	if err != nil {
		t.Fatal(err)
	}
	obj := project("q4")
	obj.Spec.DeletionPolicy, obj.Status.ProjectID = v1alpha1.DeletionPolicyDelete, remote.ID
	if err := e.c.Create(t.Context(), obj); err != nil {
		t.Fatal(err)
	}
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	if prj.Status.ProjectID != remote.ID {
		t.Fatalf("project ID %q, want %q", prj.Status.ProjectID, remote.ID)
	}
	e.delete(&prj)
	e.mustReconcile(r, "q4")
	if _, ok := e.srv.Project(remote.ID); !ok || e.exists("q4", &prj) {
		t.Fatal("project deleted, or finalizer not released")
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "Warning Orphaned") {
		t.Fatalf("event %q", ev)
	}
}

// The branch hint Multica keeps on a repository survives updating it.
func TestProjectRepositoryKeepsBranchHint(t *testing.T) {
	obj := project("q4")
	obj.Spec.Repositories = &[]v1alpha1.ProjectRepository{{URL: "https://github.com/acme/api"}}
	e := newEnv(t, obj, readyWorkspace())
	r := &ProjectReconciler{e.base()}
	e.mustReconcile(r, "q4")

	var prj v1alpha1.MulticaProject
	e.get("q4", &prj)
	id := prj.Status.ProjectID
	res := e.srv.ProjectResources(id)
	hinted := `{"url":"https://github.com/acme/api","default_branch_hint":"trunk"}`
	if _, err := e.api().UpdateProjectResource(t.Context(), "ws-1", id, res[0].ID,
		multicaapi.ProjectResourceRequest{ResourceRef: json.RawMessage(hinted)}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "q4")
	path := "/api/projects/" + id + "/resources"
	puts := e.count(http.MethodPut, path)

	e.get("q4", &prj)
	prj.Spec.Repositories = &[]v1alpha1.ProjectRepository{{URL: "https://github.com/acme/api", Ref: "main", Label: "API"}}
	e.update(&prj)
	e.mustReconcile(r, "q4")
	e.mustReconcile(r, "q4")
	res = e.srv.ProjectResources(id)
	if len(res) != 1 || string(res[0].ResourceRef) != `{"url":"https://github.com/acme/api","default_branch_hint":"trunk","ref":"main"}` || res[0].Label != "API" {
		t.Fatalf("resources %+v", res)
	}
	if n := e.count(http.MethodPut, path) - puts; n != 1 {
		t.Fatalf("%d updates, want 1", n)
	}
}
