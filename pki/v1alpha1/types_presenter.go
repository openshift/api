package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=presenters,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// Presenter observes the certificates a fixed, low-cardinality workload
// presents in TLS handshakes (serving or client): together,
// metadata.namespace and metadata.name identify the workload (for example a
// Deployment, StatefulSet or StaticPod). The presented state is checked
// against the LeafCertificate references in spec, and status reports which
// leaf thumbprints the workload's replicas actually present. Reload
// mechanics (hot reload, static-pod revision rollout, or otherwise) are
// deliberately not modeled: Presenter captures workload identity and
// runtime presented state only. Presenter is part of the read-only,
// live-state pki.openshift.io observation graph: the companion controller
// mutates no Secrets, ConfigMaps or workloads, and spec holds references
// only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type Presenter struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the leaf certificates the
	// workload presents.
	// +required
	Spec PresenterSpec `json:"spec,omitzero"`

	// status reports the runtime presented state observed across the
	// replicas of the workload.
	// When omitted, the workload has not been inspected yet.
	// +optional
	Status PresenterStatus `json:"status,omitempty,omitzero"`
}

// PresenterSpec declares the leaf certificates presented by a workload.
type PresenterSpec struct {
	// leafCertificates lists the canonical LeafCertificate resources
	// presented by this workload in serving or client TLS handshakes.
	// Entries are unique by [namespace, name]; when set, must have at least
	// 1 entry and must not exceed 32 entries.
	// This field is required so the presented state is always fully
	// declared.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +required
	LeafCertificates []PresenterSpecLeafCertificate `json:"leafCertificates,omitempty"`
}

// PresenterSpecLeafCertificate references a canonical LeafCertificate
// presented by a workload.
type PresenterSpecLeafCertificate struct {
	// namespace is the metadata.namespace of the referenced
	// LeafCertificate. It is required (even when equal to this resource's
	// metadata.namespace) because the entries are keyed by
	// [namespace, name].
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="namespace must be a lowercase RFC 1123 subdomain"
	// +required
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the referenced LeafCertificate.
	// This field is required so the observation controller resolves exactly
	// one leaf certificate per entry.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// PresenterStatus is the observed state of a Presenter.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type PresenterStatus struct {
	// leafCertificates reports the runtime presented state observed across
	// the replicas of the workload for each referenced LeafCertificate.
	// Entries are unique by [namespace, name] and correspond to
	// spec.leafCertificates.
	// When set, must not exceed 32 entries.
	// When omitted, no leaf state has been observed yet.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	// +optional
	LeafCertificates []PresenterStatusLeafCertificate `json:"leafCertificates,omitempty"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when all
	// replicas of the workload were successfully inspected at the
	// condition's observedGeneration.
	// Known reasons are "AsExpected", "ObservationFailed" and
	// "InstancesUnavailable".
	// There is no top-level observedGeneration; each condition's
	// observedGeneration reports the generation of the spec most recently
	// processed.
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// PresenterStatusLeafCertificate reports the runtime presented state of one
// referenced LeafCertificate across all replicas of a presenting workload.
type PresenterStatusLeafCertificate struct {
	// namespace is the metadata.namespace of the referenced
	// LeafCertificate, as declared in spec.leafCertificates.
	// This field is required because the entries are keyed by
	// [namespace, name].
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="namespace must be a lowercase RFC 1123 subdomain"
	// +required
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the referenced LeafCertificate, as
	// declared in spec.leafCertificates.
	// This field is required because the entries are keyed by
	// [namespace, name].
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`

	// observedThumbprints is the sorted, deduplicated list of active leaf
	// certificate thumbprints (lowercase hexadecimal SHA-256 digests of the
	// DER-encoded certs[0]) currently presented across all running replicas
	// of the workload. The leaf target is converged only when this list
	// holds exactly one entry equal to it: during a rolling rotation the
	// list holds both the old and new leaf thumbprints, which must not be
	// mistaken for convergence. Entries are unique; list order is not
	// significant.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the presented state of this leaf across the workload's
	// replicas has not been inspected yet.
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MinLength=64
	// +kubebuilder:validation:items:MaxLength=64
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	ObservedThumbprints []string `json:"observedThumbprints,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to this entry's observedThumbprints.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

const (
	// PresenterConditionReady is set by the observation controller when all
	// replicas of the workload are successfully inspected at the condition's
	// observedGeneration.
	PresenterConditionReady = "Ready"

	// PresenterReasonAsExpected means every referenced leaf certificate was
	// inspected across all replicas at the condition's observedGeneration.
	PresenterReasonAsExpected = "AsExpected"

	// PresenterReasonObservationFailed means the runtime presented state of
	// one or more referenced leaf certificates could not be inspected.
	PresenterReasonObservationFailed = "ObservationFailed"

	// PresenterReasonInstancesUnavailable means no replicas of the workload
	// were running to inspect.
	PresenterReasonInstancesUnavailable = "InstancesUnavailable"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// PresenterList is a collection of Presenter resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type PresenterList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of Presenter resources.
	Items []Presenter `json:"items"`
}
