package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RuntimeVisibility controls who may bind agents to a runtime.
// +kubebuilder:validation:Enum=Private;Public
type RuntimeVisibility string

// Runtime visibilities.
const (
	// RuntimeVisibilityPrivate lets the owner and sharedWith use the runtime.
	RuntimeVisibilityPrivate RuntimeVisibility = "Private"
	// RuntimeVisibilityPublic lets every workspace member use the runtime.
	RuntimeVisibilityPublic RuntimeVisibility = "Public"
)

// RuntimeMatch selects the built-in runtime a daemon registered for a
// provider, not an instance of a custom runtime profile.
type RuntimeMatch struct {
	// DaemonID is the ID the daemon or cloud bridge registers with.
	// +kubebuilder:validation:MinLength=1
	DaemonID string `json:"daemonID"`

	// Provider is the runtime's coding tool, e.g. claude or codex.
	// +kubebuilder:validation:MinLength=1
	Provider string `json:"provider"`
}

// MulticaRuntimeSpec selects a runtime its daemon registered and the
// settings to keep on it. Unset fields are left as they are remotely.
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) != has(self.serverRef)",message="exactly one of accountRef and serverRef must be set"
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) != has(self.workspaceRef)",message="workspaceRef is required with serverRef and comes from the account with accountRef"
// +kubebuilder:validation:XValidation:rule="[has(self.runtimeID), has(self.runtimeIDFrom), has(self.match)].exists_one(x, x)",message="exactly one of runtimeID, runtimeIDFrom, and match must be set"
// +kubebuilder:validation:XValidation:rule="!(has(self.visibility) && self.visibility == 'Public' && has(self.sharedWith) && size(self.sharedWith) > 0)",message="sharedWith requires visibility Private"
// +kubebuilder:validation:XValidation:rule="has(self.accountRef) == has(oldSelf.accountRef) && (!has(self.accountRef) || self.accountRef == oldSelf.accountRef)",message="accountRef is immutable; recreate the resource"
// +kubebuilder:validation:XValidation:rule="has(self.serverRef) == has(oldSelf.serverRef) && (!has(self.serverRef) || self.serverRef == oldSelf.serverRef)",message="serverRef is immutable; recreate the resource"
// +kubebuilder:validation:XValidation:rule="has(self.workspaceRef) == has(oldSelf.workspaceRef) && (!has(self.workspaceRef) || self.workspaceRef == oldSelf.workspaceRef)",message="workspaceRef is immutable; recreate the resource"
type MulticaRuntimeSpec struct {
	// AccountRef manages the runtime as a MulticaServiceAccount in the same
	// namespace, in its workspace. Only the runtime's owner may set its
	// visibility and sharedWith, so use the account its runner registers as.
	// +optional
	AccountRef *MulticaAccountRef `json:"accountRef,omitempty"`

	// ServerRef manages the runtime as the admin token's account.
	// +optional
	ServerRef *MulticaServerRef `json:"serverRef,omitempty"`

	// +optional
	WorkspaceRef *MulticaWorkspaceRef `json:"workspaceRef,omitempty"`

	// RuntimeID is a literal runtime ID.
	// +kubebuilder:validation:MinLength=1
	// +optional
	RuntimeID string `json:"runtimeID,omitempty"`

	// RuntimeIDFrom reads the runtime ID from a ConfigMap key in the same
	// namespace. The key defaults to "runtimeID".
	// +optional
	RuntimeIDFrom *ConfigMapValueFrom `json:"runtimeIDFrom,omitempty"`

	// Match selects the runtime by the daemon ID and provider it registered
	// with, following it when the daemon registers it again under a new ID.
	// +optional
	Match *RuntimeMatch `json:"match,omitempty"`

	// CustomName is shown instead of the registered name. Unset leaves it
	// alone; "" clears it.
	// +kubebuilder:validation:MaxLength=100
	// +optional
	CustomName *string `json:"customName,omitempty"`

	// Visibility Private lets only the owner and sharedWith bind agents to
	// the runtime; Public lets the whole workspace. Restricting it while
	// others' agents or runs use the runtime reports InUse until they move
	// or the change is confirmed in Multica.
	// +optional
	Visibility RuntimeVisibility `json:"visibility,omitempty"`

	// SharedWith are the people a Private runtime is shared with, as
	// MulticaMembers or user IDs, besides its owner. Unset leaves them
	// alone; [] removes them. With visibility unset, a runtime that is
	// Public remotely reports InvalidSpec.
	// +listType=atomic
	// +optional
	SharedWith *[]MulticaRef `json:"sharedWith,omitempty"`

	// MaxConcurrentTasks caps runs at once across the runtime's agents.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=50
	// +optional
	MaxConcurrentTasks *int32 `json:"maxConcurrentTasks,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Orphan (default)
	// leaves the runtime to its daemon; Delete removes it once no agent is
	// bound to it, reporting InUse until then. A running daemon registers
	// it again. A runtime Multica refuses to delete, such as a runtime
	// profile instance, one a connection manages, or another member's
	// runtime when the account is not a workspace owner or admin, is left in
	// place with a Warning Event.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Orphan
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaRuntimeStatus defines the observed state of a runtime.
type MulticaRuntimeStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	RuntimeID string `json:"runtimeID,omitempty"`

	// +optional
	DaemonID string `json:"daemonID,omitempty"`

	// +optional
	Provider string `json:"provider,omitempty"`

	// Name is the name the runtime registered with.
	// +optional
	Name string `json:"name,omitempty"`

	// Online reports the runtime's daemon as connected, as of the last
	// reconcile.
	// +optional
	Online bool `json:"online,omitempty"`

	// +optional
	LastSeenAt *metav1.Time `json:"lastSeenAt,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mrt
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="RuntimeID",type=string,JSONPath=`.status.runtimeID`
// +kubebuilder:printcolumn:name="Provider",type=string,JSONPath=`.status.provider`
// +kubebuilder:printcolumn:name="Online",type=boolean,JSONPath=`.status.online`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaRuntime binds to a runtime that a daemon or cloud bridge
// registered, and manages its settings. It never creates a runtime.
type MulticaRuntime struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaRuntimeSpec   `json:"spec,omitempty"`
	Status MulticaRuntimeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaRuntimeList contains a list of MulticaRuntime.
type MulticaRuntimeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaRuntime `json:"items"`
}
