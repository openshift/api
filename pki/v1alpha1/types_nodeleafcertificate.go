package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=nodeleafcertificates,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/3230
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
	Status NodeLeafCertificateStatus `json:"status,omitzero"`
}

// NodeLeafCertificateSpec references the signer and CSR workflow behind a
// fleet of per-node leaf certificates.
type NodeLeafCertificateSpec struct {
	// signingCertificate references the canonical SigningCertificate that
	// issues these per-node certificates.
	// This field is required.
	// +required
	SigningCertificate NodeLeafCertificateSigningCertificate `json:"signingCertificate,omitzero"`

	// csr identifies the Kubernetes CertificateSigningRequest workflow that
	// mints these certificates.
	// This field is required.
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
	// Must be between 1 and 63 characters and a lowercase RFC 1123 label:
	// lowercase alphanumeric characters or '-', starting with an alphabetic
	// character and ending with an alphanumeric character.
	// This field is required.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z]([-a-z0-9]*[a-z0-9])?$')",message="namespace must be a lowercase RFC 1123 label"
	// +required
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the SigningCertificate issuing these
	// per-node certificates.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// This field is required.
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
	// Must be between 1 and 253 characters, a lowercase DNS subdomain, a
	// "/", then a name of alphanumeric characters, '-' and '_' starting and
	// ending with an alphanumeric character or "_".
	// This field is required.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/[A-Za-z0-9]([-A-Za-z0-9_]*[A-Za-z0-9_])?$')",message="signerName must be a Kubernetes CSR signer name: a lowercase DNS subdomain, a '/', then a name of alphanumeric characters, '-' and '_' starting and ending with an alphanumeric character or '_'"
	// +required
	SignerName string `json:"signerName,omitempty"`
}

// NodeLeafCertificateStatus reports the O(1) fleet aggregation of observed
// per-node certificates over all Nodes matching spec.nodeSelector.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type NodeLeafCertificateStatus struct {
	// signerNodes aggregates the inspected matching Nodes by the signer
	// thumbprint their active leaf certificate cryptographically verifies
	// against, one entry per distinct thumbprint. The fleet is converged on
	// the referenced signer only when signerNodes holds a single entry for
	// that signer's live thumbprint: stale-signer entries during a rotation
	// must not be mistaken for convergence.
	// Entries are unique by signingCertificateThumbprint.
	// When set, must have at least 1 entry and must not exceed 8 entries.
	// When omitted, fleet inspection has not produced a result yet.
	// +listType=map
	// +listMapKey=signingCertificateThumbprint
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +optional
	SignerNodes []NodeLeafCertificateSignerNode `json:"signerNodes,omitempty"`

	// unobservedNodes summarizes the matching Nodes whose certificate could
	// not be inspected, for example Nodes that are NotReady or unreachable.
	// Rotation orchestration applies its dead-node policy to this bucket.
	// When omitted, fleet inspection has not produced a result yet.
	// +optional
	UnobservedNodes NodeLeafCertificateUnobservedNodes `json:"unobservedNodes,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller resolved spec.signingCertificate at the
	// condition's observedGeneration and completed fleet inspection;
	// lagging or offline Nodes are reported via signerNodes and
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

// NodeLeafCertificateSignerNode summarizes the matching Nodes whose active
// leaf certificate verifies against one particular signer thumbprint.
type NodeLeafCertificateSignerNode struct {
	// signingCertificateThumbprint is the lowercase hexadecimal SHA-256 DER
	// thumbprint of the SigningCertificate certificate that the summarized
	// Nodes' active leaf certificates verified against.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// This field is required.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	SigningCertificateThumbprint string `json:"signingCertificateThumbprint,omitempty"`

	// nodeCount is the total number of inspected matching Nodes in this
	// bucket.
	// Must be at least 0.
	// This field is required.
	// +kubebuilder:validation:Minimum=0
	// +required
	NodeCount int32 `json:"nodeCount,omitempty"`
}

// NodeLeafCertificateUnobservedNodes summarizes the matching Nodes whose
// certificate could not be inspected.
type NodeLeafCertificateUnobservedNodes struct {
	// nodeCount is the total number of matching Nodes that could not be
	// inspected.
	// Must be at least 0.
	// This field is required.
	// +kubebuilder:validation:Minimum=0
	// +required
	NodeCount int32 `json:"nodeCount,omitempty"`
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
