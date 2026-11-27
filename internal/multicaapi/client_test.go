package multicaapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/multicaapi/fake"
)

func newClient(srv *fake.Server, token string) *multicaapi.Client {
	return multicaapi.New(multicaapi.Config{BaseURL: fake.URL, Token: token, HTTPClient: srv.Client()})
}

func TestRequestsCarryToken(t *testing.T) {
	srv := fake.New()
	if _, err := newClient(srv, "mul_admin").ListWorkspaces(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := srv.Requests()[0].Authorization; got != "Bearer mul_admin" {
		t.Fatalf("Authorization = %q", got)
	}

	var ae *multicaapi.APIError
	_, err := newClient(srv, "bad").ListWorkspaces(context.Background())
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
		t.Fatalf("want 401, got %v", err)
	}
}

func TestWorkspaceLifecycle(t *testing.T) {
	ctx := context.Background()
	srv := fake.New()
	c := newClient(srv, "mul_admin")

	ws, err := c.CreateWorkspace(ctx, multicaapi.WorkspaceRequest{Name: "Ops", Slug: "ops", IssuePrefix: "OPS"})
	if err != nil || ws.ID == "" || ws.IssuePrefix != "OPS" {
		t.Fatalf("create: %+v %v", ws, err)
	}
	if _, err := c.CreateWorkspace(ctx, multicaapi.WorkspaceRequest{Name: "Dup", Slug: "ops"}); !multicaapi.IsConflict(err) {
		t.Fatalf("duplicate slug: want 409, got %v", err)
	}
	if _, err := c.UpdateWorkspace(ctx, ws.ID, multicaapi.WorkspaceRequest{Context: "ctx"}); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetWorkspace(ctx, ws.ID)
	if err != nil || got.Context != "ctx" || got.Name != "Ops" {
		t.Fatalf("get after partial update: %+v %v", got, err)
	}
	list, err := c.ListWorkspaces(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := c.DeleteWorkspace(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetWorkspace(ctx, ws.ID); !multicaapi.IsNotFound(err) {
		t.Fatalf("want 404 after delete, got %v", err)
	}
}

func TestTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	srv := fake.New()
	c := newClient(srv, "mul_admin")

	never, err := c.CreateToken(ctx, multicaapi.TokenRequest{Name: "ci"})
	if err != nil || !strings.HasPrefix(never.Token, "mul_") || never.ExpiresAt != nil {
		t.Fatalf("create: %+v %v", never, err)
	}
	if !strings.Contains(srv.Requests()[0].Body, `"expires_in_days":0`) {
		t.Fatalf("expires_in_days must be sent explicitly: %s", srv.Requests()[0].Body)
	}
	expiring, err := c.CreateToken(ctx, multicaapi.TokenRequest{Name: "short", ExpiresInDays: 30})
	if err != nil || expiring.ExpiresAt == nil {
		t.Fatalf("expiring token: %+v %v", expiring, err)
	}
	if err := c.RevokeToken(ctx, never.ID); err != nil {
		t.Fatal(err)
	}
	if rec, _ := srv.Token(never.ID); !rec.Revoked {
		t.Fatal("token not revoked")
	}
	if err := c.RevokeToken(ctx, "unknown"); err != nil {
		t.Fatalf("revoking an unknown token must succeed: %v", err)
	}
}

func TestAgentAndProjectCallsAreWorkspaceScoped(t *testing.T) {
	ctx := context.Background()
	srv := fake.New()
	c := newClient(srv, "mul_admin")

	agent, err := c.CreateAgent(ctx, "ws-1", multicaapi.AgentRequest{Name: "Reviewer", RuntimeID: "rt-1", SkillIDs: []string{"s1"}})
	if err != nil || agent.MaxConcurrentTasks != 6 || len(agent.Skills) != 1 {
		t.Fatalf("create agent: %+v %v", agent, err)
	}
	if _, err := c.CreateAgent(ctx, "ws-1", multicaapi.AgentRequest{Name: "Reviewer", RuntimeID: "rt-1"}); !multicaapi.IsConflict(err) {
		t.Fatalf("duplicate name: want 409, got %v", err)
	}
	if _, err := c.GetAgent(ctx, "ws-2", agent.ID); !multicaapi.IsNotFound(err) {
		t.Fatalf("agent from another workspace: want 404, got %v", err)
	}
	if _, err := c.UpdateAgent(ctx, "ws-1", agent.ID, multicaapi.AgentRequest{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetAgentSkills(ctx, "ws-1", agent.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.ArchiveAgent(ctx, "ws-1", agent.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.ArchiveAgent(ctx, "ws-1", agent.ID); !multicaapi.IsConflict(err) {
		t.Fatalf("archiving twice: want 409, got %v", err)
	}

	prj, err := c.CreateProject(ctx, "ws-1", multicaapi.ProjectRequest{Title: "Q4", LeadType: "agent", LeadID: agent.ID})
	if err != nil || prj.Status != "planned" || prj.LeadID != agent.ID {
		t.Fatalf("create project: %+v %v", prj, err)
	}
	if _, err := c.UpdateProject(ctx, "ws-1", prj.ID, multicaapi.ProjectRequest{Priority: "high"}); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetProject(ctx, "ws-1", prj.ID); err != nil || got.Priority != "high" || got.Title != "Q4" {
		t.Fatalf("get project: %+v %v", got, err)
	}
	if err := c.DeleteProject(ctx, "ws-1", prj.ID); err != nil {
		t.Fatal(err)
	}

	for _, r := range srv.Requests() {
		if r.WorkspaceID == "" {
			t.Errorf("%s %s sent no X-Workspace-ID", r.Method, r.Path)
		}
		if r.Method == http.MethodPatch {
			t.Errorf("%s %s: agent and project updates must use PUT", r.Method, r.Path)
		}
	}
}

func TestMemberLifecycle(t *testing.T) {
	ctx := context.Background()
	srv := fake.New()
	c := newClient(srv, "mul_admin")

	if _, err := c.ListMembers(ctx, "ws-1"); !multicaapi.IsNotFound(err) {
		t.Fatalf("unknown workspace: want 404, got %v", err)
	}
	srv.AddWorkspace("ws-1")
	if _, err := c.CreateInvitation(ctx, "ws-1", multicaapi.InvitationRequest{Email: "ada@example.com", Role: "owner"}); err == nil {
		t.Fatal("inviting an owner must fail")
	}
	inv, err := c.CreateInvitation(ctx, "ws-1", multicaapi.InvitationRequest{Email: " Ada@Example.com", Role: "admin"})
	if err != nil || inv.InviteeEmail != "ada@example.com" || inv.Status != "pending" || inv.ExpiresAt == nil {
		t.Fatalf("invite: %+v %v", inv, err)
	}
	if _, err := c.CreateInvitation(ctx, "ws-1", multicaapi.InvitationRequest{Email: "ada@example.com"}); !multicaapi.IsConflict(err) {
		t.Fatalf("second invitation: want 409, got %v", err)
	}
	if list, err := c.ListInvitations(ctx, "ws-1"); err != nil || len(list) != 1 || list[0].ID != inv.ID {
		t.Fatalf("list invitations: %+v %v", list, err)
	}
	if err := c.RevokeInvitation(ctx, "ws-1", inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.RevokeInvitation(ctx, "ws-1", inv.ID); !multicaapi.IsNotFound(err) {
		t.Fatalf("revoking twice: want 404, got %v", err)
	}

	inv, _ = c.CreateInvitation(ctx, "ws-1", multicaapi.InvitationRequest{Email: "ada@example.com", Role: "admin"})
	memberID, _ := srv.AcceptInvitation(inv.ID)
	if _, err := c.CreateInvitation(ctx, "ws-1", multicaapi.InvitationRequest{Email: "ada@example.com"}); !multicaapi.IsConflict(err) {
		t.Fatalf("inviting a member: want 409, got %v", err)
	}
	members, err := c.ListMembers(ctx, "ws-1")
	if err != nil || len(members) != 1 || members[0].ID != memberID || members[0].Email != "ada@example.com" || members[0].Role != "admin" {
		t.Fatalf("list members: %+v %v", members, err)
	}
	if got, err := c.UpdateMember(ctx, "ws-1", memberID, multicaapi.MemberRequest{Role: "member"}); err != nil || got.Role != "member" {
		t.Fatalf("update member: %+v %v", got, err)
	}
	if err := c.DeleteMember(ctx, "ws-1", memberID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMember(ctx, "ws-1", memberID); !multicaapi.IsNotFound(err) {
		t.Fatalf("deleting twice: want 404, got %v", err)
	}
}

func TestAPIErrorsOmitHost(t *testing.T) {
	srv := fake.New()
	_, err := newClient(srv, "mul_admin").GetWorkspace(context.Background(), "missing")
	if err == nil || strings.Contains(err.Error(), "multica.test") {
		t.Fatalf("error must name the path only: %v", err)
	}
}

// The keys below were checked against the Multica server's request structs.
func TestRequestBodiesUseServerKeys(t *testing.T) {
	ctx := context.Background()
	srv := fake.New()
	c := newClient(srv, "mul_admin")
	_, _ = c.CreateWorkspace(ctx, multicaapi.WorkspaceRequest{Name: "n", Slug: "s", IssuePrefix: "P", Description: "d", Context: "c"})
	_, _ = c.CreateAgent(ctx, "ws", multicaapi.AgentRequest{
		Name: "n", RuntimeID: "r", Description: "d", Instructions: "i", Model: "m", ThinkingLevel: "t",
		ConversationStarters: []multicaapi.ConversationStarter{{Label: "l", Prompt: "p"}},
		MaxConcurrentTasks:   new(int32(3)), CustomArgs: []string{"a"}, PermissionMode: "private", SkillIDs: []string{"s"},
	})
	_, _ = c.CreateProject(ctx, "ws", multicaapi.ProjectRequest{
		Title: "t", Description: "d", Status: "planned", Priority: "none", Icon: "i", LeadType: "agent", LeadID: "a", StartDate: "2026-01-01", DueDate: "2026-02-01",
	})
	_, _ = c.CreateInvitation(ctx, "ws", multicaapi.InvitationRequest{Email: "a@example.com", Role: "admin"})
	_, _ = c.UpdateMember(ctx, "ws", "m", multicaapi.MemberRequest{Role: "admin"})
	want := [][]string{
		{"name", "slug", "issue_prefix", "description", "context"},
		{"name", "runtime_id", "description", "instructions", "model", "thinking_level", "conversation_starters", "label", "prompt", "max_concurrent_tasks", "custom_args", "permission_mode", "skill_ids"},
		{"title", "description", "status", "priority", "icon", "lead_type", "lead_id", "start_date", "due_date"},
		{"email", "role"},
		{"role"},
	}
	if got := len(srv.Requests()); got != len(want) {
		t.Fatalf("%d requests, want %d", got, len(want))
	}
	for i, r := range srv.Requests() {
		for _, k := range want[i] {
			if !strings.Contains(r.Body, `"`+k+`":`) {
				t.Errorf("%s %s: body lacks %q: %s", r.Method, r.Path, k, r.Body)
			}
		}
	}
}

func TestErrorsIncludeServerMessage(t *testing.T) {
	srv := fake.New()
	_, err := newClient(srv, "mul_admin").GetWorkspace(context.Background(), "missing")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("error lacks the server message: %v", err)
	}
}
