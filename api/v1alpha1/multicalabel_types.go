package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LabelResourceType is what a label applies to.
// +kubebuilder:validation:Enum=Issue;Agent;Skill
type LabelResourceType string

// Label resource types.
const (
	LabelResourceTypeIssue LabelResourceType = "Issue"
	LabelResourceTypeAgent LabelResourceType = "Agent"
	LabelResourceTypeSkill LabelResourceType = "Skill"
)

// MulticaLabelSpec defines the desired state of a label. Unset fields are
// left as they are remotely.
type MulticaLabelSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// +kubebuilder:default=Issue
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="resourceType is immutable; recreate the resource"
	// +optional
	ResourceType LabelResourceType `json:"resourceType,omitempty"`

	// Name is unique, ignoring case, among the workspace's labels of the
	// resource type, and identifies the label.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32
	Name string `json:"name"`

	// +optional
	Description string `json:"description,omitempty"`

	// Color in #rrggbb form.
	// +kubebuilder:validation:Pattern=`^#[0-9a-f]{6}$`
	Color string `json:"color"`

	// AdoptionPolicy applies when a label with the name exists that this
	// resource did not create.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the label where it is used; Delete removes it everywhere.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaLabelStatus defines the observed state of a label.
type MulticaLabelStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	LabelID string `json:"labelID,omitempty"`

	// Adopted reports a label this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mlabel
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="LabelID",type=string,JSONPath=`.status.labelID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaLabel manages a label for issues, agents, or skills.
type MulticaLabel struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaLabelSpec   `json:"spec,omitempty"`
	Status MulticaLabelStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaLabelList contains a list of MulticaLabel.
type MulticaLabelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaLabel `json:"items"`
}
