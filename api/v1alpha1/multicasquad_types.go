package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SquadHandoffMode is where a squad member hands work next.
// +kubebuilder:validation:Enum=Leader;Direct
type SquadHandoffMode string

// Squad handoff modes.
const (
	// SquadHandoffModeLeader returns work to the leader after each member.
	SquadHandoffModeLeader SquadHandoffMode = "Leader"
	// SquadHandoffModeDirect lets members hand work to each other.
	SquadHandoffModeDirect SquadHandoffMode = "Direct"
)

// SquadMember is an agent or a person in a squad.
// +kubebuilder:validation:XValidation:rule="has(self.agent) != has(self.user)",message="exactly one of agent and user must be set"
type SquadMember struct {
	// Agent is a MulticaAgent or an agent ID.
	// +optional
	Agent *MulticaRef `json:"agent,omitempty"`

	// User is a MulticaMember or a user ID.
	// +optional
	User *MulticaRef `json:"user,omitempty"`

	// Role describes the member to the leader, e.g. "reviewer".
	// +optional
	Role string `json:"role,omitempty"`
}

// MulticaSquadSpec defines the desired state of a squad. Unset fields are
// left as they are remotely.
type MulticaSquadSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +optional
	Description string `json:"description,omitempty"`

	// Instructions are given to the leader with work for the squad.
	// +optional
	Instructions string `json:"instructions,omitempty"`

	// HandoffMode is Leader (default in Multica) to route work back through
	// the leader, or Direct to let members hand it to each other.
	// +optional
	HandoffMode SquadHandoffMode `json:"handoffMode,omitempty"`

	// Leader is the agent work for the squad goes to, a MulticaAgent or an
	// agent ID. It is always a member, with role "leader" unless members
	// lists it.
	Leader MulticaRef `json:"leader"`

	// Members replaces the squad's members besides the leader. Unset leaves
	// them alone.
	// +listType=atomic
	// +optional
	Members *[]SquadMember `json:"members,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Archive (default)
	// hands the squad's issues and autopilots to its leader; it cannot be
	// restored.
	// +kubebuilder:validation:Enum=Orphan;Archive
	// +kubebuilder:default=Archive
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaSquadStatus defines the observed state of a squad.
type MulticaSquadStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	SquadID string `json:"squadID,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=msquad
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="SquadID",type=string,JSONPath=`.status.squadID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaSquad manages a squad: agents and people that issues can be
// assigned to, coordinated by a leader agent.
type MulticaSquad struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaSquadSpec   `json:"spec,omitempty"`
	Status MulticaSquadStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaSquadList contains a list of MulticaSquad.
type MulticaSquadList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaSquad `json:"items"`
}
