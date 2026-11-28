package multicaapi

import (
	"encoding/json"
	"time"
)

// Request types omit empty fields, so an update leaves them unchanged. Their
// JSON keys match the response types, which drift detection relies on.

// Workspace is a workspace.
type Workspace struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Slug        string                     `json:"slug"`
	IssuePrefix string                     `json:"issue_prefix"`
	Description string                     `json:"description"`
	Context     string                     `json:"context"`
	Repos       []WorkspaceRepo            `json:"repos"`
	Settings    map[string]json.RawMessage `json:"settings"`
}

// WorkspaceRepo is a repository of a workspace.
type WorkspaceRepo struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// WorkspaceRequest creates or updates a workspace. Slug is create-only;
// Repos and Settings are update-only and replace every repository or
// setting when set.
type WorkspaceRequest struct {
	Name        string                     `json:"name,omitempty"`
	Slug        string                     `json:"slug,omitempty"`
	IssuePrefix string                     `json:"issue_prefix,omitempty"`
	Description string                     `json:"description,omitempty"`
	Context     string                     `json:"context,omitempty"`
	Repos       *[]WorkspaceRepo           `json:"repos,omitempty"`
	Settings    map[string]json.RawMessage `json:"settings,omitempty"`
}

// User is an account.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// Token is a personal access token. Token holds the value only in the create
// response.
type Token struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// TokenRequest creates a token. ExpiresInDays 0 never expires.
type TokenRequest struct {
	Name          string `json:"name"`
	ExpiresInDays int    `json:"expires_in_days"`
}

// ConversationStarter is a chat starter shown for an agent.
type ConversationStarter struct {
	Label  string `json:"label"`
	Prompt string `json:"prompt"`
}

// Skill is a workspace skill. Lists and agents omit Content and Files.
type Skill struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Content     string      `json:"content"`
	Files       []SkillFile `json:"files"`
}

// SkillFile is a supporting file of a skill.
type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillRequest creates or updates a skill. Files replaces every supporting
// file when set.
type SkillRequest struct {
	Name        string       `json:"name,omitempty"`
	Description string       `json:"description,omitempty"`
	Content     string       `json:"content,omitempty"`
	Files       *[]SkillFile `json:"files,omitempty"`
}

// Agent is an agent.
type Agent struct {
	ID                    string                `json:"id"`
	Name                  string                `json:"name"`
	RuntimeID             string                `json:"runtime_id"`
	Description           string                `json:"description"`
	Instructions          string                `json:"instructions"`
	Model                 string                `json:"model"`
	ThinkingLevel         string                `json:"thinking_level"`
	ConversationStarters  []ConversationStarter `json:"conversation_starters"`
	MaxConcurrentTasks    int32                 `json:"max_concurrent_tasks"`
	CustomArgs            []string              `json:"custom_args"`
	PermissionMode        string                `json:"permission_mode"`
	Skills                []Skill               `json:"skills"`
	CustomEnvKeyCount     int                   `json:"custom_env_key_count"`
	ToolDetailsVisibility string                `json:"tool_details_visibility"`
	ArchivedAt            *string               `json:"archived_at"`
}

// AgentRequest creates or updates an agent. SkillIDs is create-only; use
// SetAgentSkills afterwards. ToolDetailsVisibility is update-only.
type AgentRequest struct {
	Name                  string                `json:"name,omitempty"`
	RuntimeID             string                `json:"runtime_id,omitempty"`
	Description           string                `json:"description,omitempty"`
	Instructions          string                `json:"instructions,omitempty"`
	Model                 string                `json:"model,omitempty"`
	ThinkingLevel         string                `json:"thinking_level,omitempty"`
	ConversationStarters  []ConversationStarter `json:"conversation_starters,omitempty"`
	MaxConcurrentTasks    *int32                `json:"max_concurrent_tasks,omitempty"`
	CustomArgs            []string              `json:"custom_args,omitempty"`
	PermissionMode        string                `json:"permission_mode,omitempty"`
	SkillIDs              []string              `json:"skill_ids,omitempty"`
	ToolDetailsVisibility string                `json:"tool_details_visibility,omitempty"`
}

// Project is a project.
type Project struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Priority    string `json:"priority"`
	Icon        string `json:"icon"`
	LeadType    string `json:"lead_type"`
	LeadID      string `json:"lead_id"`
	StartDate   string `json:"start_date"`
	DueDate     string `json:"due_date"`
	WorkflowID  string `json:"workflow_id"`
	Visibility  string `json:"visibility"`
}

// ProjectRequest creates or updates a project. Making a project private
// keeps the caller and a member lead as its members.
type ProjectRequest struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status,omitempty"`
	Priority    string `json:"priority,omitempty"`
	Icon        string `json:"icon,omitempty"`
	LeadType    string `json:"lead_type,omitempty"`
	LeadID      string `json:"lead_id,omitempty"`
	StartDate   string `json:"start_date,omitempty"`
	DueDate     string `json:"due_date,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
}

// ProjectMember is a member of a project.
type ProjectMember struct {
	UserID string `json:"user_id"`
}

// ProjectResource is a resource of a project, e.g. a github_repo.
type ProjectResource struct {
	ID           string          `json:"id"`
	ResourceType string          `json:"resource_type"`
	ResourceRef  json.RawMessage `json:"resource_ref"`
	Label        string          `json:"label"`
	Position     int32           `json:"position"`
}

// ProjectResourceRequest creates or updates a project resource.
// ResourceType is create-only; an empty Label clears it.
type ProjectResourceRequest struct {
	ResourceType string          `json:"resource_type,omitempty"`
	ResourceRef  json.RawMessage `json:"resource_ref"`
	Label        string          `json:"label"`
	Position     int32           `json:"position"`
}

// GitRepoRef is the resource_ref of a github_repo resource.
type GitRepoRef struct {
	URL               string `json:"url"`
	DefaultBranchHint string `json:"default_branch_hint,omitempty"`
	Ref               string `json:"ref,omitempty"`
}

// Member is a workspace member with its user's name and email.
type Member struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
	Role   string `json:"role"`
	Email  string `json:"email"`
}

// MemberRequest changes a member's role.
type MemberRequest struct {
	Role string `json:"role"`
}

// Invitation is an invitation to a workspace.
type Invitation struct {
	ID           string     `json:"id"`
	WorkspaceID  string     `json:"workspace_id"`
	InviteeEmail string     `json:"invitee_email"`
	Role         string     `json:"role"`
	Status       string     `json:"status"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

// InvitationRequest invites an email address to a workspace.
type InvitationRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Squad is a group of agents and members led by an agent.
type Squad struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Instructions string  `json:"instructions"`
	HandoffMode  string  `json:"handoff_mode"`
	LeaderID     string  `json:"leader_id"`
	ArchivedAt   *string `json:"archived_at"`
}

// SquadRequest creates or updates a squad. Instructions and HandoffMode are update-only.
type SquadRequest struct {
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	HandoffMode  string `json:"handoff_mode,omitempty"`
	LeaderID     string `json:"leader_id,omitempty"`
}

// SquadMember is an agent or member of a squad. MemberType is "agent" or
// "member", whose MemberID is a user ID.
type SquadMember struct {
	MemberType string `json:"member_type"`
	MemberID   string `json:"member_id"`
	Role       string `json:"role"`
}

// Label is a label for issues, agents, or skills.
type Label struct {
	ID           string `json:"id"`
	ResourceType string `json:"resource_type"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Color        string `json:"color"`
}

// LabelRequest creates or updates a label. ResourceType is create-only.
type LabelRequest struct {
	ResourceType string `json:"resource_type,omitempty"`
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
	Color        string `json:"color,omitempty"`
}

// IssueStatus is an issue status. Category is reported in a legacy form.
type IssueStatus struct {
	ID          string  `json:"id"`
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Color       string  `json:"color"`
	Icon        string  `json:"icon"`
	ArchivedAt  *string `json:"archived_at"`
}

// IssueStatusRequest creates or updates an issue status. Key and Category
// are create-only.
type IssueStatusRequest struct {
	Key         string `json:"key,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Color       string `json:"color,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// Property is a custom issue property.
type Property struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Description string         `json:"description"`
	Icon        string         `json:"icon"`
	Config      PropertyConfig `json:"config"`
	Archived    bool           `json:"archived"`
}

// PropertyConfig holds a select property's options.
type PropertyConfig struct {
	Options []PropertyOption `json:"options"`
}

// PropertyOption is a select option. Issues store its ID.
type PropertyOption struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// PropertyRequest creates or updates a property. Type is create-only, and
// Config replaces every option.
type PropertyRequest struct {
	Name        string          `json:"name,omitempty"`
	Type        string          `json:"type,omitempty"`
	Description string          `json:"description,omitempty"`
	Icon        string          `json:"icon,omitempty"`
	Config      *PropertyConfig `json:"config,omitempty"`
	Archived    *bool           `json:"archived,omitempty"`
}

// Autopilot runs an agent or squad on a schedule or webhook.
type Autopilot struct {
	ID                 string                `json:"id"`
	Title              string                `json:"title"`
	Description        string                `json:"description"`
	ProjectID          string                `json:"project_id"`
	AssigneeType       string                `json:"assignee_type"`
	AssigneeID         string                `json:"assignee_id"`
	Status             string                `json:"status"`
	PauseReason        string                `json:"pause_reason"`
	ExecutionMode      string                `json:"execution_mode"`
	IssueTitleTemplate string                `json:"issue_title_template"`
	Subscribers        []AutopilotSubscriber `json:"subscribers"`
}

// AutopilotSubscriber is a member notified of an autopilot's issues.
type AutopilotSubscriber struct {
	UserType string `json:"user_type"`
	UserID   string `json:"user_id"`
}

// AutopilotRequest creates or updates an autopilot. Status is update-only,
// and Subscribers replaces every subscriber when set.
type AutopilotRequest struct {
	Title              string                 `json:"title,omitempty"`
	Description        string                 `json:"description,omitempty"`
	ProjectID          string                 `json:"project_id,omitempty"`
	AssigneeType       string                 `json:"assignee_type,omitempty"`
	AssigneeID         string                 `json:"assignee_id,omitempty"`
	Status             string                 `json:"status,omitempty"`
	ExecutionMode      string                 `json:"execution_mode,omitempty"`
	IssueTitleTemplate string                 `json:"issue_title_template,omitempty"`
	Subscribers        *[]AutopilotSubscriber `json:"subscribers,omitempty"`
}

// AutopilotTrigger fires an autopilot on a schedule or webhook.
type AutopilotTrigger struct {
	ID                string               `json:"id"`
	Kind              string               `json:"kind"`
	Label             string               `json:"label"`
	Enabled           bool                 `json:"enabled"`
	CronExpression    string               `json:"cron_expression"`
	Timezone          string               `json:"timezone"`
	Provider          string               `json:"provider"`
	EventFilters      []WebhookEventFilter `json:"event_filters"`
	WebhookToken      string               `json:"webhook_token"`
	WebhookPath       string               `json:"webhook_path"`
	WebhookURL        string               `json:"webhook_url"`
	HasSigningSecret  bool                 `json:"has_signing_secret"`
	SigningSecretHint string               `json:"signing_secret_hint"`
}

// AutopilotTriggerRequest creates or updates a trigger. Kind and Provider
// are create-only.
type AutopilotTriggerRequest struct {
	Kind           string                `json:"kind,omitempty"`
	Label          string                `json:"label,omitempty"`
	Enabled        *bool                 `json:"enabled,omitempty"`
	CronExpression string                `json:"cron_expression,omitempty"`
	Timezone       string                `json:"timezone,omitempty"`
	Provider       string                `json:"provider,omitempty"`
	EventFilters   *[]WebhookEventFilter `json:"event_filters,omitempty"`
}

// WebhookEventFilter matches webhook events by name, action, and payload.
type WebhookEventFilter struct {
	Event      string             `json:"event"`
	Actions    []string           `json:"actions,omitempty"`
	Conditions []WebhookCondition `json:"conditions,omitempty"`
}

// WebhookCondition tests a payload field.
type WebhookCondition struct {
	Path       string            `json:"path"`
	Op         string            `json:"op"`
	Value      json.RawMessage   `json:"value,omitempty"`
	Values     []json.RawMessage `json:"values,omitempty"`
	IgnoreCase bool              `json:"ignore_case,omitempty"`
}

// IssueWorkflow is the ordered statuses of a project's issues and who each
// hands its issues to.
type IssueWorkflow struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	IsDefault   bool           `json:"is_default"`
	Steps       []WorkflowStep `json:"steps"`
}

// WorkflowStep is a workflow status and its handoff.
type WorkflowStep struct {
	StatusKey     string          `json:"status_key"`
	Handler       WorkflowHandler `json:"handler"`
	Instructions  string          `json:"instructions,omitempty"`
	NextStatusKey string          `json:"next_status_key,omitempty"`
	BackStatusKey string          `json:"back_status_key,omitempty"`
}

// WorkflowHandler receives a step's issues. ID is set for an agent, squad,
// or member (a user ID).
type WorkflowHandler struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
}

// IssueWorkflowRequest creates or updates a workflow. Steps replaces every
// step; StatusMapping moves issues off statuses it removes.
type IssueWorkflowRequest struct {
	Name          string            `json:"name,omitempty"`
	Description   string            `json:"description,omitempty"`
	Steps         *[]WorkflowStep   `json:"steps,omitempty"`
	StatusMapping map[string]string `json:"status_mapping,omitempty"`
}

// MCPServer is a workspace MCP server. Its config is never returned.
// Enabled is set when listed for an agent.
type MCPServer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// MCPServerRequest creates or updates a workspace MCP server. Config is
// the server's entry under mcpServers.
type MCPServerRequest struct {
	Name   string          `json:"name,omitempty"`
	Config json.RawMessage `json:"config,omitempty"`
}

// QuickAction is a preset prompt for an agent or squad, run on an issue.
type QuickAction struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	AssigneeType string `json:"assignee_type"`
	AssigneeID   string `json:"assignee_id"`
	Prompt       string `json:"prompt"`
	Status       string `json:"status"`
}

// QuickActionRequest creates or updates a quick action. Status is
// update-only.
type QuickActionRequest struct {
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
	AssigneeType string `json:"assignee_type,omitempty"`
	AssigneeID   string `json:"assignee_id,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	Status       string `json:"status,omitempty"`
}

// Runtime is an agent runtime a daemon or cloud bridge registered. ProfileID
// is set for an instance of a custom runtime profile.
type Runtime struct {
	ID                 string     `json:"id"`
	DaemonID           string     `json:"daemon_id"`
	Name               string     `json:"name"`
	CustomName         string     `json:"custom_name"`
	Provider           string     `json:"provider"`
	ProfileID          string     `json:"profile_id"`
	Status             string     `json:"status"`
	OwnerID            string     `json:"owner_id"`
	Visibility         string     `json:"visibility"`
	SharedWith         []string   `json:"shared_with"`
	MaxConcurrentTasks *int32     `json:"max_concurrent_tasks"`
	LastSeenAt         *time.Time `json:"last_seen_at"`
}

// RuntimeRequest updates a runtime. Setting Visibility also resets
// SharedWith, unless it is set too.
type RuntimeRequest struct {
	Visibility         string    `json:"visibility,omitempty"`
	SharedWith         *[]string `json:"shared_with,omitempty"`
	CustomName         *string   `json:"custom_name,omitempty"`
	MaxConcurrentTasks *int32    `json:"max_concurrent_tasks,omitempty"`
}

// Error codes the server returns with some refusals.
const (
	CodeStatusMappingRequired                   = "workflow_status_mapping_required"
	CodeRuntimeHasNonownerDependents            = "runtime_has_nonowner_dependents"
	CodeRuntimeAccessRevocationBusy             = "runtime_access_revocation_busy"
	CodeRuntimeHasActiveAgents                  = "runtime_has_active_agents"
	CodeRuntimeDeleteNotDrained                 = "runtime_delete_not_drained"
	CodeRuntimeProfileInstanceDeleteUnsupported = "runtime_profile_instance_delete_unsupported"
	CodeRuntimeManagedByConnection              = "runtime_managed_by_connection"
)

// RoleOwner is the workspace role of its owner, which only an owner may change.
const RoleOwner = "owner"

// ResourceTypeGitHubRepo is the project resource type of a GitHub repository.
const ResourceTypeGitHubRepo = "github_repo"

// GetID returns the workspace's ID.
func (o Workspace) GetID() string { return o.ID }

// GetID returns the agent's ID.
func (o Agent) GetID() string { return o.ID }

// GetID returns the project's ID.
func (o Project) GetID() string { return o.ID }

// GetID returns the skill's ID.
func (o Skill) GetID() string { return o.ID }

// GetID returns the squad's ID.
func (o Squad) GetID() string { return o.ID }

// GetID returns the label's ID.
func (o Label) GetID() string { return o.ID }

// GetID returns the property's ID.
func (o Property) GetID() string { return o.ID }

// GetID returns the autopilot's ID.
func (o Autopilot) GetID() string { return o.ID }

// GetID returns the workflow's ID.
func (o IssueWorkflow) GetID() string { return o.ID }

// GetID returns the MCP server's ID.
func (o MCPServer) GetID() string { return o.ID }

// GetID returns the quick action's ID.
func (o QuickAction) GetID() string { return o.ID }

// GetID returns the issue status's ID.
func (o IssueStatus) GetID() string { return o.ID }
