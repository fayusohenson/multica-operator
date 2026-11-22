package multicaapi

import (
	"context"
	"net/http"
	"net/url"
)

// ListWorkspaces lists the workspaces the token's account belongs to.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	var out []Workspace
	err := c.do(ctx, http.MethodGet, "/api/workspaces", "", nil, &out)
	return out, err
}

// CreateWorkspace creates a workspace. A taken slug returns HTTP 409.
func (c *Client) CreateWorkspace(ctx context.Context, req WorkspaceRequest) (Workspace, error) {
	var out Workspace
	err := c.do(ctx, http.MethodPost, "/api/workspaces", "", req, &out)
	return out, err
}

// GetWorkspace reads a workspace.
func (c *Client) GetWorkspace(ctx context.Context, id string) (Workspace, error) {
	var out Workspace
	err := c.do(ctx, http.MethodGet, workspacePath(id), "", nil, &out)
	return out, err
}

// UpdateWorkspace updates the fields set in req.
func (c *Client) UpdateWorkspace(ctx context.Context, id string, req WorkspaceRequest) (Workspace, error) {
	var out Workspace
	err := c.do(ctx, http.MethodPatch, workspacePath(id), "", req, &out)
	return out, err
}

// DeleteWorkspace permanently deletes a workspace. Only its owner may.
func (c *Client) DeleteWorkspace(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, workspacePath(id), "", nil, nil)
}

// CreateToken creates a personal access token for the caller's account.
func (c *Client) CreateToken(ctx context.Context, req TokenRequest) (Token, error) {
	var out Token
	err := c.do(ctx, http.MethodPost, "/api/tokens", "", req, &out)
	return out, err
}

// RevokeToken revokes a token. Unknown IDs succeed.
func (c *Client) RevokeToken(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/tokens/"+url.PathEscape(id), "", nil, nil)
}

// ListAgents lists a workspace's unarchived agents.
func (c *Client) ListAgents(ctx context.Context, workspaceID string) ([]Agent, error) {
	var out []Agent
	err := c.do(ctx, http.MethodGet, "/api/agents", workspaceID, nil, &out)
	return out, err
}

// CreateAgent creates an agent. A taken name returns HTTP 409.
func (c *Client) CreateAgent(ctx context.Context, workspaceID string, req AgentRequest) (Agent, error) {
	var out Agent
	err := c.do(ctx, http.MethodPost, "/api/agents", workspaceID, req, &out)
	return out, err
}

// GetAgent reads an agent.
func (c *Client) GetAgent(ctx context.Context, workspaceID, id string) (Agent, error) {
	var out Agent
	err := c.do(ctx, http.MethodGet, agentPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateAgent updates the fields set in req.
func (c *Client) UpdateAgent(ctx context.Context, workspaceID, id string, req AgentRequest) (Agent, error) {
	var out Agent
	err := c.do(ctx, http.MethodPut, agentPath(id), workspaceID, req, &out)
	return out, err
}

// SetAgentSkills replaces an agent's skills.
func (c *Client) SetAgentSkills(ctx context.Context, workspaceID, id string, skillIDs []string) error {
	if skillIDs == nil {
		skillIDs = []string{}
	}
	return c.do(ctx, http.MethodPut, agentPath(id)+"/skills", workspaceID, map[string][]string{"skill_ids": skillIDs}, nil)
}

// ArchiveAgent archives an agent. An archived agent returns HTTP 409.
func (c *Client) ArchiveAgent(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodPost, agentPath(id)+"/archive", workspaceID, nil, nil)
}

// RestoreAgent restores an archived agent.
func (c *Client) RestoreAgent(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodPost, agentPath(id)+"/restore", workspaceID, nil, nil)
}

// CreateProject creates a project.
func (c *Client) CreateProject(ctx context.Context, workspaceID string, req ProjectRequest) (Project, error) {
	var out Project
	err := c.do(ctx, http.MethodPost, "/api/projects", workspaceID, req, &out)
	return out, err
}

// GetProject reads a project.
func (c *Client) GetProject(ctx context.Context, workspaceID, id string) (Project, error) {
	var out Project
	err := c.do(ctx, http.MethodGet, projectPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateProject updates the fields set in req.
func (c *Client) UpdateProject(ctx context.Context, workspaceID, id string, req ProjectRequest) (Project, error) {
	var out Project
	err := c.do(ctx, http.MethodPut, projectPath(id), workspaceID, req, &out)
	return out, err
}

// DeleteProject deletes a project; its issues remain in the workspace.
func (c *Client) DeleteProject(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, projectPath(id), workspaceID, nil, nil)
}

// ListMembers lists a workspace's members. Guests are omitted.
func (c *Client) ListMembers(ctx context.Context, workspaceID string) ([]Member, error) {
	var out []Member
	err := c.do(ctx, http.MethodGet, workspacePath(workspaceID)+"/members", "", nil, &out)
	return out, err
}

// UpdateMember changes a member's role. Only an owner may change an owner.
func (c *Client) UpdateMember(ctx context.Context, workspaceID, id string, req MemberRequest) (Member, error) {
	var out Member
	err := c.do(ctx, http.MethodPatch, memberPath(workspaceID, id), "", req, &out)
	return out, err
}

// DeleteMember removes a member. Only an owner may remove an owner.
func (c *Client) DeleteMember(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, memberPath(workspaceID, id), "", nil, nil)
}

// CreateInvitation invites an email address; it becomes a member on
// accepting. A member or a pending invitation for the address returns
// HTTP 409.
func (c *Client) CreateInvitation(ctx context.Context, workspaceID string, req InvitationRequest) (Invitation, error) {
	var out Invitation
	err := c.do(ctx, http.MethodPost, workspacePath(workspaceID)+"/members", "", req, &out)
	return out, err
}

// ListInvitations lists a workspace's pending, unexpired invitations.
func (c *Client) ListInvitations(ctx context.Context, workspaceID string) ([]Invitation, error) {
	var out []Invitation
	err := c.do(ctx, http.MethodGet, workspacePath(workspaceID)+"/invitations", "", nil, &out)
	return out, err
}

// RevokeInvitation revokes a pending invitation. Others return HTTP 404.
func (c *Client) RevokeInvitation(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, workspacePath(workspaceID)+"/invitations/"+url.PathEscape(id), "", nil, nil)
}

// ListSkills lists a workspace's skills without content or files.
func (c *Client) ListSkills(ctx context.Context, workspaceID string) ([]Skill, error) {
	var out []Skill
	err := c.do(ctx, http.MethodGet, "/api/skills", workspaceID, nil, &out)
	return out, err
}

// CreateSkill creates a skill. A taken name returns HTTP 409.
func (c *Client) CreateSkill(ctx context.Context, workspaceID string, req SkillRequest) (Skill, error) {
	var out Skill
	err := c.do(ctx, http.MethodPost, "/api/skills", workspaceID, req, &out)
	return out, err
}

// GetSkill reads a skill with its files.
func (c *Client) GetSkill(ctx context.Context, workspaceID, id string) (Skill, error) {
	var out Skill
	err := c.do(ctx, http.MethodGet, skillPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateSkill updates the fields set in req.
func (c *Client) UpdateSkill(ctx context.Context, workspaceID, id string, req SkillRequest) (Skill, error) {
	var out Skill
	err := c.do(ctx, http.MethodPut, skillPath(id), workspaceID, req, &out)
	return out, err
}

// DeleteSkill deletes a skill, detaching it from its agents.
func (c *Client) DeleteSkill(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, skillPath(id), workspaceID, nil, nil)
}

// CreateSquad creates a squad, with its leader as a member.
func (c *Client) CreateSquad(ctx context.Context, workspaceID string, req SquadRequest) (Squad, error) {
	var out Squad
	err := c.do(ctx, http.MethodPost, "/api/squads", workspaceID, req, &out)
	return out, err
}

// GetSquad reads a squad, including an archived one.
func (c *Client) GetSquad(ctx context.Context, workspaceID, id string) (Squad, error) {
	var out Squad
	err := c.do(ctx, http.MethodGet, squadPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateSquad updates the fields set in req. A new leader is added as a
// member; the old one keeps its membership and role.
func (c *Client) UpdateSquad(ctx context.Context, workspaceID, id string, req SquadRequest) (Squad, error) {
	var out Squad
	err := c.do(ctx, http.MethodPut, squadPath(id), workspaceID, req, &out)
	return out, err
}

// ArchiveSquad archives a squad, handing its issues to the leader. An
// archived squad returns HTTP 400.
func (c *Client) ArchiveSquad(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, squadPath(id), workspaceID, nil, nil)
}

// ListSquadMembers lists a squad's members.
func (c *Client) ListSquadMembers(ctx context.Context, workspaceID, id string) ([]SquadMember, error) {
	var out []SquadMember
	err := c.do(ctx, http.MethodGet, squadPath(id)+"/members", workspaceID, nil, &out)
	return out, err
}

// AddSquadMember adds a member to a squad.
func (c *Client) AddSquadMember(ctx context.Context, workspaceID, id string, m SquadMember) error {
	return c.do(ctx, http.MethodPost, squadPath(id)+"/members", workspaceID, m, nil)
}

// RemoveSquadMember removes a member other than the leader.
func (c *Client) RemoveSquadMember(ctx context.Context, workspaceID, id string, m SquadMember) error {
	return c.do(ctx, http.MethodDelete, squadPath(id)+"/members", workspaceID, m, nil)
}

// SetSquadMemberRole changes a member's role.
func (c *Client) SetSquadMemberRole(ctx context.Context, workspaceID, id string, m SquadMember) error {
	return c.do(ctx, http.MethodPatch, squadPath(id)+"/members/role", workspaceID, m, nil)
}

// ListLabels lists a workspace's labels of a resource type.
func (c *Client) ListLabels(ctx context.Context, workspaceID, resourceType string) ([]Label, error) {
	var out struct {
		Labels []Label `json:"labels"`
	}
	err := c.do(ctx, http.MethodGet, "/api/labels?resource_type="+url.QueryEscape(resourceType), workspaceID, nil, &out)
	return out.Labels, err
}

// CreateLabel creates a label. A taken name returns HTTP 409.
func (c *Client) CreateLabel(ctx context.Context, workspaceID string, req LabelRequest) (Label, error) {
	var out Label
	err := c.do(ctx, http.MethodPost, "/api/labels", workspaceID, req, &out)
	return out, err
}

// GetLabel reads a label.
func (c *Client) GetLabel(ctx context.Context, workspaceID, id string) (Label, error) {
	var out Label
	err := c.do(ctx, http.MethodGet, labelPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateLabel updates the fields set in req.
func (c *Client) UpdateLabel(ctx context.Context, workspaceID, id string, req LabelRequest) (Label, error) {
	var out Label
	err := c.do(ctx, http.MethodPut, labelPath(id), workspaceID, req, &out)
	return out, err
}

// DeleteLabel deletes a label, removing it from everything it labels.
func (c *Client) DeleteLabel(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, labelPath(id), workspaceID, nil, nil)
}

// ListIssueStatuses lists a workspace's issue statuses, archived included.
func (c *Client) ListIssueStatuses(ctx context.Context, workspaceID string) ([]IssueStatus, error) {
	var out struct {
		Statuses []IssueStatus `json:"statuses"`
	}
	err := c.do(ctx, http.MethodGet, "/api/issue-statuses?include_archived=true", workspaceID, nil, &out)
	return out.Statuses, err
}

// CreateIssueStatus creates an issue status. A taken key or name returns
// HTTP 409.
func (c *Client) CreateIssueStatus(ctx context.Context, workspaceID string, req IssueStatusRequest) (IssueStatus, error) {
	var out IssueStatus
	err := c.do(ctx, http.MethodPost, "/api/issue-statuses", workspaceID, req, &out)
	return out, err
}

// UpdateIssueStatus updates the fields set in req.
func (c *Client) UpdateIssueStatus(ctx context.Context, workspaceID, id string, req IssueStatusRequest) (IssueStatus, error) {
	var out IssueStatus
	err := c.do(ctx, http.MethodPatch, issueStatusPath(id), workspaceID, req, &out)
	return out, err
}

// ArchiveIssueStatus archives an issue status for good. One in use returns
// HTTP 409.
func (c *Client) ArchiveIssueStatus(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, issueStatusPath(id), workspaceID, nil, nil)
}

// ListProperties lists a workspace's properties, archived included.
func (c *Client) ListProperties(ctx context.Context, workspaceID string) ([]Property, error) {
	var out struct {
		Properties []Property `json:"properties"`
	}
	err := c.do(ctx, http.MethodGet, "/api/properties?include_archived=true", workspaceID, nil, &out)
	return out.Properties, err
}

// CreateProperty creates a property. A taken name returns HTTP 409.
func (c *Client) CreateProperty(ctx context.Context, workspaceID string, req PropertyRequest) (Property, error) {
	var out Property
	err := c.do(ctx, http.MethodPost, "/api/properties", workspaceID, req, &out)
	return out, err
}

// GetProperty reads a property.
func (c *Client) GetProperty(ctx context.Context, workspaceID, id string) (Property, error) {
	var out Property
	err := c.do(ctx, http.MethodGet, propertyPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateProperty updates the fields set in req. Removing an option in use
// returns HTTP 409.
func (c *Client) UpdateProperty(ctx context.Context, workspaceID, id string, req PropertyRequest) (Property, error) {
	var out Property
	err := c.do(ctx, http.MethodPatch, propertyPath(id), workspaceID, req, &out)
	return out, err
}

// CreateAutopilot creates an active autopilot.
func (c *Client) CreateAutopilot(ctx context.Context, workspaceID string, req AutopilotRequest) (Autopilot, error) {
	var out Autopilot
	err := c.do(ctx, http.MethodPost, "/api/autopilots", workspaceID, req, &out)
	return out, err
}

// GetAutopilot reads an autopilot, including an archived one, and its
// triggers.
func (c *Client) GetAutopilot(ctx context.Context, workspaceID, id string) (Autopilot, []AutopilotTrigger, error) {
	var out struct {
		Autopilot Autopilot          `json:"autopilot"`
		Triggers  []AutopilotTrigger `json:"triggers"`
	}
	err := c.do(ctx, http.MethodGet, autopilotPath(id), workspaceID, nil, &out)
	return out.Autopilot, out.Triggers, err
}

// UpdateAutopilot updates the fields set in req.
func (c *Client) UpdateAutopilot(ctx context.Context, workspaceID, id string, req AutopilotRequest) (Autopilot, error) {
	var out Autopilot
	err := c.do(ctx, http.MethodPatch, autopilotPath(id), workspaceID, req, &out)
	return out, err
}

// ArchiveAutopilot archives an autopilot, stopping its triggers.
func (c *Client) ArchiveAutopilot(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, autopilotPath(id), workspaceID, nil, nil)
}

// CreateAutopilotTrigger adds a trigger to an autopilot.
func (c *Client) CreateAutopilotTrigger(ctx context.Context, workspaceID, id string, req AutopilotTriggerRequest) (AutopilotTrigger, error) {
	var out AutopilotTrigger
	err := c.do(ctx, http.MethodPost, autopilotPath(id)+"/triggers", workspaceID, req, &out)
	return out, err
}

// UpdateAutopilotTrigger updates the fields set in req.
func (c *Client) UpdateAutopilotTrigger(ctx context.Context, workspaceID, id, triggerID string, req AutopilotTriggerRequest) (AutopilotTrigger, error) {
	var out AutopilotTrigger
	err := c.do(ctx, http.MethodPatch, triggerPath(id, triggerID), workspaceID, req, &out)
	return out, err
}

// DeleteAutopilotTrigger deletes a trigger.
func (c *Client) DeleteAutopilotTrigger(ctx context.Context, workspaceID, id, triggerID string) error {
	return c.do(ctx, http.MethodDelete, triggerPath(id, triggerID), workspaceID, nil, nil)
}

// SetAutopilotTriggerSigningSecret sets the secret webhook deliveries are
// signed with; empty clears it.
func (c *Client) SetAutopilotTriggerSigningSecret(ctx context.Context, workspaceID, id, triggerID, secret string) error {
	return c.do(ctx, http.MethodPut, triggerPath(id, triggerID)+"/signing-secret", workspaceID, map[string]string{"signing_secret": secret}, nil)
}

// ListIssueWorkflows lists a workspace's workflows.
func (c *Client) ListIssueWorkflows(ctx context.Context, workspaceID string) ([]IssueWorkflow, error) {
	var out struct {
		Workflows []IssueWorkflow `json:"workflows"`
	}
	err := c.do(ctx, http.MethodGet, "/api/issue-workflows", workspaceID, nil, &out)
	return out.Workflows, err
}

// CreateIssueWorkflow creates a workflow. A taken name returns HTTP 409.
func (c *Client) CreateIssueWorkflow(ctx context.Context, workspaceID string, req IssueWorkflowRequest) (IssueWorkflow, error) {
	var out IssueWorkflow
	err := c.do(ctx, http.MethodPost, "/api/issue-workflows", workspaceID, req, &out)
	return out, err
}

// GetIssueWorkflow reads a workflow.
func (c *Client) GetIssueWorkflow(ctx context.Context, workspaceID, id string) (IssueWorkflow, error) {
	var out IssueWorkflow
	err := c.do(ctx, http.MethodGet, issueWorkflowPath(id), workspaceID, nil, &out)
	return out, err
}

// UpdateIssueWorkflow updates the fields set in req. Removing a status that
// issues of its projects use returns HTTP 409 with code
// workflow_status_mapping_required, unless StatusMapping moves them.
func (c *Client) UpdateIssueWorkflow(ctx context.Context, workspaceID, id string, req IssueWorkflowRequest) (IssueWorkflow, error) {
	var out IssueWorkflow
	err := c.do(ctx, http.MethodPatch, issueWorkflowPath(id), workspaceID, req, &out)
	return out, err
}

// DeleteIssueWorkflow deletes a workflow. One in use returns HTTP 409.
func (c *Client) DeleteIssueWorkflow(ctx context.Context, workspaceID, id string) error {
	return c.do(ctx, http.MethodDelete, issueWorkflowPath(id), workspaceID, nil, nil)
}

// SetProjectWorkflow switches a project to a workflow, moving issues per
// mapping off statuses it lacks, as UpdateIssueWorkflow does.
func (c *Client) SetProjectWorkflow(ctx context.Context, workspaceID, projectID, workflowID string, mapping map[string]string) error {
	body := map[string]any{"workflow_id": workflowID, "status_mapping": mapping}
	return c.do(ctx, http.MethodPost, projectPath(projectID)+"/workflow", workspaceID, body, nil)
}

func workspacePath(id string) string { return "/api/workspaces/" + url.PathEscape(id) }
func agentPath(id string) string     { return "/api/agents/" + url.PathEscape(id) }
func projectPath(id string) string   { return "/api/projects/" + url.PathEscape(id) }
func skillPath(id string) string     { return "/api/skills/" + url.PathEscape(id) }
func squadPath(id string) string     { return "/api/squads/" + url.PathEscape(id) }
func labelPath(id string) string     { return "/api/labels/" + url.PathEscape(id) }
func propertyPath(id string) string  { return "/api/properties/" + url.PathEscape(id) }
func autopilotPath(id string) string { return "/api/autopilots/" + url.PathEscape(id) }

func issueStatusPath(id string) string   { return "/api/issue-statuses/" + url.PathEscape(id) }
func issueWorkflowPath(id string) string { return "/api/issue-workflows/" + url.PathEscape(id) }

func triggerPath(id, triggerID string) string {
	return autopilotPath(id) + "/triggers/" + url.PathEscape(triggerID)
}

func memberPath(workspaceID, id string) string {
	return workspacePath(workspaceID) + "/members/" + url.PathEscape(id)
}
