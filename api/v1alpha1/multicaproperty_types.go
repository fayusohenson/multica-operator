package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PropertyType is the value type of a property.
// +kubebuilder:validation:Enum=Text;Number;Select;MultiSelect;Date;Checkbox;URL;Actor;MultiActor;MultiText;MultiURL
type PropertyType string

// Property types with options.
const (
	PropertyTypeSelect      PropertyType = "Select"
	PropertyTypeMultiSelect PropertyType = "MultiSelect"
)

// PropertyOption is a choice of a select property.
type PropertyOption struct {
	// Name identifies the option; renaming one replaces it.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32
	Name string `json:"name"`

	// Color in #rrggbb form.
	// +kubebuilder:validation:Pattern=`^#[0-9a-f]{6}$`
	Color string `json:"color"`
}

// MulticaPropertySpec defines the desired state of a custom issue property.
// Unset fields are left as they are remotely.
// +kubebuilder:validation:XValidation:rule="!has(self.options) || self.type in ['Select', 'MultiSelect']",message="options require type Select or MultiSelect"
type MulticaPropertySpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Name is unique, ignoring case, in the workspace, archived properties
	// included, and identifies the property.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32
	Name string `json:"name"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="type is immutable; recreate the resource"
	Type PropertyType `json:"type"`

	// +kubebuilder:validation:MaxLength=500
	// +optional
	Description string `json:"description,omitempty"`

	// +optional
	Icon string `json:"icon,omitempty"`

	// Options replaces a select property's options. Removing one that
	// issues use is refused.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=200
	// +listType=map
	// +listMapKey=name
	// +optional
	Options []PropertyOption `json:"options,omitempty"`

	// AdoptionPolicy applies when a property with the name exists that this
	// resource did not create.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// keeps the property; Archive hides it and keeps its values.
	// +kubebuilder:validation:Enum=Orphan;Archive
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaPropertyStatus defines the observed state of a property.
type MulticaPropertyStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	PropertyID string `json:"propertyID,omitempty"`

	// Adopted reports a property this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mprop
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="PropertyID",type=string,JSONPath=`.status.propertyID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Type",type=string,JSONPath=`.spec.type`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaProperty manages a custom issue property. A workspace has at most
// 20 active properties.
type MulticaProperty struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaPropertySpec   `json:"spec,omitempty"`
	Status MulticaPropertyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaPropertyList contains a list of MulticaProperty.
type MulticaPropertyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaProperty `json:"items"`
}
