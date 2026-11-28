// Package fake is an in-memory Multica API covering the routes multicaapi
// calls, modeled on the Multica server's handlers, and a provision.Provisioner
// over the same state. It serves requests in-process, without a listener.
package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fayusohenson/multica-operator/internal/multicaapi"
	"github.com/fayusohenson/multica-operator/internal/provision"
)

// URL is the base URL the fake answers on.
const URL = "http://multica.test"

// TokenRecord is a token as the server stores it.
type TokenRecord struct {
	ID        string
	UserID    string
	Name      string
	Value     string
	ExpiresAt *time.Time
	Revoked   bool
}

// Request is a recorded request.
type Request struct {
	Method        string
	Path          string
	Authorization string
	WorkspaceID   string
	Body          string
}

type agent struct {
	multicaapi.Agent
	workspaceID string
	owner       string
	env         map[string]string
	mcpServers  map[string]bool
}

type project struct {
	multicaapi.Project
	workspaceID string
	creator     string
	members     []string
	resources   []multicaapi.ProjectResource
}

// AdminUserID is the user ID of the token mul_admin.
const AdminUserID = "user-admin"

type member struct {
	id   string
	role string
}

type invitation struct {
	multicaapi.Invitation
	createdAt time.Time
	expiresAt time.Time
}

// Server is the fake API.
type Server struct {
	mux *http.ServeMux

	mu          sync.Mutex
	seq         int
	workspaces  map[string]*multicaapi.Workspace
	tokens      map[string]*TokenRecord
	agents      map[string]*agent
	projects    map[string]*project
	users       map[string]string
	members     map[[2]string]*member
	invitations map[string]*invitation
	notOwned    map[string]bool
	requests    []Request
	hidden      bool
	noCreate    bool
	skills      map[string]*held[multicaapi.Skill]
	squads      map[string]*held[*squad]
	labels      map[string]*held[multicaapi.Label]
	statuses    map[string]*held[multicaapi.IssueStatus]
	properties  map[string]*held[multicaapi.Property]
	autopilots  map[string]*held[*autopilot]
	workflows   map[string]*held[multicaapi.IssueWorkflow]
	mcpServers  map[string]*held[*mcpServer]
	quickActs   map[string]*held[multicaapi.QuickAction]
	runtimes    map[string]*held[multicaapi.Runtime]
	busy        map[string]bool
	qoder       map[string]bool
	inUse       map[string]bool
}

// New returns an empty server.
func New() *Server {
	s := &Server{
		mux:         http.NewServeMux(),
		workspaces:  map[string]*multicaapi.Workspace{},
		tokens:      map[string]*TokenRecord{},
		agents:      map[string]*agent{},
		projects:    map[string]*project{},
		users:       map[string]string{},
		members:     map[[2]string]*member{},
		invitations: map[string]*invitation{},
		notOwned:    map[string]bool{},
		skills:      map[string]*held[multicaapi.Skill]{},
		squads:      map[string]*held[*squad]{},
		labels:      map[string]*held[multicaapi.Label]{},
		statuses:    map[string]*held[multicaapi.IssueStatus]{},
		properties:  map[string]*held[multicaapi.Property]{},
		autopilots:  map[string]*held[*autopilot]{},
		workflows:   map[string]*held[multicaapi.IssueWorkflow]{},
		mcpServers:  map[string]*held[*mcpServer]{},
		quickActs:   map[string]*held[multicaapi.QuickAction]{},
		runtimes:    map[string]*held[multicaapi.Runtime]{},
		busy:        map[string]bool{},
		qoder:       map[string]bool{},
		inUse:       map[string]bool{},
	}
	routes := map[string]func(*http.Request, []byte) (int, any){
		"GET /api/me":                                            s.me,
		"GET /api/workspaces":                                    s.listWorkspaces,
		"POST /api/workspaces":                                   s.createWorkspace,
		"GET /api/workspaces/{id}":                               s.getWorkspace,
		"PATCH /api/workspaces/{id}":                             s.updateWorkspace,
		"DELETE /api/workspaces/{id}":                            s.deleteWorkspace,
		"GET /api/workspaces/{id}/members":                       s.workspaceRoute(s.listMembers),
		"POST /api/workspaces/{id}/members":                      s.workspaceRoute(s.createInvitation),
		"PATCH /api/workspaces/{id}/members/{memberId}":          s.workspaceRoute(s.updateMember),
		"DELETE /api/workspaces/{id}/members/{memberId}":         s.workspaceRoute(s.deleteMember),
		"GET /api/workspaces/{id}/invitations":                   s.workspaceRoute(s.listInvitations),
		"DELETE /api/workspaces/{id}/invitations/{invitationId}": s.workspaceRoute(s.revokeInvitation),
		"POST /api/tokens":                                       s.createToken,
		"DELETE /api/tokens/{id}":                                s.revokeToken,
		"GET /api/agents":                                        s.listAgents,
		"POST /api/agents":                                       s.createAgent,
		"GET /api/agents/{id}":                                   s.getAgent,
		"PUT /api/agents/{id}":                                   s.updateAgent,
		"PUT /api/agents/{id}/skills":                            s.setAgentSkills,
		"POST /api/agents/{id}/archive":                          s.archiveAgent,
		"POST /api/agents/{id}/restore":                          s.restoreAgent,
		"PUT /api/agents/{id}/env":                               s.setAgentEnv,
		"GET /api/agents/{id}/mcp-servers":                       s.listAgentMCPServers,
		"POST /api/agents/{id}/mcp-servers":                      s.addAgentMCPServer,
		"PUT /api/agents/{id}/mcp-servers/{sid}/enabled":         s.setAgentMCPServerEnabled,
		"DELETE /api/agents/{id}/mcp-servers/{sid}":              s.removeAgentMCPServer,
		"POST /api/projects":                                     s.createProject,
		"GET /api/projects/{id}":                                 s.getProject,
		"PUT /api/projects/{id}":                                 s.updateProject,
		"DELETE /api/projects/{id}":                              s.deleteProject,
	}
	maps.Copy(routes, s.objectRoutes())
	maps.Copy(routes, s.projectRoutes())
	maps.Copy(routes, s.runtimeRoutes())
	for pattern, h := range routes {
		s.mux.HandleFunc(pattern, s.serve(h))
	}
	return s
}

// Client returns an HTTP client that sends every request to the server.
func (s *Server) Client() *http.Client {
	return &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Body == nil {
			r.Body = http.NoBody
		}
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		return w.Result(), nil
	})}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (s *Server) serve(h func(*http.Request, []byte) (int, any)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.requests = append(s.requests, Request{
			Method:        r.Method,
			Path:          r.URL.Path,
			Authorization: r.Header.Get("Authorization"),
			WorkspaceID:   r.Header.Get("X-Workspace-ID"),
			Body:          string(body),
		})
		status, out := http.StatusUnauthorized, any(nil)
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer mul_") {
			status, out = h(r, body)
		}
		if out == nil && status >= 400 {
			out = map[string]string{"error": strings.ToLower(http.StatusText(status))}
		}
		if out == nil {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(out)
	}
}

func (s *Server) id(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s-%04d", prefix, s.seq)
}

// caller returns the user ID of the request's token.
func (s *Server) caller(r *http.Request) string {
	value := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	for _, t := range s.tokens {
		if t.Value == value {
			return t.UserID
		}
	}
	return AdminUserID
}

func (s *Server) me(r *http.Request, _ []byte) (int, any) {
	return http.StatusOK, multicaapi.User{ID: s.caller(r)}
}

// HideWorkspaces makes workspace listings empty, as for an account that
// lost access to every workspace.
func (s *Server) HideWorkspaces() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hidden = true
}

func (s *Server) listWorkspaces(*http.Request, []byte) (int, any) {
	out := []multicaapi.Workspace{}
	if s.hidden {
		return http.StatusOK, out
	}
	for _, w := range s.workspaces {
		out = append(out, *w)
	}
	return http.StatusOK, out
}

// DisableWorkspaceCreation refuses new workspaces, as with
// DISABLE_WORKSPACE_CREATION=true.
func (s *Server) DisableWorkspaceCreation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noCreate = true
}

func (s *Server) createWorkspace(_ *http.Request, body []byte) (int, any) {
	if s.noCreate {
		return http.StatusForbidden, map[string]string{"error": "workspace creation is disabled for this instance"}
	}
	var w multicaapi.Workspace
	if json.Unmarshal(body, &w) != nil || w.Name == "" || w.Slug == "" {
		return http.StatusBadRequest, nil
	}
	for _, existing := range s.workspaces {
		if existing.Slug == w.Slug {
			return http.StatusConflict, nil
		}
	}
	w.ID = s.id("ws")
	w.Name = strings.TrimSpace(w.Name)
	w.Repos, w.Settings = []multicaapi.WorkspaceRepo{}, map[string]json.RawMessage{}
	s.workspaces[w.ID] = &w
	return http.StatusCreated, w
}

func (s *Server) getWorkspace(r *http.Request, _ []byte) (int, any) {
	w, ok := s.workspaces[r.PathValue("id")]
	if !ok {
		return http.StatusNotFound, nil
	}
	return http.StatusOK, w
}

func (s *Server) updateWorkspace(r *http.Request, body []byte) (int, any) {
	w, ok := s.workspaces[r.PathValue("id")]
	if !ok {
		return http.StatusNotFound, nil
	}
	slug := w.Slug
	var in multicaapi.WorkspaceRequest
	if json.Unmarshal(body, &in) != nil || json.Unmarshal(body, w) != nil {
		return http.StatusBadRequest, nil
	}
	if in.Settings != nil {
		w.Settings = in.Settings
	}
	w.Slug, w.Name = slug, strings.TrimSpace(w.Name)
	for i := range w.Repos {
		w.Repos[i].URL = strings.TrimSpace(w.Repos[i].URL)
	}
	// As the server does for its retired PR switch.
	if _, ok := w.Settings["pr_merge_status"]; ok {
		w.Settings["pr_auto_complete_enabled"] = json.RawMessage("false")
	}
	return http.StatusOK, w
}

func (s *Server) deleteWorkspace(r *http.Request, _ []byte) (int, any) {
	if _, ok := s.workspaces[r.PathValue("id")]; !ok {
		return http.StatusNotFound, nil
	}
	if s.notOwned[r.PathValue("id")] {
		return http.StatusForbidden, nil
	}
	delete(s.workspaces, r.PathValue("id"))
	return http.StatusNoContent, nil
}

// DisownWorkspace makes the caller a non-owner of a workspace, so deleting it
// is forbidden.
func (s *Server) DisownWorkspace(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notOwned[id] = true
}

func (s *Server) createToken(_ *http.Request, body []byte) (int, any) {
	var in multicaapi.TokenRequest
	if json.Unmarshal(body, &in) != nil || in.Name == "" {
		return http.StatusBadRequest, nil
	}
	t := &TokenRecord{ID: s.id("pat"), Name: in.Name}
	t.Value = "mul_" + t.ID
	if in.ExpiresInDays > 0 {
		exp := time.Now().UTC().AddDate(0, 0, in.ExpiresInDays).Truncate(time.Second)
		t.ExpiresAt = &exp
	}
	s.tokens[t.ID] = t
	return http.StatusCreated, multicaapi.Token{ID: t.ID, Name: t.Name, Token: t.Value, ExpiresAt: t.ExpiresAt}
}

func (s *Server) revokeToken(r *http.Request, _ []byte) (int, any) {
	if t, ok := s.tokens[r.PathValue("id")]; ok {
		t.Revoked = true
	}
	return http.StatusNoContent, nil
}

func scoped(r *http.Request) (string, bool) {
	ws := r.Header.Get("X-Workspace-ID")
	return ws, ws != ""
}

func (s *Server) agent(r *http.Request) (*agent, int) {
	ws, ok := scoped(r)
	if !ok {
		return nil, http.StatusBadRequest
	}
	a, ok := s.agents[r.PathValue("id")]
	if !ok || a.workspaceID != ws {
		return nil, http.StatusNotFound
	}
	return a, 0
}

func (s *Server) listAgents(r *http.Request, _ []byte) (int, any) {
	ws, ok := scoped(r)
	if !ok {
		return http.StatusBadRequest, nil
	}
	out := []multicaapi.Agent{}
	for _, a := range s.agents {
		if a.workspaceID == ws && a.ArchivedAt == nil {
			out = append(out, a.Agent)
		}
	}
	return http.StatusOK, out
}

func (s *Server) createAgent(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	if !ok {
		return http.StatusBadRequest, nil
	}
	var in multicaapi.AgentRequest
	a := &agent{workspaceID: ws, owner: s.caller(r)}
	if json.Unmarshal(body, &in) != nil || json.Unmarshal(body, &a.Agent) != nil || in.Name == "" || in.RuntimeID == "" {
		return http.StatusBadRequest, nil
	}
	for _, existing := range s.agents {
		if existing.workspaceID == ws && existing.Name == in.Name {
			return http.StatusConflict, nil
		}
	}
	a.ID = s.id("agent")
	if in.MaxConcurrentTasks == nil {
		a.MaxConcurrentTasks = 6
	}
	if a.PermissionMode == "" {
		a.PermissionMode = "private"
	}
	a.ToolDetailsVisibility = "everyone"
	a.Skills = skills(in.SkillIDs)
	a.mcpServers = map[string]bool{}
	trimStarters(a.ConversationStarters)
	s.agents[a.ID] = a
	return http.StatusCreated, a.Agent
}

func (s *Server) getAgent(r *http.Request, _ []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	return http.StatusOK, a.Agent
}

func (s *Server) updateAgent(r *http.Request, body []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	if json.Unmarshal(body, &a.Agent) != nil {
		return http.StatusBadRequest, nil
	}
	trimStarters(a.ConversationStarters)
	return http.StatusOK, a.Agent
}

func (s *Server) setAgentEnv(r *http.Request, body []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	var in struct {
		CustomEnv map[string]string `json:"custom_env"`
	}
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	env := map[string]string{}
	for k, v := range in.CustomEnv {
		if v != "****" {
			env[k] = v
		} else if old, ok := a.env[k]; ok {
			env[k] = old
		}
	}
	a.env, a.CustomEnvKeyCount = env, len(env)
	return http.StatusOK, map[string]any{"agent_id": a.ID, "custom_env": env}
}

func (s *Server) agentMCPServers(a *agent) []multicaapi.MCPServer {
	out := []multicaapi.MCPServer{}
	for _, id := range slices.Sorted(maps.Keys(a.mcpServers)) {
		if m, ok := s.mcpServers[id]; ok {
			out = append(out, multicaapi.MCPServer{ID: id, Name: m.v.Name, Enabled: a.mcpServers[id]})
		}
	}
	return out
}

func (s *Server) listAgentMCPServers(r *http.Request, _ []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	return http.StatusOK, s.agentMCPServers(a)
}

func (s *Server) addAgentMCPServer(r *http.Request, body []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	var in struct {
		ServerID string `json:"server_id"`
	}
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	if m, ok := s.mcpServers[in.ServerID]; !ok || m.ws != a.workspaceID {
		return http.StatusNotFound, map[string]string{"error": "MCP server not found in this workspace"}
	}
	if _, ok := a.mcpServers[in.ServerID]; !ok {
		a.mcpServers[in.ServerID] = true
	}
	return http.StatusOK, s.agentMCPServers(a)
}

func (s *Server) setAgentMCPServerEnabled(r *http.Request, body []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if json.Unmarshal(body, &in) != nil || in.Enabled == nil {
		return http.StatusBadRequest, nil
	}
	if _, ok := a.mcpServers[r.PathValue("sid")]; !ok {
		return http.StatusNotFound, nil
	}
	a.mcpServers[r.PathValue("sid")] = *in.Enabled
	return http.StatusOK, s.agentMCPServers(a)
}

func (s *Server) removeAgentMCPServer(r *http.Request, _ []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	if _, ok := a.mcpServers[r.PathValue("sid")]; !ok {
		return http.StatusNotFound, nil
	}
	delete(a.mcpServers, r.PathValue("sid"))
	return http.StatusOK, s.agentMCPServers(a)
}

func (s *Server) setAgentSkills(r *http.Request, body []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	var in struct {
		SkillIDs []string `json:"skill_ids"`
	}
	if json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	a.Skills = skills(in.SkillIDs)
	return http.StatusOK, a.Skills
}

func (s *Server) archiveAgent(r *http.Request, _ []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	if a.ArchivedAt != nil {
		return http.StatusConflict, nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	a.ArchivedAt = &now
	return http.StatusOK, a.Agent
}

func (s *Server) restoreAgent(r *http.Request, _ []byte) (int, any) {
	a, status := s.agent(r)
	if a == nil {
		return status, nil
	}
	if a.ArchivedAt == nil {
		return http.StatusConflict, nil
	}
	a.ArchivedAt = nil
	return http.StatusOK, a.Agent
}

func trimStarters(starters []multicaapi.ConversationStarter) {
	for i := range starters {
		starters[i].Label = strings.TrimSpace(starters[i].Label)
		starters[i].Prompt = strings.TrimSpace(starters[i].Prompt)
	}
}

func skills(ids []string) []multicaapi.Skill {
	out := []multicaapi.Skill{}
	for _, id := range slices.Sorted(slices.Values(ids)) {
		out = append(out, multicaapi.Skill{ID: id})
	}
	return out
}

func (s *Server) project(r *http.Request) (*project, int) {
	ws, ok := scoped(r)
	if !ok {
		return nil, http.StatusBadRequest
	}
	p, ok := s.projects[r.PathValue("id")]
	if !ok || p.workspaceID != ws || p.Visibility == "private" && !slices.Contains(p.members, s.caller(r)) {
		return nil, http.StatusNotFound
	}
	return p, 0
}

func (s *Server) createProject(r *http.Request, body []byte) (int, any) {
	ws, ok := scoped(r)
	if !ok {
		return http.StatusBadRequest, nil
	}
	p := &project{workspaceID: ws, Project: multicaapi.Project{Status: "planned", Priority: "none", Visibility: "workspace"}}
	if json.Unmarshal(body, &p.Project) != nil || p.Title == "" {
		return http.StatusBadRequest, nil
	}
	p.ID, p.creator = s.id("project"), s.caller(r)
	p.keepAccess(s.caller(r))
	s.projects[p.ID] = p
	return http.StatusCreated, p.Project
}

func (s *Server) getProject(r *http.Request, _ []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	return http.StatusOK, p.Project
}

func (s *Server) updateProject(r *http.Request, body []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	if json.Unmarshal(body, &p.Project) != nil {
		return http.StatusBadRequest, nil
	}
	p.keepAccess(s.caller(r))
	return http.StatusOK, p.Project
}

func (s *Server) deleteProject(r *http.Request, _ []byte) (int, any) {
	p, status := s.project(r)
	if p == nil {
		return status, nil
	}
	if !s.manager(r, p.workspaceID) && p.creator != s.caller(r) {
		return http.StatusForbidden, map[string]string{
			"error": "project deletion is restricted to its creator, the creating agent's owner, and workspace owners or admins",
		}
	}
	delete(s.projects, p.ID)
	return http.StatusNoContent, nil
}

// Requests returns the recorded requests.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Workspace returns a stored workspace.
func (s *Server) Workspace(id string) (multicaapi.Workspace, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.workspaces[id]
	if !ok {
		return multicaapi.Workspace{}, false
	}
	return *w, true
}

// Token returns a stored token.
func (s *Server) Token(id string) (TokenRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[id]
	if !ok {
		return TokenRecord{}, false
	}
	return *t, true
}

// AgentEnv returns a stored agent's environment variables.
func (s *Server) AgentEnv(id string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.agents[id].env)
}

// AgentMCPServers returns whether each MCP server attached to an agent is
// enabled, by server ID.
func (s *Server) AgentMCPServers(id string) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.agents[id].mcpServers)
}

// Agent returns a stored agent.
func (s *Server) Agent(id string) (multicaapi.Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[id]
	if !ok {
		return multicaapi.Agent{}, false
	}
	return a.Agent, true
}

// Project returns a stored project.
func (s *Server) Project(id string) (multicaapi.Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return multicaapi.Project{}, false
	}
	return p.Project, true
}

// EnsureUser implements provision.Provisioner.
func (s *Server) EnsureUser(_ context.Context, email, _ string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.users[email]; ok {
		return id, nil
	}
	s.users[email] = s.id("user")
	return s.users[email], nil
}

// SetMember implements provision.Provisioner.
func (s *Server) SetMember(_ context.Context, workspaceID, userID, role string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setMember(workspaceID, userID, role)
	return nil
}

func (s *Server) setMember(workspaceID, userID, role string) *member {
	m, ok := s.members[[2]string{workspaceID, userID}]
	if !ok {
		m = &member{id: s.id("member")}
		s.members[[2]string{workspaceID, userID}] = m
	}
	if m.role != multicaapi.RoleOwner {
		m.role = role
	}
	return m
}

// RemoveMember implements provision.Provisioner.
func (s *Server) RemoveMember(_ context.Context, workspaceID, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.members[[2]string{workspaceID, userID}]; ok && m.role != multicaapi.RoleOwner {
		delete(s.members, [2]string{workspaceID, userID})
	}
	return nil
}

// CreateToken implements provision.Provisioner.
func (s *Server) CreateToken(_ context.Context, userID, name string, expiresInDays int) (provision.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &TokenRecord{ID: s.id("pat"), UserID: userID, Name: name}
	t.Value = "mul_" + t.ID
	if expiresInDays > 0 {
		exp := time.Now().UTC().AddDate(0, 0, expiresInDays)
		t.ExpiresAt = &exp
	}
	s.tokens[t.ID] = t
	return provision.Token{ID: t.ID, Value: t.Value, ExpiresAt: t.ExpiresAt}, nil
}

// RevokeToken implements provision.Provisioner.
func (s *Server) RevokeToken(_ context.Context, tokenID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.tokens[tokenID]; ok {
		t.Revoked = true
	}
	return nil
}

// RevokeTokens implements provision.Provisioner.
func (s *Server) RevokeTokens(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tokens {
		if t.UserID == userID {
			t.Revoked = true
		}
	}
	return nil
}

// Member returns a user's role in a workspace.
func (s *Server) Member(workspaceID, userID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.members[[2]string{workspaceID, userID}]
	if !ok {
		return "", false
	}
	return m.role, true
}

var _ provision.Provisioner = (*Server)(nil)
