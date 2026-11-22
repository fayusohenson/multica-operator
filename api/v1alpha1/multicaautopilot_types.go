package v1alpha1

import (
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AutopilotExecutionMode is what an autopilot run does.
// +kubebuilder:validation:Enum=CreateIssue;RunOnly
type AutopilotExecutionMode string

// Autopilot execution modes.
const (
	AutopilotExecutionModeCreateIssue AutopilotExecutionMode = "CreateIssue"
	AutopilotExecutionModeRunOnly     AutopilotExecutionMode = "RunOnly"
)

// WebhookProvider is the sender of a webhook trigger's events.
// +kubebuilder:validation:Enum=Generic;GitHub
type WebhookProvider string

// Webhook providers.
const (
	WebhookProviderGeneric WebhookProvider = "Generic"
	WebhookProviderGitHub  WebhookProvider = "GitHub"
)

// AutopilotAssignee is the agent or squad an autopilot runs.
// +kubebuilder:validation:XValidation:rule="has(self.agent) != has(self.squad)",message="exactly one of agent and squad must be set"
type AutopilotAssignee struct {
	// Agent is a MulticaAgent or an agent ID.
	// +optional
	Agent *MulticaRef `json:"agent,omitempty"`

	// Squad is a MulticaSquad or a squad ID; its leader runs.
	// +optional
	Squad *MulticaRef `json:"squad,omitempty"`
}

// AutopilotTrigger starts an autopilot on a schedule or webhook.
// +kubebuilder:validation:XValidation:rule="has(self.schedule) != has(self.webhook)",message="exactly one of schedule and webhook must be set"
type AutopilotTrigger struct {
	// Name identifies the trigger, as its label.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// +kubebuilder:default=true
	// +optional
	Enabled *bool `json:"enabled,omitempty"`

	// +optional
	Schedule *ScheduleTrigger `json:"schedule,omitempty"`

	// +optional
	Webhook *WebhookTrigger `json:"webhook,omitempty"`
}

// ScheduleTrigger runs on a cron schedule.
type ScheduleTrigger struct {
	// Cron is a 5-field cron expression, e.g. "0 9 * * 1-5".
	// +kubebuilder:validation:MinLength=1
	Cron string `json:"cron"`

	// Timezone is an IANA name; defaults to UTC.
	// +optional
	Timezone string `json:"timezone,omitempty"`
}

// WebhookTrigger runs when its URL receives an event.
type WebhookTrigger struct {
	// +kubebuilder:default=Generic
	// +optional
	Provider WebhookProvider `json:"provider,omitempty"`

	// SecretName is a Secret the operator writes the webhook's url, path,
	// and token to.
	// +kubebuilder:validation:MinLength=1
	SecretName string `json:"secretName"`

	// SecretTemplate is metadata stamped on the Secret.
	// +optional
	SecretTemplate *MetadataTemplate `json:"secretTemplate,omitempty"`

	// SigningSecretRef selects a secret, under key "signingSecret" by
	// default and at least 16 characters, that deliveries must be signed
	// with. Unset leaves it alone.
	// +optional
	SigningSecretRef *KeySelector `json:"signingSecretRef,omitempty"`

	// EventFilters limits the events that run the autopilot; unset runs on
	// every event.
	// +listType=atomic
	// +optional
	EventFilters []WebhookEventFilter `json:"eventFilters,omitempty"`
}

// WebhookEventFilter matches events by name, action, and payload.
type WebhookEventFilter struct {
	// Event name, e.g. pull_request.
	// +kubebuilder:validation:MinLength=1
	Event string `json:"event"`

	// +listType=atomic
	// +optional
	Actions []string `json:"actions,omitempty"`

	// +kubebuilder:validation:MaxItems=20
	// +listType=atomic
	// +optional
	Conditions []WebhookCondition `json:"conditions,omitempty"`
}

// WebhookCondition tests a payload field.
type WebhookCondition struct {
	// Path is a dot-separated walk through the payload; numeric segments
	// index arrays and "*" matches any element.
	// +kubebuilder:validation:MinLength=1
	Path string `json:"path"`

	// +kubebuilder:validation:Enum=Equals;NotEquals;Contains;In;Exists
	Op string `json:"op"`

	// +optional
	Value *apiextensionsv1.JSON `json:"value,omitempty"`

	// +listType=atomic
	// +optional
	Values []apiextensionsv1.JSON `json:"values,omitempty"`

	// +optional
	IgnoreCase bool `json:"ignoreCase,omitempty"`
}

// MulticaAutopilotSpec defines the desired state of an autopilot. Unset
// fields are left as they are remotely.
type MulticaAutopilotSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable; recreate the resource"
	ServerRef MulticaServerRef `json:"serverRef"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="workspaceRef is immutable; recreate the resource"
	WorkspaceRef MulticaWorkspaceRef `json:"workspaceRef"`

	// +kubebuilder:validation:MinLength=1
	Title string `json:"title"`

	// Description is the prompt each run gets.
	// +optional
	Description string `json:"description,omitempty"`

	// Assignee runs the autopilot. An agent needs a runtime.
	Assignee AutopilotAssignee `json:"assignee"`

	// ExecutionMode CreateIssue (default) files an issue per run; RunOnly
	// runs without one.
	// +kubebuilder:default=CreateIssue
	// +optional
	ExecutionMode AutopilotExecutionMode `json:"executionMode,omitempty"`

	// Project is a MulticaProject or a project ID that created issues go to.
	// +optional
	Project *MulticaRef `json:"project,omitempty"`

	// IssueTitleTemplate titles created issues and may use Multica's date
	// variable. Defaults to the title.
	// +optional
	IssueTitleTemplate string `json:"issueTitleTemplate,omitempty"`

	// Subscribers replaces the people notified of created issues, each a
	// MulticaMember or a user ID. Unset leaves them alone.
	// +listType=atomic
	// +optional
	Subscribers *[]MulticaRef `json:"subscribers,omitempty"`

	// Paused stops the triggers.
	// +optional
	Paused bool `json:"paused,omitempty"`

	// Triggers replaces the autopilot's triggers. Unset leaves them alone.
	// +kubebuilder:validation:MaxItems=20
	// +listType=map
	// +listMapKey=name
	// +optional
	Triggers *[]AutopilotTrigger `json:"triggers,omitempty"`

	// DeletionPolicy applies when this resource is deleted. Archive (default)
	// stops the autopilot and keeps its runs.
	// +kubebuilder:validation:Enum=Orphan;Archive
	// +kubebuilder:default=Archive
	// +optional
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
}

// MulticaAutopilotStatus defines the observed state of an autopilot.
type MulticaAutopilotStatus struct {
	// +optional
	WorkspaceID string `json:"workspaceID,omitempty"`

	// +optional
	AutopilotID string `json:"autopilotID,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=mauto
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="AutopilotID",type=string,JSONPath=`.status.autopilotID`
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=`.spec.title`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaAutopilot manages an autopilot: recurring work an agent or squad
// runs on a schedule or webhook.
type MulticaAutopilot struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaAutopilotSpec   `json:"spec,omitempty"`
	Status MulticaAutopilotStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaAutopilotList contains a list of MulticaAutopilot.
type MulticaAutopilotList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaAutopilot `json:"items"`
}
