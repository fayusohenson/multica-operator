package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SkillFile is a supporting file of a skill.
type SkillFile struct {
	// Path relative to the skill, e.g. scripts/check.sh. SKILL.md is content.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:XValidation:rule="self.lowerAscii() != 'skill.md'",message="SKILL.md is content"
	Path string `json:"path"`

	Content string `json:"content"`
}

// MulticaSkillSpec defines the desired state of a workspace skill. Unset
// fields are left as they are remotely.
type MulticaSkillSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Name is unique in the workspace and identifies the skill.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +optional
	Description string `json:"description,omitempty"`

	// Content is the SKILL.md body, at most 1 MiB.
	// +optional
	Content string `json:"content,omitempty"`

	// Files replaces the skill's supporting files: at most 512, each at
	// most 1 MiB and 8 MiB together. Unset leaves them alone.
	// +kubebuilder:validation:MaxItems=512
	// +listType=map
	// +listMapKey=path
	// +optional
	Files *[]SkillFile `json:"files,omitempty"`

	// AdoptionPolicy applies when a skill with the name exists that this
	// resource did not create.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Delete (default)
	// removes the skill from the workspace and its agents.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaSkillStatus defines the observed state of a skill.
type MulticaSkillStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	SkillID string `json:"skillID,omitempty"`

	// Adopted reports a skill this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mskill
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="SkillID",type=string,JSONPath=`.status.skillID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaSkill manages a workspace skill that agents can use.
type MulticaSkill struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaSkillSpec   `json:"spec,omitempty"`
	Status MulticaSkillStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaSkillList contains a list of MulticaSkill.
type MulticaSkillList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaSkill `json:"items"`
}
