package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaQuickActionSpec defines the desired state of a quick action.
// Unset fields are left as they are remotely.
type MulticaQuickActionSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32
	Name string `json:"name"`

	// +kubebuilder:validation:MaxLength=200
	// +optional
	Description string `json:"description,omitempty"`

	// Prompt is posted verbatim as a comment on the issue the action runs
	// on. It may not contain template variables or mention an agent, squad,
	// or person.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=4000
	Prompt string `json:"prompt"`

	// Assignee is called by the comment. Every member must be allowed to run
	// it (permissionMode: PublicTo).
	// +optional
	Assignee *Assignee `json:"assignee,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Archive (default)
	// keeps the comments it posted linked to its name.
	// +kubebuilder:validation:Enum=Orphan;Archive;Delete
	// +kubebuilder:default=Archive
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaQuickActionStatus defines the observed state of a quick action.
type MulticaQuickActionStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	QuickActionID string `json:"quickActionID,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mqa
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="QuickActionID",type=string,JSONPath=`.status.quickActionID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaQuickAction manages a quick action: a preset prompt for an agent or
// squad that members run on an issue.
type MulticaQuickAction struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaQuickActionSpec   `json:"spec,omitempty"`
	Status MulticaQuickActionStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaQuickActionList contains a list of MulticaQuickAction.
type MulticaQuickActionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaQuickAction `json:"items"`
}
