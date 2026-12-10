package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=nodeleafcertificates,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// NodeLeafCertificate observes per-node CSR-backed leaf certificates that are
// unique per Node (for example kubelet serving or client certificates, or
// OVN-Kubernetes IPsec certificates) across the fleet selected by
// spec.nodeSelector. It is cluster-scoped because it models state that
// scales per-node, and it is self-presenting: there is deliberately no
// companion Presenter or NodePresenter resource for it. NodeLeafCertificate
// is part of the read-only, live-state pki.openshift.io observation graph:
// the companion controller mutates no Secrets, ConfigMaps, CSRs or Nodes,
// and spec holds references only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type NodeLeafCertificate struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the signer, the Kubernetes CSR
	// workflow minting the certificates, and the fleet expected to hold them.
	// +required
	Spec NodeLeafCertificateSpec `json:"spec,omitzero"`

	// status reports the O(1) fleet aggregation of observed per-node
	// certificates.
	// When omitted, the fleet has not been inspected yet.
	// +optional
	Status NodeLeafCertificateStatus `json:"status,omitempty,omitzero"`
}

// NodeLeafCertificateSpec references the signer and CSR workflow behind a
// fleet of per-node leaf certificates.
type NodeLeafCertificateSpec struct {
	// signingCertificate references the canonical SigningCertificate that
	// issues these per-node certificates.
	// This field is required so the observation controller can partition the
	// fleet by verification against the signer's live state.
	// +required
	SigningCertificate NodeLeafCertificateSigningCertificate `json:"signingCertificate,omitzero"`

	// csr identifies the Kubernetes CertificateSigningRequest workflow that
	// mints these certificates.
	// This field is required so that fleet inspection attributes certificates
	// to the correct signer workflow.
	// +required
	CSR NodeLeafCertificateCSR `json:"csr,omitzero"`

	// nodeSelector optionally selects the subset of Nodes expected to hold
	// this certificate, following the standard LabelSelector semantics.
	// When omitted, all Nodes in the cluster are expected to hold it.
	// +optional
	NodeSelector *metav1.LabelSelector `json:"nodeSelector,omitempty"`
}

// NodeLeafCertificateSigningCertificate references the SigningCertificate
// issuing a fleet of per-node leaf certificates.
type NodeLeafCertificateSigningCertificate struct {
	// namespace is the metadata.namespace of the SigningCertificate issuing
	// these per-node certificates.
	// This field is required because NodeLeafCertificate is cluster-scoped
	// and has no namespace of its own to default to.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="namespace must be a lowercase RFC 1123 subdomain"
	// +required
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the SigningCertificate issuing these
	// per-node certificates.
	// This field is required so the observation controller resolves exactly
	// one signing parent for the whole fleet.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// NodeLeafCertificateCSR identifies the Kubernetes CSR workflow minting a
// fleet of per-node leaf certificates.
type NodeLeafCertificateCSR struct {
	// signerName is the exact Kubernetes CSR spec.signerName minting these
	// certificates (for example "kubernetes.io/kubelet-serving").
	// This field is required so that fleet inspection attributes
	// certificates to the correct signer workflow.
	// Must be between 1 and 253 characters, a lowercase DNS subdomain, a
	// "/", then a name of alphanumeric characters, '-' and '_' starting and
	// ending with an alphanumeric character or "_".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/[A-Za-z0-9]([-A-Za-z0-9_]*[A-Za-z0-9_])?$')",message="signerName must be a Kubernetes CSR signer name: a lowercase DNS subdomain, a '/', then a name of alphanumeric characters, '-' and '_' starting and ending with an alphanumeric character or '_'"
	// +required
	SignerName string `json:"signerName,omitempty"`
}

// NodeLeafCertificateStatus reports the O(1) fleet aggregation of observed
// per-node certificates, partitioned into three mutually exclusive buckets
// over all Nodes matching spec.nodeSelector.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type NodeLeafCertificateStatus struct {
	// currentSignerNodes summarizes the matching Nodes whose active leaf
	// certificate cryptographically verified against the referenced
	// SigningCertificate's live status.current. The bucket also records the
	// exact signer thumbprint verified against, which prevents stale-status
	// races right after a signer rotation.
	// When omitted, fleet inspection has not produced a result yet.
	// +optional
	CurrentSignerNodes NodeLeafCertificateCurrentSignerNodes `json:"currentSignerNodes,omitempty,omitzero"`

	// nonCurrentSignerNodes summarizes the inspected matching Nodes whose
	// active certificate did not verify against
	// currentSignerNodes.signingCertificateThumbprint, for example Nodes
	// still holding certificates signed by a prior signer mid-rotation.
	// Rotation orchestration fails closed on a non-zero nodeCount during
	// contraction.
	// When omitted, fleet inspection has not produced a result yet.
	// +optional
	NonCurrentSignerNodes NodeLeafCertificateNonCurrentSignerNodes `json:"nonCurrentSignerNodes,omitempty,omitzero"`

	// unobservedNodes summarizes the matching Nodes whose certificate could
	// not be inspected, for example Nodes that are NotReady or unreachable.
	// Rotation orchestration applies its dead-node policy to this bucket.
	// When omitted, fleet inspection has not produced a result yet.
	// +optional
	UnobservedNodes NodeLeafCertificateUnobservedNodes `json:"unobservedNodes,omitempty,omitzero"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to any of the three fleet buckets. This is the only top-level status
	// timestamp in the pki.openshift.io API group.
	// When omitted, no bucket has ever been written.
	// +optional
	LastTransitionTime metav1.Time `json:"lastTransitionTime,omitempty"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller resolved spec.signingCertificate at the
	// condition's observedGeneration and completed fleet inspection;
	// lagging or offline Nodes are reported via nonCurrentSignerNodes and
	// unobservedNodes and do not by themselves flip Ready to "False".
	// Known reasons are "AsExpected", "SigningCertificateNotFound" and
	// "ObservationFailed".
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

// NodeLeafCertificateCurrentSignerNodes summarizes the Nodes whose active
// certificate verified against the live current signer.
type NodeLeafCertificateCurrentSignerNodes struct {
	// signingCertificateThumbprint is the lowercase hexadecimal SHA-256 DER
	// thumbprint of the referenced SigningCertificate's live status.current
	// certificate that the summarized Nodes verified against. Recording the
	// exact verified thumbprint (rather than just a count) prevents
	// stale-status races right after a signer rotation.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	SigningCertificateThumbprint string `json:"signingCertificateThumbprint,omitempty"`

	// nodeCount is the total number of matching Nodes in this bucket.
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

// NodeLeafCertificateNonCurrentSignerNodes summarizes the inspected Nodes
// whose active certificate did not verify against the current signer.
type NodeLeafCertificateNonCurrentSignerNodes struct {
	// nodeCount is the total number of matching Nodes in this bucket.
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

// NodeLeafCertificateUnobservedNodes summarizes the matching Nodes whose
// certificate could not be inspected.
type NodeLeafCertificateUnobservedNodes struct {
	// nodeCount is the total number of matching Nodes in this bucket.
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
	// NodeLeafCertificateConditionReady is set by the observation controller
	// when the referenced SigningCertificate is resolved and fleet inspection
	// completes at the condition's observedGeneration.
	NodeLeafCertificateConditionReady = "Ready"

	// NodeLeafCertificateReasonAsExpected means fleet inspection completed
	// against a resolved signer at the condition's observedGeneration.
	NodeLeafCertificateReasonAsExpected = "AsExpected"

	// NodeLeafCertificateReasonSigningCertificateNotFound means the
	// SigningCertificate referenced by spec.signingCertificate could not be
	// resolved.
	NodeLeafCertificateReasonSigningCertificateNotFound = "SigningCertificateNotFound"

	// NodeLeafCertificateReasonObservationFailed means fleet inspection
	// could not be completed, for example because the inspection agent is
	// unavailable.
	NodeLeafCertificateReasonObservationFailed = "ObservationFailed"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// NodeLeafCertificateList is a collection of NodeLeafCertificate resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type NodeLeafCertificateList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of NodeLeafCertificate resources.
	Items []NodeLeafCertificate `json:"items"`
}
