package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaTokenSpec defines a personal access token written into a Secret.
// +kubebuilder:validation:XValidation:rule="has(self.serverRef) != has(self.accountRef)",message="exactly one of serverRef and accountRef must be set"
// +kubebuilder:validation:XValidation:rule="!has(self.accountRef) || !has(self.workspaceRef)",message="workspaceRef comes from the account with accountRef"
// +kubebuilder:validation:XValidation:rule="has(oldSelf.expiresInDays) == has(self.expiresInDays) && (!has(self.expiresInDays) || self.expiresInDays == oldSelf.expiresInDays)",message="expiresInDays is immutable; recreate the MulticaToken to rotate"
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) == has(oldSelf.accountRef) && (!has(self.accountRef) || self.accountRef == oldSelf.accountRef)",message="accountRef is immutable; recreate the resource"
// +kubebuilder:validation:XValidation:rule="has(self.serverRef) == has(oldSelf.serverRef) && (!has(self.serverRef) || self.serverRef == oldSelf.serverRef)",message="serverRef is immutable; recreate the resource"
type MulticaTokenSpec struct {
	// ServerRef creates the token for the admin token's account.
	// +optional
	ServerRef *MulticaServerRef `json:"serverRef,omitempty"`

	// AccountRef creates the token for a MulticaServiceAccount in the same
	// namespace. The Secret's workspaceID is the account's workspace.
	// +optional
	AccountRef *MulticaAccountRef `json:"accountRef,omitempty"`

	// WorkspaceRef adds the workspace ID to the Secret under "workspaceID",
	// with serverRef. Tokens are not scoped to a workspace.
	// +optional
	WorkspaceRef *MulticaWorkspaceRef `json:"workspaceRef,omitempty"`

	// Name is the token's display name. Immutable.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="name is immutable; recreate the MulticaToken to rotate"
	Name string `json:"name"`

	// ExpiresInDays is the token lifetime; unset never expires. Expiring
	// tokens are not renewed. Immutable.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=36500
	// +optional
	ExpiresInDays *int32 `json:"expiresInDays,omitempty"`

	// SecretName is the Secret the token is written to under "token". It is
	// owned by this resource.
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	SecretName string `json:"secretName"`

	// SecretTemplate is metadata stamped on the Secret.
	// +optional
	SecretTemplate *SecretTemplate `json:"secretTemplate,omitempty"`

	// DeletionPolicy Delete (default) revokes the token, so a credential
	// never outlives the resource that declared it. Orphan keeps the token
	// valid and its Secret in place, no longer owned.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// SecretTemplate is metadata stamped on a Secret the operator writes, so
// other controllers can act on it, e.g. kubernetes-reflector's
// reflection-allowed to mirror it into other namespaces. Only these keys are
// managed: keys others write are left alone, and a key dropped here is
// removed from the Secret.
type SecretTemplate struct {
	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('multica-operator.dev/'))",message="annotations must not use the multica-operator.dev/ prefix, which the operator reserves"
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// +kubebuilder:validation:XValidation:rule="self.all(k, !k.startsWith('multica-operator.dev/') && k != 'app.kubernetes.io/managed-by')",message="labels must not use the multica-operator.dev/ prefix or app.kubernetes.io/managed-by, which the operator sets"
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
}

// MulticaTokenStatus defines the observed state of a token.
type MulticaTokenStatus struct {
	// +optional
	TokenID string `json:"tokenID,omitempty"`

	// +optional
	ExpiresAt *metav1.Time `json:"expiresAt,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mtok
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="Secret",type=string,JSONPath=`.spec.secretName`
// +kubebuilder:printcolumn:name="TokenID",type=string,JSONPath=`.status.tokenID`
// +kubebuilder:printcolumn:name="Expires",type=date,JSONPath=`.status.expiresAt`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaToken creates a personal access token and stores it in a Secret.
type MulticaToken struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaTokenSpec   `json:"spec,omitempty"`
	Status MulticaTokenStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaTokenList contains a list of MulticaToken.
type MulticaTokenList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaToken `json:"items"`
}
