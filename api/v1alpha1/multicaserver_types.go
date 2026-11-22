package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MulticaServerSpec defines a Multica installation: one the operator deploys
// (image, and optionally the web frontend and an embedded PostgreSQL), or an
// external one it connects to.
// +kubebuilder:validation:XValidation:rule="has(self.external) != has(self.image)",message="exactly one of external and image must be set"
// +kubebuilder:validation:XValidation:rule="!has(self.external) || !(has(self.replicas) || has(self.secretRef) || has(self.env) || has(self.resources) || has(self.uploads) || has(self.postgres) || has(self.web) || has(self.adminTokenSecretRef) || has(self.adminTokenSecretTemplate) || has(self.adminAccount) || has(self.publicURL) || has(self.metrics))",message="external servers are not deployed: unset replicas, secretRef, env, resources, uploads, postgres, web, adminTokenSecretRef, adminTokenSecretTemplate, adminAccount, publicURL, and metrics"
// +kubebuilder:validation:XValidation:rule="has(self.external) || has(self.secretRef)",message="secretRef is required with image"
// +kubebuilder:validation:XValidation:rule="!has(self.uploads) || !has(self.replicas) || self.replicas <= 1",message="uploads is a ReadWriteOnce claim; configure S3 instead to run more than one replica"
type MulticaServerSpec struct {
	// External connects to a Multica installation the operator does not run.
	// Its Ready condition reports whether the admin token authenticates.
	// Service accounts cannot be provisioned on it.
	// +optional
	External *MulticaExternalServerSpec `json:"external,omitempty"`

	// Image is the backend image, e.g. ghcr.io/multica-ai/multica-backend:v0.11.1.
	// +kubebuilder:validation:MinLength=1
	// +optional
	Image string `json:"image,omitempty"`

	// Replicas of the backend; defaults to 1, and 0 stops it, leaving the
	// server not Ready. More than one needs S3 instead of uploads, and
	// REDIS_URL so replicas share realtime events.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas *int32 `json:"replicas,omitempty"`

	// SecretRef names a Secret loaded into the backend environment. It must
	// hold JWT_SECRET, plus POSTGRES_PASSWORD when postgres is set, which must
	// be URL-safe. Without postgres, DATABASE_URL comes from this Secret or
	// env. Changes roll the backend within 10 minutes. Required with image.
	// +optional
	SecretRef *LocalObjectReference `json:"secretRef,omitempty"`

	// PublicURL is the origin browsers reach Multica at, e.g.
	// https://multica.example.com, through an Ingress or HTTPRoute you
	// create. It sets the backend's MULTICA_APP_URL and FRONTEND_ORIGIN.
	// Runners typically require https with a publicly trusted certificate.
	// +kubebuilder:validation:Pattern=`^https?://[^\s/?#]+$`
	// +optional
	PublicURL string `json:"publicURL,omitempty"`

	// Env is extra backend environment (e.g. REDIS_URL). Entries override
	// SecretRef keys and those PublicURL sets, and may reference earlier
	// variables as $(VAR). Changes to Secrets referenced with secretKeyRef
	// roll the backend within 10 minutes; ConfigMap and field references are
	// not read by the operator, so DATABASE_URL must not depend on them.
	// +listType=atomic
	// +optional
	Env []corev1.EnvVar `json:"env,omitempty"`

	// +optional
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`

	// Uploads persists /app/data/uploads in a PersistentVolumeClaim. Unset
	// uses an emptyDir, which is only suitable when S3 is configured.
	// +optional
	Uploads *MulticaStorageSpec `json:"uploads,omitempty"`

	// Postgres runs an embedded PostgreSQL. Unset expects DATABASE_URL in
	// the Secret or env.
	// +optional
	Postgres *MulticaPostgresSpec `json:"postgres,omitempty"`

	// Web runs the web frontend, proxying to the backend Service.
	// +optional
	Web *MulticaWebSpec `json:"web,omitempty"`

	// Metrics serves the backend's Prometheus metrics on the "metrics" port
	// of its Service, which has no authentication.
	// +optional
	Metrics *MulticaMetricsSpec `json:"metrics,omitempty"`

	// AdminTokenSecretRef selects the token that resources referencing this
	// server use; defaults to the <name>-admin Secret, and key to "token".
	// If the Secret does not exist, the operator creates its own account and
	// writes the account's token to it. That account owns the workspaces the
	// operator creates.
	// +optional
	AdminTokenSecretRef *KeySelector `json:"adminTokenSecretRef,omitempty"`

	// AdminTokenSecretTemplate is metadata stamped on the admin token Secret
	// the operator creates.
	// +optional
	AdminTokenSecretTemplate *MetadataTemplate `json:"adminTokenSecretTemplate,omitempty"`

	// AdminAccount configures the account the operator creates.
	// +optional
	AdminAccount *MulticaAdminAccountSpec `json:"adminAccount,omitempty"`
}

// MulticaMetricsSpec configures the backend's metrics listener.
type MulticaMetricsSpec struct {
	// +kubebuilder:default=9090
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	// +kubebuilder:validation:XValidation:rule="self != 8080",message="port 8080 serves the API"
	// +optional
	Port int32 `json:"port,omitempty"`
}

// MulticaExternalServerSpec connects to a Multica installation the operator
// does not run.
type MulticaExternalServerSpec struct {
	// URL of the Multica API, e.g. https://api.multica.example.com.
	// +kubebuilder:validation:Pattern=`^https?://[^\s/]+(/.*)?$`
	URL string `json:"url"`

	// AdminTokenSecretRef selects a personal access token, under key "token"
	// by default, that resources referencing this server act with. Its
	// account must be an owner or admin of the workspaces they manage.
	AdminTokenSecretRef KeySelector `json:"adminTokenSecretRef"`
}

// MulticaAdminAccountSpec configures the operator's account. The account
// belongs to the operator: its tokens are revoked whenever the operator
// writes a new admin token Secret.
type MulticaAdminAccountSpec struct {
	// Email of the account; defaults to operator@multica-operator.invalid. It is
	// never sent mail.
	// +optional
	Email string `json:"email,omitempty"`

	// Name of the account; defaults to multica-operator.
	// +optional
	Name string `json:"name,omitempty"`
}

// MulticaStorageSpec configures a PersistentVolumeClaim. It is fixed once the
// claim is created, and claims are not deleted with the MulticaServer.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="storage is fixed at creation"
type MulticaStorageSpec struct {
	// Size of the claim; defaults to 10Gi.
	// +optional
	Size resource.Quantity `json:"size,omitempty"`

	// StorageClassName of the claim. Unset uses the cluster default.
	// +optional
	StorageClassName *string `json:"storageClassName,omitempty"`
}

// MulticaPostgresSpec configures the embedded PostgreSQL.
// +kubebuilder:validation:XValidation:rule="has(self.storage) == has(oldSelf.storage)",message="storage is fixed at creation"
type MulticaPostgresSpec struct {
	// Image of PostgreSQL with pgvector.
	// +kubebuilder:default="pgvector/pgvector:pg17"
	// +optional
	Image string `json:"image,omitempty"`

	// +optional
	Storage MulticaStorageSpec `json:"storage,omitempty"`

	// +optional
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`
}

// MulticaWebSpec configures the web frontend.
type MulticaWebSpec struct {
	// Image is the frontend image, e.g. ghcr.io/multica-ai/multica-web:v0.11.1.
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`

	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas *int32 `json:"replicas,omitempty"`

	// Env is extra frontend environment.
	// +listType=atomic
	// +optional
	Env []corev1.EnvVar `json:"env,omitempty"`

	// +optional
	Resources *corev1.ResourceRequirements `json:"resources,omitempty"`
}

// MulticaServerStatus reports the observed state of the installation.
type MulticaServerStatus struct {
	// ServiceURL is the URL resources referencing this server call: the
	// in-cluster URL of the backend Service, or the external URL. It is set
	// once the server is Ready and kept through later outages and rollouts,
	// until the URL changes.
	// +optional
	ServiceURL string `json:"serviceURL,omitempty"`

	// PublicURL is the URL runners and browsers reach the server at:
	// spec.publicURL, or the external URL; empty when neither is set. It is
	// set and kept like serviceURL.
	// +optional
	PublicURL string `json:"publicURL,omitempty"`

	// AdminTokenSecretRef is the Secret and key holding the admin token.
	// +optional
	AdminTokenSecretRef *KeySelector `json:"adminTokenSecretRef,omitempty"`

	// AdminUserID is the ID of the account the operator created.
	// +optional
	AdminUserID string `json:"adminUserID,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:categories=multica,shortName=msrv
// +kubebuilder:subresource:status
// +kubebuilder:metadata:annotations=helm.sh/resource-policy=keep
// +kubebuilder:printcolumn:name="URL",type=string,JSONPath=`.status.serviceURL`
// +kubebuilder:printcolumn:name="Public URL",type=string,JSONPath=`.status.publicURL`,priority=1
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// MulticaServer deploys a self-hosted Multica installation, or connects to an
// external one.
type MulticaServer struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   MulticaServerSpec   `json:"spec,omitempty"`
	Status MulticaServerStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MulticaServerList contains a list of MulticaServer.
type MulticaServerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []MulticaServer `json:"items"`
}
