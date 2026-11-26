package v1alpha1

import (
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// WorkspaceRepository is a git repository the workspace's agents work on.
type WorkspaceRepository struct {
	// URL is an http(s) or SSH git URL.
	// +kubebuilder:validation:Pattern=`^\S+$`
	URL string `json:"url"`

	// +optional
	Description string `json:"description,omitempty"`
}

// MulticaWorkspaceSpec defines the desired state of a workspace.
// +kubebuilder:validation:XValidation:rule="has(oldSelf.slug) == has(self.slug) && (!has(self.slug) || self.slug == oldSelf.slug)",message="slug is immutable"
type MulticaWorkspaceSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Slug is the URL slug, unique per installation and immutable. Defaults
	// to metadata.name. It identifies the workspace for adoptionPolicy.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]+(-[a-z0-9]+)*$`
	// +optional
	Slug string `json:"slug,omitempty"`

	// IssuePrefix prefixes issue numbers (OPS-1). Changing it renumbers
	// existing issues.
	// +kubebuilder:validation:Pattern=`^[A-Z0-9]{1,10}$`
	// +optional
	IssuePrefix string `json:"issuePrefix,omitempty"`

	// +optional
	Description string `json:"description,omitempty"`

	// Context is given to every agent in the workspace.
	// +optional
	Context string `json:"context,omitempty"`

	// Repositories replaces the workspace's repositories; [] removes them.
	// Unset leaves them alone.
	// +listType=map
	// +listMapKey=url
	// +optional
	Repositories *[]WorkspaceRepository `json:"repositories,omitempty"`

	// Settings sets these keys of the workspace's settings, e.g.
	// github_enabled. Other keys, including ones removed here, are left
	// alone.
	// +optional
	Settings map[string]apiextensionsv1.JSON `json:"settings,omitempty"`

	// AdoptionPolicy applies when a workspace with this slug exists that this
	// resource did not create. Never (default) reports Conflict and leaves it
	// alone, so a reused slug cannot take over, or with deletionPolicy
	// Delete destroy, someone else's workspace.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the data, since Delete removes the workspace and all of its
	// issues, projects, and agents permanently.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaWorkspaceStatus defines the observed state of a workspace.
type MulticaWorkspaceStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// Slug is the effective slug.
	// +optional
	Slug string `json:"slug,omitempty"`

	// Adopted is true when the workspace existed before this resource managed
	// it.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mws
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="WorkspaceID",type=string,JSONPath=`.status.workspaceID`
// +kubebuilder:printcolumn:name="Slug",type=string,JSONPath=`.status.slug`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="has(self.spec.slug) || (size(self.metadata.name) <= 63 && self.metadata.name.matches('^[a-z0-9]+(-[a-z0-9]+)*$'))",message="metadata.name is not a valid slug; set spec.slug"

// MulticaWorkspace manages a workspace, identified by its slug.
type MulticaWorkspace struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaWorkspaceSpec   `json:"spec,omitempty"`
	Status MulticaWorkspaceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaWorkspaceList contains a list of MulticaWorkspace.
type MulticaWorkspaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaWorkspace `json:"items"`
}
