package v1alpha1

import (
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaMCPServerSpec defines the desired state of a workspace MCP server.
// Multica never returns its config, so config edits made in Multica are not
// corrected.
// +kubebuilder:validation:XValidation:rule="has(self.config) != has(self.configFrom)",message="exactly one of config and configFrom must be set"
type MulticaMCPServerSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// Name is unique in the workspace and identifies the server. Agents
	// mount it under this name, after their own servers of the same name.
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_-]+$`
	Name string `json:"name"`

	// Config is the server's entry under mcpServers, e.g.
	// {"command": "npx", "args": ["-y", "some-mcp"]}.
	// +kubebuilder:validation:Type=object
	// +kubebuilder:validation:MinProperties=1
	// +kubebuilder:pruning:PreserveUnknownFields
	// +optional
	Config *apiextensionsv1.JSON `json:"config,omitempty"`

	// ConfigFrom reads the entry from a Secret key (default "config"), for a
	// config that holds credentials. Secret changes apply within 10 minutes.
	// +optional
	ConfigFrom *SecretValueFrom `json:"configFrom,omitempty"`

	// AdoptionPolicy applies when a server with the name exists that this
	// resource did not create. Adopting replaces its config.
	// +kubebuilder:default=Never
	// +optional
	AdoptionPolicy AdoptionPolicy `json:"adoptionPolicy,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Delete (default)
	// removes the server from the workspace and its agents.
	// +kubebuilder:validation:Enum=Orphan;Delete
	// +kubebuilder:default=Delete
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaMCPServerStatus defines the observed state of a workspace MCP
// server.
type MulticaMCPServerStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	MCPServerID string `json:"mcpServerID,omitempty"`

	// ConfigHash identifies the config last written.
	// +optional
	ConfigHash string `json:"configHash,omitempty"`

	// Adopted reports a server this resource did not create.
	// +optional
	Adopted bool `json:"adopted,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mmcp
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="MCPServerID",type=string,JSONPath=`.status.mcpServerID`
// +kubebuilder:printcolumn:name="Name",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaMCPServer manages a workspace MCP server, which agents use once
// attached with mcpServerRefs.
type MulticaMCPServer struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaMCPServerSpec   `json:"spec,omitempty"`
	Status MulticaMCPServerStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaMCPServerList contains a list of MulticaMCPServer.
type MulticaMCPServerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaMCPServer `json:"items"`
}
