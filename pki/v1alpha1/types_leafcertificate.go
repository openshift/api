package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=leafcertificates,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/3230
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// LeafCertificate observes a live leaf (end-entity) certificate held in a
// canonical Secret in its namespace, and reports the signer it was issued
// by. LeafCertificate is part of the read-only, live-state
// pki.openshift.io observation graph: the companion controller mutates no
// Secrets, ConfigMaps or workloads, and spec holds references only.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type LeafCertificate struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the observed leaf certificate
	// and the signer that issues it.
	// +required
	Spec LeafCertificateSpec `json:"spec,omitzero"`

	// status reports the live leaf certificate and its trust relationship
	// with the referenced signer.
	// When omitted, the backing Secret has not been observed yet.
	// +optional
	Status LeafCertificateStatus `json:"status,omitzero"`
}

// LeafCertificateSpec references the canonical artifacts backing a
// LeafCertificate.
type LeafCertificateSpec struct {
	// signingCertificate references the canonical SigningCertificate that
	// issues this leaf certificate. Cross-namespace references are supported
	// and must target the canonical signer resource.
	// This field is required.
	// +required
	SigningCertificate LeafCertificateSigningCertificate `json:"signingCertificate,omitzero"`

	// secret identifies the canonical backing Secret holding this leaf
	// certificate in the same namespace.
	// This field is required.
	// +required
	Secret LeafCertificateSecret `json:"secret,omitzero"`
}

// LeafCertificateSigningCertificate references the SigningCertificate that
// issues a LeafCertificate.
type LeafCertificateSigningCertificate struct {
	// namespace is the metadata.namespace of the SigningCertificate that
	// issues this leaf certificate.
	// When omitted, the reference defaults to this resource's
	// metadata.namespace.
	// When set, must be between 1 and 63 characters and a lowercase RFC 1123
	// label: lowercase alphanumeric characters or '-', starting with an
	// alphabetic character and ending with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z]([-a-z0-9]*[a-z0-9])?$')",message="namespace must be a lowercase RFC 1123 label"
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the SigningCertificate that issues this
	// leaf certificate.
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

// LeafCertificateSecret identifies the canonical Secret backing a
// LeafCertificate.
type LeafCertificateSecret struct {
	// name is the metadata.name of the same-namespace Secret holding the
	// leaf certificate.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// This field is required.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`

	// key is the Secret data key holding the leaf certificate material:
	// either a PEM-encoded certificate chain (for example "tls.crt"), or a
	// kubeconfig whose client-certificate-data field carries the certificate.
	// Must be between 1 and 253 characters and consist of alphanumeric
	// characters, '-', '_' or '.'.
	// This field is required.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[-._a-zA-Z0-9]+$')",message="key must consist of alphanumeric characters, '-', '_' or '.'"
	// +required
	Key string `json:"key,omitempty"`
}

// LeafCertificateStatus is the observed state of a LeafCertificate.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type LeafCertificateStatus struct {
	// thumbprint is the lowercase hexadecimal SHA-256 digest of the
	// DER-encoded leaf certificate, always computed over certs[0] in the PEM
	// chain read from spec.secret.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the backing Secret has not been observed yet.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	Thumbprint string `json:"thumbprint,omitempty"`

	// signingCertificateThumbprint is the lowercase hexadecimal SHA-256 DER
	// thumbprint of spec.signingCertificate's current certificate, populated
	// only when this leaf cryptographically verifies against that live
	// current signer. It is omitted mid-rotation while the leaf is still
	// validly signed by a prior signer; omitting this field does not flip
	// Ready to "False".
	// When set, must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	SigningCertificateThumbprint string `json:"signingCertificateThumbprint,omitempty"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller read and parsed spec.secret and resolved and
	// read spec.signingCertificate at the condition's observedGeneration.
	// It is separated from signer-match status, which is reported only via
	// the signingCertificateThumbprint field.
	// Known reasons are "AsExpected", "SecretNotFound",
	// "InvalidCertificate" and "SigningCertificateNotFound".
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

const (
	// LeafCertificateConditionReady is set by the observation controller
	// when spec.secret is read and parsed and spec.signingCertificate is
	// resolved and readable at the condition's observedGeneration.
	LeafCertificateConditionReady = "Ready"

	// LeafCertificateReasonAsExpected means the backing Secret and the
	// referenced SigningCertificate were resolved and parsed at the
	// condition's observedGeneration.
	LeafCertificateReasonAsExpected = "AsExpected"

	// LeafCertificateReasonSecretNotFound means spec.secret could not be
	// found in this resource's namespace.
	LeafCertificateReasonSecretNotFound = "SecretNotFound"

	// LeafCertificateReasonInvalidCertificate means the certificate material
	// in spec.secret could not be parsed.
	LeafCertificateReasonInvalidCertificate = "InvalidCertificate"

	// LeafCertificateReasonSigningCertificateNotFound means the
	// SigningCertificate referenced by spec.signingCertificate could not be
	// resolved.
	LeafCertificateReasonSigningCertificateNotFound = "SigningCertificateNotFound"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// LeafCertificateList is a collection of LeafCertificate resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type LeafCertificateList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of LeafCertificate resources.
	Items []LeafCertificate `json:"items"`
}
