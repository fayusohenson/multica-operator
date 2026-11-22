package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaMemberSpec invites a person to a workspace and keeps their role.
type MulticaMemberSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Email of the person. Immutable.
	// +kubebuilder:validation:MaxLength=254
	// +kubebuilder:validation:Pattern=`^[^@\s]+@[^@\s]+$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="email is immutable; create another MulticaMember"
	Email string `json:"email"`

	// Role in the workspace. Unset invites as Member and then leaves the role
	// alone. A pending invitation keeps the role it was sent with; the role
	// is corrected once the person accepts. A declined or revoked invitation
	// is re-sent once it would have expired, or after a spec change.
	// +optional
	Role MemberRole `json:"role,omitempty"`

	// AdoptionPolicy applies when the person is already a member or has a
	// pending invitation this resource did not send. Never (default) reports
	// Conflict and leaves them alone, so deleting this resource cannot remove
	// a membership it did not create, unless an older MulticaMember handed it
	// over (status.adopted).
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy Delete (default) revokes a pending invitation and
	// removes the membership, so access follows the declared state; Orphan
	// only revokes a pending invitation.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaMemberStatus defines the observed state of a member.
type MulticaMemberStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// InvitationID is the pending invitation, until the person accepts it.
	// +optional
	InvitationID string `json:"invitationID,omitempty"`

	// InvitationExpiresAt is when the invitation expires. A declined or
	// revoked invitation is not re-sent before then.
	// +optional
	InvitationExpiresAt *metav1.Time `json:"invitationExpiresAt,omitempty"`

	// +optional
	MemberID string `json:"memberID,omitempty"`

	// +optional
	UserID string `json:"userID,omitempty"`

	// Adopted is true when the membership or invitation existed before this
	// resource managed it, or an older MulticaMember handed it over.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mmem
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="Email",type=string,JSONPath=`.spec.email`
// +kubebuilder:printcolumn:name="Role",type=string,JSONPath=`.spec.role`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaMember invites a person to a workspace and keeps their role once
// they accept. Multica can only invite, so the person is a member only
// after signing in and accepting.
type MulticaMember struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaMemberSpec   `json:"spec,omitempty"`
	Status MulticaMemberStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaMemberList contains a list of MulticaMember.
type MulticaMemberList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaMember `json:"items"`
}
