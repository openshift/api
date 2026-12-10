package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=nodepresenters,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// NodePresenter observes the certificates presented by per-node workloads,
// covering per-node DaemonSets presenting a shared Secret-backed
// LeafCertificate (for example node-exporter, dns-default, ovnkube-node or
// machine-config-daemon), across the fleet selected by spec.nodeSelector.
// The presented state is aggregated per referenced leaf into O(1) buckets
// keyed by leaf thumbprint, with Nodes that could not be inspected
// quarantined in unobservedNodes. NodePresenter is part of the read-only,
// live-state pki.openshift.io observation graph: the companion controller
// mutates no Secrets, ConfigMaps or workloads, and spec holds references
// only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type NodePresenter struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the presented leaf certificates
	// and the fleet expected to present them.
	// +required
	Spec NodePresenterSpec `json:"spec,omitzero"`

	// status reports the O(1) fleet-aggregated presented state for each
	// referenced leaf certificate.
	// When omitted, the fleet has not been inspected yet.
	// +optional
	Status NodePresenterStatus `json:"status,omitempty,omitzero"`
}

// NodePresenterSpec references the leaf certificates presented on each
// matching Node.
type NodePresenterSpec struct {
	// nodeSelector optionally selects the subset of Nodes expected to run
	// this presenter, following the standard LabelSelector semantics.
	// When omitted, all Nodes in the cluster are expected to present the
	// referenced certificates.
	// +optional
	NodeSelector *metav1.LabelSelector `json:"nodeSelector,omitempty"`

	// leafCertificates lists the canonical LeafCertificate resources
	// presented on each matching Node. Entries are unique by
	// [namespace, name]; when set, must have at least 1 entry and must not
	// exceed 32 entries.
	// This field is required so the presented state is always fully
	// declared.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +required
	LeafCertificates []NodePresenterSpecLeafCertificate `json:"leafCertificates,omitempty"`
}

// NodePresenterSpecLeafCertificate references a canonical LeafCertificate
// presented on each matching Node.
type NodePresenterSpecLeafCertificate struct {
	// namespace is the metadata.namespace of the referenced
	// LeafCertificate.
	// This field is required because NodePresenter is cluster-scoped and has
	// no namespace of its own to default to, and because the entries are
	// keyed by [namespace, name].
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

// NodePresenterStatus is the observed state of a NodePresenter.
// There is intentionally no top-level status timestamp: each entry carries
// its own lastTransitionTime.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type NodePresenterStatus struct {
	// leafCertificates reports the O(1) fleet-aggregated presented state for
	// each referenced LeafCertificate. Entries are unique by
	// [namespace, name] and correspond to spec.leafCertificates.
	// When set, must not exceed 32 entries.
	// When omitted, no leaf state has been observed yet.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	// +optional
	LeafCertificates []NodePresenterStatusLeafCertificate `json:"leafCertificates,omitempty"`

	// unobservedNodes summarizes the matching Nodes whose presented
	// certificate could not be inspected, for example Nodes that are
	// NotReady or unreachable.
	// Rotation orchestration applies its dead-node policy to this bucket.
	// When omitted, no fleet inspection has produced a result yet.
	// +optional
	UnobservedNodes NodePresenterUnobservedNodes `json:"unobservedNodes,omitempty,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when fleet
	// inspection of every referenced leaf certificate completed at the
	// condition's observedGeneration; Nodes that could not be inspected are
	// reported via unobservedNodes and do not by themselves flip Ready to
	// "False".
	// Known reasons are "AsExpected" and "ObservationFailed".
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

// NodePresenterStatusLeafCertificate reports the fleet-aggregated presented
// state of one referenced LeafCertificate across the matching Nodes.
type NodePresenterStatusLeafCertificate struct {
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

	// observedThumbprints aggregates the inspected matching Nodes by the
	// active leaf certificate thumbprint (lowercase hexadecimal SHA-256
	// digest of the DER-encoded certs[0]) they present, one bucket per
	// distinct thumbprint. The leaf target is converged only when this list
	// holds a single bucket for it and unobservedNodes satisfies the
	// rotation policy: a bucket holding the target alongside
	// stale-thumbprint buckets must not be mistaken for convergence.
	// Entries are unique by thumbprint.
	// When set, must have at least 1 entry and must not exceed 8 entries.
	// When omitted, no Node has been inspected for this leaf yet.
	// +listType=map
	// +listMapKey=thumbprint
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +optional
	ObservedThumbprints []NodePresenterObservedThumbprint `json:"observedThumbprints,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to this entry's observedThumbprints.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

// NodePresenterObservedThumbprint summarizes the matching Nodes holding one
// particular presented leaf thumbprint.
type NodePresenterObservedThumbprint struct {
	// thumbprint is the lowercase hexadecimal SHA-256 digest of the
	// DER-encoded certs[0] presented by the summarized Nodes.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// nodeCount is the total number of inspected matching Nodes presenting
	// this thumbprint.
	// This field is required so the bucket is a complete, O(1) summary;
	// sampleNodes alone may be truncated.
	// Must be at least 0.
	// +kubebuilder:validation:Minimum=0
	// +required
	NodeCount int32 `json:"nodeCount,omitempty"`

	// sampleNodes is a bounded sample of metadata.names of Nodes in this
	// bucket, for inspection and debugging; it makes no completeness
	// guarantee.
	// When set, must not exceed 10 entries, and entries must be unique.
	// When omitted, no sample names are included; nodeCount still reflects
	// the entire bucket.
	// Each entry must be between 1 and 253 characters and a lowercase RFC
	// 1123 subdomain: alphanumeric characters, '-' or '.', starting and
	// ending with an alphanumeric character.
	// +listType=set
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=253
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="node name must be a lowercase RFC 1123 subdomain"
	// +optional
	SampleNodes []string `json:"sampleNodes,omitempty"`
}

// NodePresenterUnobservedNodes summarizes the matching Nodes whose presented
// certificate could not be inspected.
type NodePresenterUnobservedNodes struct {
	// nodeCount is the total number of matching Nodes that could not be
	// inspected.
	// This field is required so the bucket is a complete, O(1) summary;
	// sampleNodes alone may be truncated.
	// Must be at least 0.
	// +kubebuilder:validation:Minimum=0
	// +required
	NodeCount int32 `json:"nodeCount,omitempty"`

	// sampleNodes is a bounded sample of metadata.names of Nodes in this
	// bucket, for inspection and debugging; it makes no completeness
	// guarantee.
	// When set, must not exceed 10 entries, and entries must be unique.
	// When omitted, no sample names are included; nodeCount still reflects
	// the entire bucket.
	// Each entry must be between 1 and 253 characters and a lowercase RFC
	// 1123 subdomain: alphanumeric characters, '-' or '.', starting and
	// ending with an alphanumeric character.
	// +listType=set
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=253
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="node name must be a lowercase RFC 1123 subdomain"
	// +optional
	SampleNodes []string `json:"sampleNodes,omitempty"`
}

const (
	// NodePresenterConditionReady is set by the observation controller when
	// fleet inspection of every referenced leaf certificate completes at the
	// condition's observedGeneration.
	NodePresenterConditionReady = "Ready"

	// NodePresenterReasonAsExpected means every referenced leaf certificate
	// was inspected across the matching Nodes at the condition's
	// observedGeneration.
	NodePresenterReasonAsExpected = "AsExpected"

	// NodePresenterReasonObservationFailed means fleet inspection could not
	// be completed, for example because the inspection agent is unavailable.
	NodePresenterReasonObservationFailed = "ObservationFailed"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// NodePresenterList is a collection of NodePresenter resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type NodePresenterList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of NodePresenter resources.
	Items []NodePresenter `json:"items"`
}
