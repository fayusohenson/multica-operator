package controller

import (
	"net/http"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/api/v1alpha1"
	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func mcpServerObj(name string) *v1alpha1.MulticaMCPServer {
	return &v1alpha1.MulticaMCPServer{
		ObjectMeta: meta(name),
		Spec: v1alpha1.MulticaMCPServerSpec{
			ServerRef: serverRef(), WorkspaceRef: wsRef(), Name: "github",
			Config: &apiextensionsv1.JSON{Raw: []byte(`{"command":"npx"}`)},
		},
	}
}

func newMCPEnv(t *testing.T, objs ...client.Object) *env {
	e := newEnv(t, append(objs, readyWorkspace())...)
	e.srv.AddWorkspace("ws-1")
	return e
}

func TestMCPServerCreateIsIdempotent(t *testing.T) {
	e := newMCPEnv(t, mcpServerObj("github"))
	r := &MCPServerReconciler{e.base()}
	e.mustReconcile(r, "github")
	e.mustReconcile(r, "github")

	var srv v1alpha1.MulticaMCPServer
	e.get("github", &srv)
	wantReady(t, &srv, v1alpha1.ReasonReady)
	remote, config, _ := e.srv.MCPServer(srv.Status.MCPServerID)
	if remote.Name != "github" || string(config) != `{"command":"npx"}` {
		t.Fatalf("remote %+v, config %s", remote, config)
	}
	if n := e.count(http.MethodPut, "/api/workspaces/ws-1/mcp-servers"); n != 0 {
		t.Fatalf("%d updates without drift", n)
	}

	if _, err := e.api().UpdateMCPServer(t.Context(), "ws-1", srv.Status.MCPServerID, multicaapi.MCPServerRequest{Name: "renamed"}); err != nil {
		t.Fatal(err)
	}
	srv.Spec.Config = &apiextensionsv1.JSON{Raw: []byte(`{"args":["-y"],"command":"npx"}`)}
	e.update(&srv)
	e.mustReconcile(r, "github")
	if remote, config, _ := e.srv.MCPServer(srv.Status.MCPServerID); remote.Name != "github" || string(config) != `{"args":["-y"],"command":"npx"}` {
		t.Fatalf("remote %+v, config %s", remote, config)
	}
}

func TestMCPServerConfigFrom(t *testing.T) {
	obj := mcpServerObj("github")
	obj.Spec.Config, obj.Spec.ConfigFrom = nil, &v1alpha1.SecretValueFrom{SecretKeyRef: v1alpha1.KeySelector{Name: "github-mcp"}}
	secret := &corev1.Secret{ObjectMeta: meta("github-mcp"), Data: map[string][]byte{"config": []byte(`{"url":"https://a"}`)}}
	e := newMCPEnv(t, obj, secret)
	r := &MCPServerReconciler{e.base()}
	e.mustReconcile(r, "github")
	e.mustReconcile(r, "github")

	var srv v1alpha1.MulticaMCPServer
	e.get("github", &srv)
	if _, config, _ := e.srv.MCPServer(srv.Status.MCPServerID); string(config) != `{"url":"https://a"}` {
		t.Fatalf("config %s", config)
	}
	if n := e.count(http.MethodPut, "/api/workspaces/ws-1/mcp-servers"); n != 0 {
		t.Fatalf("%d updates without a change", n)
	}

	secret.Data["config"] = []byte(`{"url":"https://b"}`)
	e.update(secret)
	e.mustReconcile(r, "github")
	if _, config, _ := e.srv.MCPServer(srv.Status.MCPServerID); string(config) != `{"url":"https://b"}` {
		t.Fatalf("Secret change not applied: %s", config)
	}

	secret.Data["config"] = []byte(`token`)
	e.update(secret)
	e.mustReconcile(r, "github")
	e.get("github", &srv)
	wantReady(t, &srv, v1alpha1.ReasonSecretUnavailable)
}

func TestMCPServerAdoption(t *testing.T) {
	for _, tc := range []struct {
		policy v1alpha1.AdoptionPolicy
		reason string
	}{{v1alpha1.AdoptionPolicyNever, v1alpha1.ReasonConflict}, {v1alpha1.AdoptionPolicyAdopt, v1alpha1.ReasonReady}} {
		t.Run(string(tc.policy), func(t *testing.T) {
			obj := mcpServerObj("github")
			obj.Spec.AdoptionPolicy = tc.policy
			e := newMCPEnv(t, obj)
			existing, err := e.api().CreateMCPServer(t.Context(), "ws-1", multicaapi.MCPServerRequest{Name: "github", Config: []byte(`{"command":"old"}`)})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = e.reconcile(&MCPServerReconciler{e.base()}, "github")

			var srv v1alpha1.MulticaMCPServer
			e.get("github", &srv)
			wantReady(t, &srv, tc.reason)
			_, config, _ := e.srv.MCPServer(existing.ID)
			if adopted := string(config) == `{"command":"npx"}`; adopted != (tc.policy == v1alpha1.AdoptionPolicyAdopt) || srv.Status.Adopted != adopted {
				t.Fatalf("config %s, status %+v", config, srv.Status)
			}
		})
	}
}

func TestMCPServerRecreatedAndDeleted(t *testing.T) {
	obj := mcpServerObj("github")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newMCPEnv(t, obj)
	r := &MCPServerReconciler{e.base()}
	e.mustReconcile(r, "github")

	var srv v1alpha1.MulticaMCPServer
	e.get("github", &srv)
	first := srv.Status.MCPServerID
	if err := e.api().DeleteMCPServer(t.Context(), "ws-1", first); err != nil {
		t.Fatal(err)
	}
	e.mustReconcile(r, "github")
	e.get("github", &srv)
	if _, config, ok := e.srv.MCPServer(srv.Status.MCPServerID); !ok || srv.Status.MCPServerID == first || string(config) != `{"command":"npx"}` {
		t.Fatalf("not recreated with its config: %+v %s", srv.Status, config)
	}

	e.delete(&srv)
	e.mustReconcile(r, "github")
	if _, _, ok := e.srv.MCPServer(srv.Status.MCPServerID); ok {
		t.Fatal("MCP server not deleted")
	}
}

// An MCP server the admin account may not delete is left in place, releasing
// the finalizer.
func TestMCPServerDeleteForbidden(t *testing.T) {
	obj := mcpServerObj("github")
	obj.Spec.DeletionPolicy = v1alpha1.DeletionPolicyDelete
	e := newMCPEnv(t, obj)
	r := &MCPServerReconciler{e.base()}
	e.mustReconcile(r, "github")

	var srv v1alpha1.MulticaMCPServer
	e.get("github", &srv)
	if err := e.srv.SetMember(t.Context(), "ws-1", fake.AdminUserID, "member"); err != nil {
		t.Fatal(err)
	}
	e.delete(&srv)
	e.mustReconcile(r, "github")
	if _, _, ok := e.srv.MCPServer(srv.Status.MCPServerID); !ok || e.exists("github", &srv) {
		t.Fatal("MCP server deleted, or finalizer not released")
	}
	if ev := <-e.events.Events; !strings.Contains(ev, "Warning Orphaned") {
		t.Fatalf("event %q", ev)
	}
}
