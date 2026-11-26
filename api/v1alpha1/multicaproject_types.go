package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ProjectStatus is a project's progress.
// +kubebuilder:validation:Enum=Planned;InProgress;Paused;Completed;Cancelled
type ProjectStatus string

// Project statuses.
const (
	ProjectStatusPlanned    ProjectStatus = "Planned"
	ProjectStatusInProgress ProjectStatus = "InProgress"
	ProjectStatusPaused     ProjectStatus = "Paused"
	ProjectStatusCompleted  ProjectStatus = "Completed"
	ProjectStatusCancelled  ProjectStatus = "Cancelled"
)

// ProjectPriority is a project's priority.
// +kubebuilder:validation:Enum=Urgent;High;Medium;Low;None
type ProjectPriority string

// Project priorities.
const (
	ProjectPriorityUrgent ProjectPriority = "Urgent"
	ProjectPriorityHigh   ProjectPriority = "High"
	ProjectPriorityMedium ProjectPriority = "Medium"
	ProjectPriorityLow    ProjectPriority = "Low"
	ProjectPriorityNone   ProjectPriority = "None"
)

// ProjectLeadType is the kind of a project's lead.
// +kubebuilder:validation:Enum=Member;Agent
type ProjectLeadType string

// Project lead types.
const (
	ProjectLeadTypeMember ProjectLeadType = "Member"
	ProjectLeadTypeAgent  ProjectLeadType = "Agent"
)

// ProjectVisibility is who sees a project.
// +kubebuilder:validation:Enum=Workspace;Private
type ProjectVisibility string

// Project visibilities.
const (
	ProjectVisibilityWorkspace ProjectVisibility = "Workspace"
	// ProjectVisibilityPrivate shows the project to its members only, even
	// workspace owners and admins.
	ProjectVisibilityPrivate ProjectVisibility = "Private"
)

// ProjectRepository is a git repository the project's agents work on.
type ProjectRepository struct {
	// URL is an http(s) or SSH git URL.
	// +kubebuilder:validation:Pattern=`^\S+$`
	URL string `json:"url"`

	// Ref is the branch, tag, or commit to check out; unset uses the default
	// branch.
	// +kubebuilder:validation:Pattern=`^\S+$`
	// +optional
	Ref string `json:"ref,omitempty"`

	// +optional
	Label string `json:"label,omitempty"`
}

// ProjectLead is a project's lead: a member (by user ID) or an agent.
type ProjectLead struct {
	Type ProjectLeadType `json:"type"`
	// ID is the user ID of a member, or the agent ID.
	// +kubebuilder:validation:MinLength=1
	ID string `json:"id"`
}

// MulticaProjectSpec defines the desired state of a project. Unset fields
// are left as they are remotely.
// +kubebuilder:validation:XValidation:rule="!has(self.members) || has(self.visibility) && self.visibility == 'Private'",message="members requires visibility: Private"
type MulticaProjectSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// +kubebuilder:validation:MinLength=1
	Title string `json:"title"`

	// Description is given to agents working in the project.
	// +optional
	Description string `json:"description,omitempty"`

	// +optional
	Status ProjectStatus `json:"status,omitempty"`

	// +optional
	Priority ProjectPriority `json:"priority,omitempty"`

	// +optional
	Icon string `json:"icon,omitempty"`

	// +optional
	Lead *ProjectLead `json:"lead,omitempty"`

	// StartDate in YYYY-MM-DD form.
	// +kubebuilder:validation:Format=date
	// +optional
	StartDate string `json:"startDate,omitempty"`

	// DueDate in YYYY-MM-DD form.
	// +kubebuilder:validation:Format=date
	// +optional
	DueDate string `json:"dueDate,omitempty"`

	// WorkflowRef is a MulticaIssueWorkflow or a workflow ID, other than the
	// Default workflow's, that the project's issues follow; issues on
	// statuses it lacks move as its statusMapping says. Unset leaves the
	// workflow alone.
	// +optional
	WorkflowRef *MulticaRef `json:"workflowRef,omitempty"`

	// Visibility Private shows the project to its members only. The
	// operator's account stays a member, so it keeps access.
	// +optional
	Visibility ProjectVisibility `json:"visibility,omitempty"`

	// Members are the members of a Private project, as MulticaMembers or
	// user IDs, besides the operator's account and a member lead. Unset
	// leaves them alone.
	// +listType=atomic
	// +optional
	Members *[]MulticaRef `json:"members,omitempty"`

	// Repositories replaces the project's repository resources; [] removes
	// them. Unset leaves them alone. Order is display order.
	// +listType=map
	// +listMapKey=url
	// +optional
	Repositories *[]ProjectRepository `json:"repositories,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the team's planning when a manifest is removed; Delete removes
	// the project, and its issues remain in the workspace.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaProjectStatus defines the observed state of a project.
type MulticaProjectStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	ProjectID string `json:"projectID,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mproj
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="ProjectID",type=string,JSONPath=`.status.projectID`
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=`.spec.title`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaProject manages a project in a workspace.
type MulticaProject struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaProjectSpec   `json:"spec,omitempty"`
	Status MulticaProjectStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaProjectList contains a list of MulticaProject.
type MulticaProjectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaProject `json:"items"`
}
