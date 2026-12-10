package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=nodeverifiers,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// NodeVerifier observes the trust state of per-node verifying workloads,
// covering both host daemons (for example kubelet, cri-o, or host IPsec)
// and per-node DaemonSets (for example ovnkube-node or
// machine-config-daemon), across the fleet selected by spec.nodeSelector.
// The trust state is aggregated per referenced bundle into O(1) buckets
// keyed by bundle thumbprint, with Nodes that could not be inspected
// quarantined in unobservedNodes. NodeVerifier is part of the read-only,
// live-state pki.openshift.io observation graph: the companion controller
// mutates no Secrets, ConfigMaps or workloads, and spec holds references
// only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type NodeVerifier struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the per-node trust bundles and
	// the fleet expected to hold them.
	// +required
	Spec NodeVerifierSpec `json:"spec,omitzero"`

	// status reports the O(1) fleet-aggregated trust state for each
	// referenced bundle.
	// When omitted, the fleet has not been inspected yet.
	// +optional
	Status NodeVerifierStatus `json:"status,omitempty,omitzero"`
}

// NodeVerifierSpec references the CA bundles verified on each matching Node.
type NodeVerifierSpec struct {
	// nodeSelector optionally selects the subset of Nodes expected to hold
	// these trust bundles, following the standard LabelSelector semantics.
	// When omitted, all Nodes in the cluster are expected to hold them.
	// +optional
	NodeSelector *metav1.LabelSelector `json:"nodeSelector,omitempty"`

	// caBundles lists the canonical CABundle resources verified on each
	// matching Node. Only X.509 CA bundle verification is modeled on this
	// kind. References must target canonical source or aggregator resources.
	// Entries are unique by [namespace, name]; when set, must have at least
	// 1 entry and must not exceed 32 entries.
	// This field is required so the per-node verification workload is always
	// fully declared.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +required
	CABundles []NodeVerifierSpecCABundle `json:"caBundles,omitempty"`
}

// NodeVerifierSpecCABundle references a canonical CABundle verified on each
// matching Node.
type NodeVerifierSpecCABundle struct {
	// namespace is the metadata.namespace of the referenced CABundle.
	// This field is required because NodeVerifier is cluster-scoped and has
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

	// name is the metadata.name of the referenced CABundle.
	// This field is required so the observation controller resolves exactly
	// one bundle per entry.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// NodeVerifierStatus is the observed state of a NodeVerifier.
// There is intentionally no top-level status timestamp: each entry carries
// its own lastTransitionTime.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type NodeVerifierStatus struct {
	// caBundles reports the O(1) fleet-aggregated trust state for each
	// referenced CABundle. Entries are unique by [namespace, name] and
	// correspond to spec.caBundles.
	// When set, must not exceed 32 entries.
	// When omitted, no bundle state has been observed yet.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	// +optional
	CABundles []NodeVerifierStatusCABundle `json:"caBundles,omitempty"`

	// unobservedNodes summarizes the matching Nodes whose trust state could
	// not be inspected, for example Nodes that are NotReady or unreachable.
	// Rotation orchestration applies its dead-node policy to this bucket.
	// When omitted, no fleet inspection has produced a result yet.
	// +optional
	UnobservedNodes NodeVerifierUnobservedNodes `json:"unobservedNodes,omitempty,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when fleet
	// inspection of every referenced bundle completed at the condition's
	// observedGeneration; Nodes that could not be inspected are reported via
	// unobservedNodes and do not by themselves flip Ready to "False".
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

// NodeVerifierStatusCABundle reports the fleet-aggregated trust state of one
// referenced CABundle across the matching Nodes.
type NodeVerifierStatusCABundle struct {
	// namespace is the metadata.namespace of the referenced CABundle, as
	// declared in spec.caBundles.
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

	// name is the metadata.name of the referenced CABundle, as declared in
	// spec.caBundles.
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
	// canonical CABundle thumbprint they hold, one bucket per distinct
	// thumbprint. The bundle target is converged only when this list holds a
	// single bucket for it and unobservedNodes satisfies the rotation
	// policy: a bucket holding the target alongside stale-thumbprint
	// buckets must not be mistaken for convergence. Entries are unique by
	// thumbprint.
	// When set, must have at least 1 entry and must not exceed 8 entries.
	// When omitted, no Node has been inspected for this bundle yet.
	// +listType=map
	// +listMapKey=thumbprint
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +optional
	ObservedThumbprints []NodeVerifierObservedThumbprint `json:"observedThumbprints,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to this entry's observedThumbprints.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

// NodeVerifierObservedThumbprint summarizes the matching Nodes holding one
// particular bundle thumbprint.
type NodeVerifierObservedThumbprint struct {
	// thumbprint is the lowercase hexadecimal SHA-256 canonical digest of
	// the CABundle held by the summarized Nodes.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// nodeCount is the total number of inspected matching Nodes holding this
	// thumbprint.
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

// NodeVerifierUnobservedNodes summarizes the matching Nodes whose trust
// state could not be inspected.
type NodeVerifierUnobservedNodes struct {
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
	// NodeVerifierConditionReady is set by the observation controller when
	// fleet inspection of every referenced bundle completes at the
	// condition's observedGeneration.
	NodeVerifierConditionReady = "Ready"

	// NodeVerifierReasonAsExpected means every referenced bundle was
	// inspected across the matching Nodes at the condition's
	// observedGeneration.
	NodeVerifierReasonAsExpected = "AsExpected"

	// NodeVerifierReasonObservationFailed means fleet inspection could not be
	// completed, for example because the inspection agent is unavailable.
	NodeVerifierReasonObservationFailed = "ObservationFailed"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// NodeVerifierList is a collection of NodeVerifier resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type NodeVerifierList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of NodeVerifier resources.
	Items []NodeVerifier `json:"items"`
}
