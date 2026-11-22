package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WorkflowHandlerType is who a workflow step hands its issues to.
// +kubebuilder:validation:Enum=None;Agent;Squad;Member;ProjectLead
type WorkflowHandlerType string

// Workflow handler types.
const (
	WorkflowHandlerNone        WorkflowHandlerType = "None"
	WorkflowHandlerAgent       WorkflowHandlerType = "Agent"
	WorkflowHandlerSquad       WorkflowHandlerType = "Squad"
	WorkflowHandlerMember      WorkflowHandlerType = "Member"
	WorkflowHandlerProjectLead WorkflowHandlerType = "ProjectLead"
)

// WorkflowHandler receives the issues entering a step.
// +kubebuilder:validation:XValidation:rule="(self.type in ['Agent', 'Squad', 'Member']) == (has(self.name) || has(self.id))",message="name or id is required for, and only for, Agent, Squad, and Member"
// +kubebuilder:validation:XValidation:rule="!(has(self.name) && has(self.id))",message="set at most one of name and id"
type WorkflowHandler struct {
	Type WorkflowHandlerType `json:"type"`

	// Name is a MulticaAgent, MulticaSquad, or MulticaMember, as type says.
	// +kubebuilder:validation:MinLength=1
	// +optional
	Name string `json:"name,omitempty"`

	// ID is an agent, squad, or user ID.
	// +kubebuilder:validation:MinLength=1
	// +optional
	ID string `json:"id,omitempty"`
}

// WorkflowStep is a status of the workflow and its handoff.
type WorkflowStep struct {
	// Status is the key of a built-in status or a MulticaIssueStatus.
	// +kubebuilder:validation:MinLength=1
	Status string `json:"status"`

	// Handler receives issues entering the status; unset hands them to no
	// one. Backlog, done, and cancelled have none.
	// +optional
	Handler *WorkflowHandler `json:"handler,omitempty"`

	// Instructions are given to the handler.
	// +kubebuilder:validation:MaxLength=8000
	// +optional
	Instructions string `json:"instructions,omitempty"`

	// Next is the status the handler moves issues to when done.
	// +optional
	Next string `json:"next,omitempty"`

	// Back is the status the handler moves issues to when sending them back.
	// +optional
	Back string `json:"back,omitempty"`
}

// MulticaIssueWorkflowSpec defines the desired state of an issue workflow.
// Unset fields are left as they are remotely.
type MulticaIssueWorkflowSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Name is unique, ignoring case, in the workspace and identifies the
	// workflow.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.lowerAscii() != 'default'",message="the Default workflow is not managed"
	Name string `json:"name"`

	// +kubebuilder:validation:MaxLength=256
	// +optional
	Description string `json:"description,omitempty"`

	// Steps replaces the workflow's steps, in board order. Todo, done, and
	// cancelled are added when missing; backlog and todo come first, and
	// blocked, done, and cancelled last.
	// +kubebuilder:validation:MaxItems=50
	// +listType=map
	// +listMapKey=status
	// +optional
	Steps *[]WorkflowStep `json:"steps,omitempty"`

	// StatusMapping moves issues off a status this workflow drops, or lacks
	// when a MulticaProject switches to it, keyed by that status. Without
	// it, such changes report StatusMappingRequired.
	// +optional
	StatusMapping map[string]string `json:"statusMapping,omitempty"`

	// AdoptionPolicy applies when a workflow with the name exists that this
	// resource did not create.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the workflow; Delete removes it once no project uses it,
	// reporting InUse until then.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaIssueWorkflowStatus defines the observed state of a workflow.
type MulticaIssueWorkflowStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	WorkflowID string `json:"workflowID,omitempty"`

	// Adopted reports a workflow this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mflow
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="WorkflowID",type=string,JSONPath=`.status.workflowID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaIssueWorkflow manages an issue workflow: the statuses of the
// issues of the projects using it, and who each status hands them to.
type MulticaIssueWorkflow struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaIssueWorkflowSpec   `json:"spec,omitempty"`
	Status MulticaIssueWorkflowStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaIssueWorkflowList contains a list of MulticaIssueWorkflow.
type MulticaIssueWorkflowList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaIssueWorkflow `json:"items"`
}
