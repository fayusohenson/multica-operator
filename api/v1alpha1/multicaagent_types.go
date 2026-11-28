package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AgentPermissionMode controls who may run an agent.
// +kubebuilder:validation:Enum=Private;PublicTo
type AgentPermissionMode string

// Agent permission modes.
const (
	// AgentPermissionModePrivate lets only the agent's owner run it.
	AgentPermissionModePrivate AgentPermissionMode = "Private"
	// AgentPermissionModePublicTo lets the whole workspace run it.
	AgentPermissionModePublicTo AgentPermissionMode = "PublicTo"
)

// AgentToolDetailsVisibility controls who may read an agent's tool calls.
// +kubebuilder:validation:Enum=Everyone;Restricted
type AgentToolDetailsVisibility string

// Agent tool details visibilities.
const (
	// AgentToolDetailsVisibilityEveryone shows tool inputs and outputs to all.
	AgentToolDetailsVisibilityEveryone AgentToolDetailsVisibility = "Everyone"
	// AgentToolDetailsVisibilityRestricted shows them only to the agent's
	// owner and workspace owners and admins.
	AgentToolDetailsVisibilityRestricted AgentToolDetailsVisibility = "Restricted"
)

// ConversationStarter is a chat starter shown for an agent.
type ConversationStarter struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=80
	Label string `json:"label"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4000
	Prompt string `json:"prompt"`
}

// AgentEnvVar is an environment variable of the agent's runs.
// +kubebuilder:validation:XValidation:rule="!(has(self.value) && has(self.valueFrom))",message="value and valueFrom are mutually exclusive"
type AgentEnvVar struct {
	// +kubebuilder:validation:Pattern=`^[^=]+$`
	Name string `json:"name"`

	// Value may not be "****", which Multica reads as "keep the stored
	// value".
	// +kubebuilder:validation:XValidation:rule="self != '****'",message="value \"****\" is reserved by Multica; read it from a Secret with valueFrom"
	// +optional
	Value string `json:"value,omitempty"`

	// ValueFrom reads the value from a Secret key, which defaults to name.
	// +optional
	ValueFrom *SecretValueFrom `json:"valueFrom,omitempty"`
}

// MulticaAgentSpec defines the desired state of an agent. Unset fields are
// left as they are remotely.
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) != has(self.serverRef)",message="exactly one of accountRef and serverRef must be set"
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) != has(self.workspaceRef)",message="workspaceRef is required with serverRef and comes from the account with accountRef"
// +kubebuilder:validation:XValidation:rule="[has(self.runtimeID), has(self.runtimeIDFrom), has(self.runtimeRef)].exists_one(x, x)",message="exactly one of runtimeID, runtimeIDFrom, and runtimeRef must be set"
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) == has(oldSelf.accountRef) && (!has(self.accountRef) || self.accountRef == oldSelf.accountRef)",message="accountRef is immutable; recreate the resource"
// +kubebuilder:validation:XValidation:rule="has(self.serverRef) == has(oldSelf.serverRef) && (!has(self.serverRef) || self.serverRef == oldSelf.serverRef)",message="serverRef is immutable; recreate the resource"
// +kubebuilder:validation:XValidation:rule="has(self.workspaceRef) == has(oldSelf.workspaceRef) && (!has(self.workspaceRef) || self.workspaceRef == oldSelf.workspaceRef)",message="workspaceRef is immutable; recreate the resource"
type MulticaAgentSpec struct {
	// AccountRef creates the agent as a MulticaServiceAccount in the same
	// namespace, in its workspace. An agent may always use runtimes its
	// owner registered, so use the account whose token the runtime runs with.
	// +optional
	AccountRef *MulticaAccountRef `json:"accountRef,omitempty"`

	// ServerRef creates the agent as the admin token's account.
	// +optional
	ServerRef *MulticaServerRef `json:"serverRef,omitempty"`

	// +optional
	WorkspaceRef *MulticaWorkspaceRef `json:"workspaceRef,omitempty"`

	// RuntimeID binds the agent to a runtime.
	// +kubebuilder:validation:MinLength=1
	// +optional
	RuntimeID string `json:"runtimeID,omitempty"`

	// RuntimeIDFrom reads the runtime ID from a ConfigMap key in the same
	// namespace, e.g. one a runtime's controller writes when it
	// registers. The key defaults to "runtimeID". Changes rebind the agent
	// within 10 minutes.
	// +optional
	RuntimeIDFrom *ConfigMapValueFrom `json:"runtimeIDFrom,omitempty"`

	// RuntimeRef binds the agent to a MulticaRuntime in the same namespace
	// and workspace once it finds a registered runtime and is not in
	// Conflict, and follows it when its runtime ID changes.
	// +optional
	RuntimeRef *LocalObjectReference `json:"runtimeRef,omitempty"`

	// AgentIDConfigMap is a ConfigMap in the same namespace that the
	// operator writes the agent ID to under key "agentID", e.g. for a runtime
	// that binds agents by ID.
	// +optional
	AgentIDConfigMap *AgentIDConfigMap `json:"agentIDConfigMap,omitempty"`

	// Name is unique within the workspace.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// AdoptionPolicy applies when an unarchived agent with this name exists
	// that this resource did not create. Never (default) reports Conflict and
	// leaves it alone, so a typo cannot take over someone's agent.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// Description is shown to the team; it is not part of the prompt.
	// +kubebuilder:validation:MaxLength=255
	// +optional
	Description string `json:"description,omitempty"`

	// Instructions are given to the agent on every run.
	// +optional
	Instructions string `json:"instructions,omitempty"`

	// Model overrides the runtime's default model.
	// +optional
	Model string `json:"model,omitempty"`

	// ThinkingLevel, where the runtime supports one. Some runtimes also
	// require model.
	// +optional
	ThinkingLevel string `json:"thinkingLevel,omitempty"`

	// ConversationStarters are shown in the agent's chat.
	// +kubebuilder:validation:MaxItems=3
	// +listType=atomic
	// +optional
	ConversationStarters []ConversationStarter `json:"conversationStarters,omitempty"`

	// MaxConcurrentTasks caps concurrent runs.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=50
	// +optional
	MaxConcurrentTasks *int32 `json:"maxConcurrentTasks,omitempty"`

	// CustomArgs are appended to the coding tool's command line.
	// +listType=atomic
	// +optional
	CustomArgs []string `json:"customArgs,omitempty"`

	// SkillIDs and skillRefs together are the skills attached to the agent.
	// Both unset leaves them alone; [] detaches all.
	// +listType=set
	// +optional
	SkillIDs *[]string `json:"skillIDs,omitempty"`

	// SkillRefs names MulticaSkills attached to the agent, with skillIDs.
	// +listType=atomic
	// +optional
	SkillRefs []LocalObjectReference `json:"skillRefs,omitempty"`

	// MCPServerIDs and mcpServerRefs together are the workspace MCP servers
	// attached to the agent, each enabled. Both unset leaves them alone; []
	// detaches all.
	// +listType=set
	// +optional
	MCPServerIDs *[]string `json:"mcpServerIDs,omitempty"`

	// MCPServerRefs names MulticaMCPServers attached to the agent, with
	// mcpServerIDs.
	// +listType=atomic
	// +optional
	MCPServerRefs []LocalObjectReference `json:"mcpServerRefs,omitempty"`

	// Env replaces the environment variables of the agent's runs; [] removes
	// them. Unset leaves them alone. Multica does not return values, so only
	// a changed number of variables is corrected; Secret changes apply
	// within 10 minutes.
	// +listType=map
	// +listMapKey=name
	// +optional
	Env *[]AgentEnvVar `json:"env,omitempty"`

	// PermissionMode controls who may run the agent: its owner only
	// (Private) or the whole workspace (PublicTo). Workflow handoffs and
	// autopilots run by a squad only accept a Private agent from its owner.
	// +optional
	PermissionMode AgentPermissionMode `json:"permissionMode,omitempty"`

	// ToolDetailsVisibility controls who may read the inputs and outputs of
	// the agent's tool calls in run logs: Everyone (default in Multica) or
	// Restricted to the agent's owner and workspace owners and admins.
	// +optional
	ToolDetailsVisibility AgentToolDetailsVisibility `json:"toolDetailsVisibility,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Multica has no
	// hard delete for agents; Archive (default) stops a removed agent from
	// running while keeping its history restorable.
	// +kubebuilder:validation:Enum=Orphan;Archive
	// +kubebuilder:default=Archive
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// AgentIDConfigMap is a ConfigMap the operator owns and writes the agent ID
// to.
type AgentIDConfigMap struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +optional
	Template *MetadataTemplate `json:"template,omitempty"`
}

// MulticaAgentStatus defines the observed state of an agent.
type MulticaAgentStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	AgentID string `json:"agentID,omitempty"`

	// +optional
	RuntimeID string `json:"runtimeID,omitempty"`

	// EnvHash identifies the env last written.
	// +optional
	EnvHash string `json:"envHash,omitempty"`

	// Adopted is true when the agent existed before this resource managed it.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=magt
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="AgentID",type=string,JSONPath=`.status.agentID`
// +kubebuilder:printcolumn:name="RuntimeID",type=string,JSONPath=`.status.runtimeID`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaAgent manages an agent bound to a runtime.
type MulticaAgent struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaAgentSpec   `json:"spec,omitempty"`
	Status MulticaAgentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaAgentList contains a list of MulticaAgent.
type MulticaAgentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaAgent `json:"items"`
}
