package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// IssueStatusCategory is the lifecycle stage of an issue status.
// +kubebuilder:validation:Enum=Unstarted;Started;Done;Closed
type IssueStatusCategory string

// Issue status categories.
const (
	IssueStatusCategoryUnstarted IssueStatusCategory = "Unstarted"
	IssueStatusCategoryStarted   IssueStatusCategory = "Started"
	IssueStatusCategoryDone      IssueStatusCategory = "Done"
	IssueStatusCategoryClosed    IssueStatusCategory = "Closed"
)

// IssueStatusIcon is the icon of an issue status.
// +kubebuilder:validation:Enum=Dotted;Circle;Half;ThreeQuarters;Check;Slash;Cross
type IssueStatusIcon string

// MulticaIssueStatusSpec defines the desired state of a custom issue status.
// Unset fields are left as they are remotely.
type MulticaIssueStatusSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Key identifies the status, e.g. in workflow steps. It stays taken
	// after the status is archived.
	// +kubebuilder:validation:Pattern=`^[a-z0-9][a-z0-9_]{0,31}$`
	// +kubebuilder:validation:XValidation:rule="!(self in ['backlog', 'todo', 'in_progress', 'in_review', 'blocked', 'done', 'cancelled', 'unstarted', 'started', 'closed', 'completed', 'canceled'])",message="key is reserved for a built-in status or category"
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="key is immutable; recreate the resource"
	Key string `json:"key"`

	// Name is unique, ignoring case, among the workspace's active statuses.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Name string `json:"name"`

	// +kubebuilder:validation:MaxLength=256
	// +optional
	Description string `json:"description,omitempty"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="category is immutable; recreate the resource"
	Category IssueStatusCategory `json:"category"`

	// Color in #rrggbb form.
	// +kubebuilder:validation:Pattern=`^#[0-9a-f]{6}$`
	Color string `json:"color"`

	// +optional
	Icon IssueStatusIcon `json:"icon,omitempty"`

	// AdoptionPolicy applies when a status with the key exists that this
	// resource did not create.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the status; Archive retires it for good once no issue or
	// workflow uses it, reporting InUse until then.
	// +kubebuilder:validation:Enum=Orphan;Archive
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaIssueStatusStatus defines the observed state of an issue status.
type MulticaIssueStatusStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	StatusID string `json:"statusID,omitempty"`

	// Adopted reports a status this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mstatus
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="Key",type=string,JSONPath=`.spec.key`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaIssueStatus manages a custom issue status. New statuses join the
// workspace's Default workflow.
type MulticaIssueStatus struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaIssueStatusSpec   `json:"spec,omitempty"`
	Status MulticaIssueStatusStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaIssueStatusList contains a list of MulticaIssueStatus.
type MulticaIssueStatusList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaIssueStatus `json:"items"`
}
