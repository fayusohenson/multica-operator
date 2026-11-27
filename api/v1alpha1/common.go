package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// DeletionPolicy selects what happens to the remote object when the custom
// resource is deleted.
type DeletionPolicy string

const (
	// DeletionPolicyOrphan leaves the remote object in place.
	DeletionPolicyOrphan DeletionPolicy = "Orphan"
	// DeletionPolicyDelete deletes the remote object.
	DeletionPolicyDelete DeletionPolicy = "Delete"
	// DeletionPolicyArchive archives the remote object; it can be restored.
	DeletionPolicyArchive DeletionPolicy = "Archive"
)

// AdoptionPolicy selects what happens when a remote object with the same
// identity exists that this resource did not create.
// +kubebuilder:validation:Enum=Never;Adopt
type AdoptionPolicy string

const (
	// AdoptionPolicyNever reports Conflict and leaves the object alone.
	AdoptionPolicyNever AdoptionPolicy = "Never"
	// AdoptionPolicyAdopt manages the object as if this resource created it,
	// including its deletionPolicy.
	AdoptionPolicyAdopt AdoptionPolicy = "Adopt"
)

// MemberRole is a workspace role. Owners are never set or changed.
// +kubebuilder:validation:Enum=Member;Admin
type MemberRole string

// Workspace roles.
const (
	MemberRoleMember MemberRole = "Member"
	MemberRoleAdmin  MemberRole = "Admin"
)

// MulticaServerRef names a MulticaServer in the same namespace.
type MulticaServerRef struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// MulticaWorkspaceRef selects a workspace: a MulticaWorkspace in the same
// namespace, or a literal workspace ID.
// +kubebuilder:validation:XValidation:rule="has(self.name) != has(self.workspaceID)",message="exactly one of name and workspaceID must be set"
type MulticaWorkspaceRef struct {
	// Name of a MulticaWorkspace in the same namespace.
	// +kubebuilder:validation:MinLength=1
	// +optional
	Name string `json:"name,omitempty"`

	// WorkspaceID is a literal workspace ID.
	// +kubebuilder:validation:MinLength=1
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`
}

// MulticaAccountRef names a MulticaServiceAccount in the same namespace.
type MulticaAccountRef struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// MulticaRef selects a remote object: a custom resource of the kind each
// field names, in the same namespace, or a literal ID.
// +kubebuilder:validation:XValidation:rule="has(self.name) != has(self.id)",message="exactly one of name and id must be set"
type MulticaRef struct {
	// +kubebuilder:validation:MinLength=1
	// +optional
	Name string `json:"name,omitempty"`

	// +kubebuilder:validation:MinLength=1
	// +optional
	ID string `json:"id,omitempty"`
}

// MetadataTemplate is metadata stamped on a Secret or ConfigMap the operator
// writes. Only these keys are managed: keys others write are left alone, and
// a key dropped here is removed from the object.
type MetadataTemplate struct {
	// +kubebuilder:validation:MaxProperties=64
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('multica-operator.dev/'))",message="annotations must not use the multica-operator.dev/ prefix, which the operator reserves"
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// +kubebuilder:validation:MaxProperties=64
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('multica-operator.dev/') && k != 'app.kubernetes.io/managed-by')",message="labels must not use the multica-operator.dev/ prefix or app.kubernetes.io/managed-by, which the operator sets"
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
}

// LocalObjectReference names an object in the same namespace.
type LocalObjectReference struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// KeySelector selects a key of a ConfigMap or Secret in the same namespace.
type KeySelector struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Key in the object's data. Each field that uses a KeySelector documents
	// its default.
	// +kubebuilder:validation:MinLength=1
	// +optional
	Key string `json:"key,omitempty"`
}

// KeyOr returns the key, or def if it is unset.
func (s KeySelector) KeyOr(def string) string {
	if s.Key == "" {
		return def
	}
	return s.Key
}

// SecretValueFrom selects a Secret key in the same namespace.
type SecretValueFrom struct {
	SecretKeyRef KeySelector `json:"secretKeyRef"`
}

// Assignee is an agent, or a squad whose leader runs.
// +kubebuilder:validation:XValidation:rule="has(self.agent) != has(self.squad)",message="exactly one of agent and squad must be set"
type Assignee struct {
	// Agent is a MulticaAgent or an agent ID.
	// +optional
	Agent *MulticaRef `json:"agent,omitempty"`

	// Squad is a MulticaSquad or a squad ID.
	// +optional
	Squad *MulticaRef `json:"squad,omitempty"`
}

// ConfigMapValueFrom selects a ConfigMap key in the same namespace. It is not
// a Secret, because the value is published in status.
type ConfigMapValueFrom struct {
	ConfigMapKeyRef KeySelector `json:"configMapKeyRef"`
}

// ConditionReady is the condition every kind reports.
const ConditionReady = "Ready"

// Ready condition reasons. *Unavailable reports a referenced object or key
// that does not exist; *Unresolved one that exists but is not populated or
// ready yet; *Conflict an ownership or identity clash. Each is retried.
const (
	// ReasonReady reports the remote object matches the spec.
	ReasonReady = "Ready"
	// ReasonPending reports rendered objects that are not available yet.
	ReasonPending = "Pending"
	// ReasonServerUnavailable reports a serverRef whose MulticaServer does
	// not exist. Deletions leave the remote object in place.
	ReasonServerUnavailable = "ServerUnavailable"
	// ReasonServerUnresolved reports a referenced MulticaServer that is not
	// Ready. Deletions wait for it.
	ReasonServerUnresolved = "ServerUnresolved"
	// ReasonAdminTokenUnavailable reports a missing admin token Secret or key.
	ReasonAdminTokenUnavailable = "AdminTokenUnavailable"
	// ReasonSecretUnavailable reports a missing referenced Secret or key, or
	// a value of the wrong form.
	// Deletions leave the remote object in place.
	ReasonSecretUnavailable = "SecretUnavailable"
	// ReasonWorkspaceUnavailable reports a workspaceRef whose
	// MulticaWorkspace does not exist.
	ReasonWorkspaceUnavailable = "WorkspaceUnavailable"
	// ReasonWorkspaceUnresolved reports a MulticaWorkspace without a
	// workspace ID yet.
	ReasonWorkspaceUnresolved = "WorkspaceUnresolved"
	// ReasonRuntimeIDUnavailable reports a runtimeIDFrom ConfigMap or Secret,
	// or its key, that does not exist yet.
	ReasonRuntimeIDUnavailable = "RuntimeIDUnavailable"
	// ReasonRuntimeNotRegistered reports a MulticaRuntime whose runtime no
	// daemon has registered in the workspace yet.
	ReasonRuntimeNotRegistered = "RuntimeNotRegistered"
	// ReasonAccountUnavailable reports an accountRef whose
	// MulticaServiceAccount does not exist.
	ReasonAccountUnavailable = "AccountUnavailable"
	// ReasonAccountUnresolved reports a MulticaServiceAccount without a user
	// ID or control token yet, or whose control token Secret is gone, as after
	// a foreground cascading delete. Deletions leave the remote object in place.
	ReasonAccountUnresolved = "AccountUnresolved"
	// ReasonInUse reports a change that waits until nothing uses the object:
	// deleting a MulticaServiceAccount that MulticaAgents or MulticaTokens
	// name, an issue status or workflow that issues or projects use,
	// removing a property option that issues use, deleting a runtime that
	// agents are bound to or that still has tasks in flight, or changing
	// access to one that others' agents or runs use or whose work is changing.
	ReasonInUse = "InUse"
	// ReasonProvisioningUnsupported reports an account the operator cannot
	// write to the database: the MulticaServer is external, or its schema is
	// unrecognized.
	ReasonProvisioningUnsupported = "ProvisioningUnsupported"
	// ReasonTokenValueLost reports an owned token Secret deleted out of band.
	// The value cannot be re-fetched; recreate the MulticaToken to rotate.
	ReasonTokenValueLost = "TokenValueLost"
	// ReasonSecretConflict reports a Secret the resource writes that exists
	// and is not owned by it.
	ReasonSecretConflict = "SecretConflict"
	// ReasonConfigMapConflict reports a ConfigMap the resource writes that
	// exists and is not owned by it.
	ReasonConfigMapConflict = "ConfigMapConflict"
	// ReasonConflict reports a remote object this resource did not create
	// with its identity (adoptionPolicy Never), one the admin account cannot
	// access, such as a private project it was removed from, a
	// MulticaMember that declares the same email in the same workspace as an
	// older one, which manages the membership, or a MulticaRuntime that
	// selects the same runtime as an older one.
	ReasonConflict = "Conflict"
	// ReasonNotConverged reports fields the server changed or ignored on
	// update, e.g. trimmed whitespace or a permission only the owner may set.
	ReasonNotConverged = "NotConverged"
	// ReasonInvited reports a MulticaMember whose invitation is pending until
	// the person signs in and accepts it. Ready is True.
	ReasonInvited = "Invited"
	// ReasonInvitationDeclined reports a MulticaMember whose invitation was
	// declined or revoked. It is re-sent once it would have expired, or after
	// a spec change.
	ReasonInvitationDeclined = "InvitationDeclined"
	// ReasonReferenceUnavailable reports a referenced custom resource that
	// does not exist.
	ReasonReferenceUnavailable = "ReferenceUnavailable"
	// ReasonReferenceUnresolved reports a referenced custom resource without
	// a remote ID yet.
	ReasonReferenceUnresolved = "ReferenceUnresolved"
	// ReasonStatusMappingRequired reports a workflow change that would leave
	// issues on statuses it removes; set the MulticaIssueWorkflow's
	// statusMapping to move them.
	ReasonStatusMappingRequired = "StatusMappingRequired"
	// ReasonPausedByServer reports an autopilot the server paused, e.g.
	// because its agent lost its runtime. Resume it in Multica.
	ReasonPausedByServer = "PausedByServer"
	// ReasonServerUnreachable reports a Multica API that cannot be reached,
	// e.g. while the backend rolls out. It is retried every minute.
	ReasonServerUnreachable = "ServerUnreachable"
	// ReasonRejected reports a request the server refused with an HTTP 4xx
	// status, e.g. an invalid field, a missing permission, or a disabled
	// feature. It is retried every minute.
	ReasonRejected = "Rejected"
	// ReasonInvalidSpec reports a spec the remote object's state makes
	// invalid, e.g. sharedWith on a runtime that is Public remotely.
	ReasonInvalidSpec = "InvalidSpec"
	// ReasonRemoteError reports a failed Multica API or Kubernetes call.
	ReasonRemoteError = "RemoteError"
)

// Data keys of operator-owned token Secrets.
const (
	SecretDataToken       = "token"
	SecretDataWorkspaceID = "workspaceID"
)

// DefaultRuntimeIDKey is the runtimeIDFrom key read when key is unset.
const DefaultRuntimeIDKey = "runtimeID"

// AgentIDKey is the agentIDConfigMap key holding the agent ID.
const AgentIDKey = "agentID"

// TokenIDAnnotation records the remote PAT ID on its owned Secret.
const TokenIDAnnotation = "multica-operator.dev/token-id"

// StatusConditions returns the status conditions.
func (o *MulticaServer) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaWorkspace) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaToken) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaAgent) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaServiceAccount) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaProject) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaMember) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaSkill) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaSquad) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaLabel) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaIssueStatus) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaProperty) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaAutopilot) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaIssueWorkflow) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaMCPServer) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaQuickAction) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// StatusConditions returns the status conditions.
func (o *MulticaRuntime) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// RemoteID returns the agent ID.
func (o *MulticaAgent) RemoteID() string { return o.Status.AgentID }

// RemoteID returns the user ID, set once the invitation is accepted.
func (o *MulticaMember) RemoteID() string { return o.Status.UserID }

// RemoteID returns the project ID.
func (o *MulticaProject) RemoteID() string { return o.Status.ProjectID }

// RemoteID returns the skill ID.
func (o *MulticaSkill) RemoteID() string { return o.Status.SkillID }

// RemoteID returns the squad ID.
func (o *MulticaSquad) RemoteID() string { return o.Status.SquadID }

// RemoteID returns the autopilot ID.
func (o *MulticaAutopilot) RemoteID() string { return o.Status.AutopilotID }

// RemoteID returns the quick action ID.
func (o *MulticaQuickAction) RemoteID() string { return o.Status.QuickActionID }

// RemoteID returns the workflow ID.
func (o *MulticaIssueWorkflow) RemoteID() string { return o.Status.WorkflowID }

// RemoteID returns the MCP server ID.
func (o *MulticaMCPServer) RemoteID() string { return o.Status.MCPServerID }

// RemoteID returns the runtime ID.
func (o *MulticaRuntime) RemoteID() string { return o.Status.RuntimeID }

// RemoteID returns the label ID.
func (o *MulticaLabel) RemoteID() string { return o.Status.LabelID }

// RemoteID returns the property ID.
func (o *MulticaProperty) RemoteID() string { return o.Status.PropertyID }

// RemoteID returns the workspace ID.
func (o *MulticaWorkspace) RemoteID() string { return o.Status.WorkspaceID }

// SetRemoteID records the agent ID.
func (o *MulticaAgent) SetRemoteID(id string) { o.Status.AgentID = id }

// SetRemoteID records the project ID.
func (o *MulticaProject) SetRemoteID(id string) { o.Status.ProjectID = id }

// SetRemoteID records the skill ID.
func (o *MulticaSkill) SetRemoteID(id string) { o.Status.SkillID = id }

// SetRemoteID records the squad ID.
func (o *MulticaSquad) SetRemoteID(id string) { o.Status.SquadID = id }

// SetRemoteID records the autopilot ID.
func (o *MulticaAutopilot) SetRemoteID(id string) { o.Status.AutopilotID = id }

// SetRemoteID records the quick action ID.
func (o *MulticaQuickAction) SetRemoteID(id string) { o.Status.QuickActionID = id }

// SetRemoteID records the workflow ID.
func (o *MulticaIssueWorkflow) SetRemoteID(id string) { o.Status.WorkflowID = id }

// SetRemoteID records the MCP server ID.
func (o *MulticaMCPServer) SetRemoteID(id string) { o.Status.MCPServerID = id }

// SetRemoteID records the label ID.
func (o *MulticaLabel) SetRemoteID(id string) { o.Status.LabelID = id }

// SetRemoteID records the property ID.
func (o *MulticaProperty) SetRemoteID(id string) { o.Status.PropertyID = id }

// SetRemoteID records the workspace ID.
func (o *MulticaWorkspace) SetRemoteID(id string) { o.Status.WorkspaceID = id }

// AccountUser returns the MulticaServiceAccount the agent acts as, if any.
func (o *MulticaAgent) AccountUser() *MulticaAccountRef { return o.Spec.AccountRef }

// AccountUser returns the MulticaServiceAccount the token is for, if any.
func (o *MulticaToken) AccountUser() *MulticaAccountRef { return o.Spec.AccountRef }

// AccountUser returns the MulticaServiceAccount the runtime is managed as, if any.
func (o *MulticaRuntime) AccountUser() *MulticaAccountRef { return o.Spec.AccountRef }

// RemoteID returns the status ID.
func (o *MulticaIssueStatus) RemoteID() string { return o.Status.StatusID }

// SetRemoteID records the status ID.
func (o *MulticaIssueStatus) SetRemoteID(id string) { o.Status.StatusID = id }
