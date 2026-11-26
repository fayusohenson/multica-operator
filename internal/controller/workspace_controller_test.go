package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

func workspace(name string) *v1alpha1.MulticaWorkspace {
	return &v1alpha1.MulticaWorkspace{
		ObjectMeta: meta(name),
		Spec:       v1alpha1.MulticaWorkspaceSpec{ServerRef: serverRef(), Name: "Operations", IssuePrefix: "OPS"},
	}
}

func TestWorkspaceCreateIsIdempotent(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")
	if res, _ := e.reconcile(r, "ops"); res.RequeueAfter != resync {
		t.Fatalf("Ready objects must resync, got %+v", res)
	}

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonReady)
	remote, ok := e.srv.Workspace(ws.Status.WorkspaceID)
	if !ok || remote.Slug != "ops" || remote.IssuePrefix != "OPS" || ws.Status.Slug != "ops" {
		t.Fatalf("remote %+v, status %+v", remote, ws.Status)
	}
	if n := e.count(http.MethodPost, "/api/workspaces"); n != 1 {
		t.Fatalf("%d creates, want 1", n)
	}
	if n := e.count(http.MethodPatch, "/api/workspaces"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}
}

func TestWorkspaceDriftIsCorrected(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	ws.Spec.Context = "Run books live in the wiki."
	e.update(&ws)
	e.mustReconcile(r, "ops")

	if remote, _ := e.srv.Workspace(ws.Status.WorkspaceID); remote.Context != ws.Spec.Context {
		t.Fatalf("context = %q", remote.Context)
	}
}

func TestWorkspaceCreationDisabledIsRejected(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	e.srv.DisableWorkspaceCreation()
	res, err := e.reconcile(&WorkspaceReconciler{e.base()}, "ops")
	if err != nil || res.RequeueAfter != retryUnresolved {
		t.Fatalf("want a retry without error, got %+v %v", res, err)
	}
	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonRejected)
}

func TestWorkspaceExistingSlugConflicts(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newEnv(t, obj)
	existing, err := e.api().CreateWorkspace(t.Context(), multicaapi.WorkspaceRequest{Name: "Legacy", Slug: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonConflict)
	if remote, _ := e.srv.Workspace(existing.ID); remote.Name != "Legacy" || ws.Status.WorkspaceID != "" {
		t.Fatalf("a workspace this resource did not create was modified: %+v", remote)
	}

	// Deleting it with deletionPolicy Delete leaves the workspace alone.
	e.delete(&ws)
	e.mustReconcile(r, "ops")
	if _, ok := e.srv.Workspace(existing.ID); !ok {
		t.Fatal("a workspace this resource did not create was deleted")
	}
}

// A workspace the admin account lost access to answers 404 by ID and 409 by
// slug; it is reported, not duplicated.
func TestWorkspaceLostAccessConflicts(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	ws.Status.WorkspaceID = "ws-elsewhere"
	if err := e.c.Status().Update(t.Context(), &ws); err != nil {
		t.Fatal(err)
	}
	e.srv.HideWorkspaces()
	e.mustReconcile(r, "ops")
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonConflict)
	if n := e.count(http.MethodPost, "/api/workspaces"); n != 2 {
		t.Fatalf("%d creates, want 2", n)
	}
}

func TestWorkspaceRecreatedWhenDeletedRemotely(t *testing.T) {
	e := newEnv(t, workspace("ops"))
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	old := ws.Status.WorkspaceID
	if err := e.api().DeleteWorkspace(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "ops")
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonReady)
	if remote, ok := e.srv.Workspace(ws.Status.WorkspaceID); !ok || ws.Status.WorkspaceID == old || remote.Slug != "ops" || ws.Status.Adopted {
		t.Fatalf("workspace not recreated: %+v", ws.Status)
	}
}

func TestWorkspaceAdoptsExistingSlug(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.AdoptionPolicy = v1alpha1.AdoptionPolicyAdopt
	e := newEnv(t, obj)
	existing, err := e.api().CreateWorkspace(t.Context(), multicaapi.WorkspaceRequest{Name: "Legacy", Slug: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(&WorkspaceReconciler{e.base()}, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	if ws.Status.WorkspaceID != existing.ID || !ws.Status.Adopted {
		t.Fatalf("adopted %q (%v), want %q", ws.Status.WorkspaceID, ws.Status.Adopted, existing.ID)
	}
	if remote, _ := e.srv.Workspace(existing.ID); remote.Name != "Operations" {
		t.Fatalf("adopted workspace not updated: %+v", remote)
	}
}

func TestWorkspaceDeletionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy     v1alpha1.DeletionPolicy
		wantRemote bool
	}{{v1alpha1.DeletionPolicyOrphan, true}, {v1alpha1.DeletionPolicyDelete, false}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := workspace("ops")
			obj.Spec.DeletionPolicy = tc.policy
			e := newEnv(t, obj)
			r := &WorkspaceReconciler{e.base()}
			e.mustReconcile(r, "ops")

			var ws v1alpha1.MulticaWorkspace
			e.get("ops", &ws)
			e.delete(&ws)
			e.mustReconcile(r, "ops")

			if _, ok := e.srv.Workspace(ws.Status.WorkspaceID); ok != tc.wantRemote {
				t.Fatalf("remote exists = %v, want %v", ok, tc.wantRemote)
			}
			if e.exists("ops", &v1alpha1.MulticaWorkspace{}) {
				t.Fatal("finalizer not released")
			}
		})
	}
}

// Only the owner may delete a workspace, e.g. one adopted from another
// account; deletion leaves it in place rather than blocking.
func TestWorkspaceDeleteForbiddenOrphans(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newEnv(t, obj)
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	e.srv.DisownWorkspace(ws.Status.WorkspaceID)
	e.delete(&ws)
	e.mustReconcile(r, "ops")
	if _, ok := e.srv.Workspace(ws.Status.WorkspaceID); !ok {
		t.Fatal("the workspace was deleted")
	}
	if e.exists("ops", &v1alpha1.MulticaWorkspace{}) {
		t.Fatal("finalizer not released")
	}
}

func TestWorkspaceDeleteToleratesMissingRemote(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newEnv(t, obj)
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	if err := e.api().DeleteWorkspace(t.Context(), ws.Status.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	e.delete(&ws)
	e.mustReconcile(r, "ops")
	if e.exists("ops", &v1alpha1.MulticaWorkspace{}) {
		t.Fatal("finalizer not released")
	}
}

func TestWorkspaceUnresolvedServer(t *testing.T) {
	notReady := server("core")
	external := externalServer()
	external.Name = "core"
	external.Spec.External.AdminTokenSecretRef = v1alpha1.KeySelector{Name: "nope"}
	for _, tc := range []struct {
		name   string
		extra  []v1alpha1.MulticaServer
		reason string
	}{
		{"missing server", nil, v1alpha1.ReasonServerUnavailable},
		{"server not ready", []v1alpha1.MulticaServer{*notReady}, v1alpha1.ReasonServerUnresolved},
		{"missing token secret", []v1alpha1.MulticaServer{*external}, v1alpha1.ReasonAdminTokenUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obj := workspace("ops")
			obj.Spec.ServerRef = v1alpha1.MulticaServerRef{Name: "core"}
			e := newEnv(t, obj)
			for i := range tc.extra {
				if err := e.c.Create(t.Context(), &tc.extra[i]); err != nil {
					t.Fatal(err)
				}
				if err := e.c.Status().Update(t.Context(), &tc.extra[i]); err != nil {
					t.Fatal(err)
				}
			}
			res, err := e.reconcile(&WorkspaceReconciler{e.base()}, "ops")
			if err != nil || res.RequeueAfter == 0 {
				t.Fatalf("want a parked retry, got %+v %v", res, err)
			}
			var ws v1alpha1.MulticaWorkspace
			e.get("ops", &ws)
			wantReady(t, &ws, tc.reason)
		})
	}
}

func TestWorkspaceViaDeployedServer(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.ServerRef = v1alpha1.MulticaServerRef{Name: "core"}
	srv := server("core")
	srv.Spec.AdminTokenSecretRef = &v1alpha1.KeySelector{Name: "admin"}
	srv.Status.ServiceURL = fake.URL
	e := newEnv(t, obj, srv)
	e.mustReconcile(&WorkspaceReconciler{e.base()}, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonReady)
}

func TestWorkspaceReposAndSettings(t *testing.T) {
	obj := workspace("ops")
	obj.Spec.Repositories = &[]v1alpha1.WorkspaceRepository{{URL: "https://github.com/acme/api", Description: "API"}}
	obj.Spec.Settings = map[string]apiextensionsv1.JSON{"github_enabled": {Raw: []byte("true")}, "pr_merge_status": {Raw: []byte(`"done"`)}}
	e := newEnv(t, obj)
	r := &WorkspaceReconciler{e.base()}
	e.mustReconcile(r, "ops")

	var ws v1alpha1.MulticaWorkspace
	e.get("ops", &ws)
	id := ws.Status.WorkspaceID
	if _, err := e.api().UpdateWorkspace(t.Context(), id, multicaapi.WorkspaceRequest{
		Settings: map[string]json.RawMessage{"github_enabled": json.RawMessage("false"), "theme": json.RawMessage(`"dark"`)},
	}); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "ops")
	e.mustReconcile(r, "ops")

	e.get("ops", &ws)
	wantReady(t, &ws, v1alpha1.ReasonReady)
	remote, _ := e.srv.Workspace(id)
	if len(remote.Repos) != 1 || remote.Repos[0].Description != "API" {
		t.Fatalf("repos %+v", remote.Repos)
	}
	// Keys set by others or by the server are kept, and are not drift.
	if s := remote.Settings; string(s["github_enabled"]) != "true" || string(s["theme"]) != `"dark"` || string(s["pr_auto_complete_enabled"]) != "false" {
		t.Fatalf("settings %s", s)
	}
	if n := e.count(http.MethodPatch, "/api/workspaces"); n != 3 {
		t.Fatalf("%d updates, want 3", n)
	}

	ws.Spec.Repositories = &[]v1alpha1.WorkspaceRepository{}
	e.update(&ws)
	e.mustReconcile(r, "ops")
	if remote, _ := e.srv.Workspace(id); len(remote.Repos) != 0 {
		t.Fatalf("repos not removed: %+v", remote.Repos)
	}
}
