package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaServiceAccountSpec defines a non-human account that is a member of
// one workspace. Its tokens come from MulticaTokens with accountRef, and
// MulticaAgents with accountRef are created as it.
type MulticaServiceAccountSpec struct {
	// ServerRef names a deployed MulticaServer; accounts are written to its
	// database, so an external one reports ProvisioningUnsupported.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Role in the workspace. The operator owns the account, so it defaults
	// to Member and is kept as declared.
	// +kubebuilder:default=Member
	// +optional
	Role MemberRole `json:"role,omitempty"`

	// DisplayName of the account; defaults to metadata.name.
	// +optional
	DisplayName string `json:"displayName,omitempty"`

	// DeletionPolicy Delete (default) removes the membership and revokes the
	// account's tokens, so a runner identity cannot outlive its resource.
	// Orphan keeps both and revokes only the operator's control token.
	// Deletion waits for the MulticaAgents and MulticaTokens using the
	// account.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaServiceAccountStatus defines the observed state of a service account.
type MulticaServiceAccountStatus struct {
	// +optional
	UserID string `json:"userID,omitempty"`

	// Email is the account's generated address. It is never sent mail.
	// +optional
	Email string `json:"email,omitempty"`

	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// ControlTokenSecretRef is the Secret holding the token the operator acts
	// as the account with, for MulticaAgents with accountRef. It is owned by
	// this resource; do not hand it to runners. If it is deleted, a new token
	// is minted and the old one stays valid until the account is deleted.
	// +optional
	ControlTokenSecretRef *KeySelector `json:"controlTokenSecretRef,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=msa
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="UserID",type=string,JSONPath=`.status.userID`
// +kubebuilder:printcolumn:name="Role",type=string,JSONPath=`.spec.role`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaServiceAccount manages a service account.
type MulticaServiceAccount struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaServiceAccountSpec   `json:"spec,omitempty"`
	Status MulticaServiceAccountStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaServiceAccountList contains a list of MulticaServiceAccount.
type MulticaServiceAccountList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaServiceAccount `json:"items"`
}
