package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=signingcertificates,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// SigningCertificate observes a live X.509 signing (certificate authority)
// certificate held in a canonical same-namespace Secret, and reports its
// cryptographic relationship to an optional parent signer. Together with the
// other pki.openshift.io kinds it forms a read-only, live-state observation
// graph over the cluster's PKI: the companion controller resolves the
// references in spec, parses the backing artifacts, and reports what it sees
// in status. It mutates no Secrets, ConfigMaps or workloads, and spec holds
// references only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type SigningCertificate struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the observed signing certificate
	// and, for intermediate signers, the parent that issues it.
	// +required
	Spec SigningCertificateSpec `json:"spec,omitzero"`

	// status reports the live signing certificate and its trust relationship
	// with the parent signer.
	// When omitted, the backing Secret has not been observed yet.
	// +optional
	Status SigningCertificateStatus `json:"status,omitempty,omitzero"`
}

// SigningCertificateSpec references the canonical artifacts of the observed
// signing certificate.
type SigningCertificateSpec struct {
	// secret identifies the canonical backing Secret in the same namespace
	// that holds this signing certificate. The certificate is always read
	// from the standard TLS key "tls.crt" of that Secret. Distribution copies
	// created by resourcesynccontroller or other sync mechanisms are not
	// modeled; this field is required to point at the canonical source.
	// +required
	Secret SigningCertificateSecret `json:"secret,omitzero"`

	// signingCertificate references the parent SigningCertificate that issues
	// this certificate, when this resource models an intermediate signer
	// (for example, csr-signer issued by csr-signer-signer). The reference
	// must target the canonical parent resource; cross-namespace references
	// are supported. When omitted, this signer is a root or self-signed
	// signer and no parent verification is performed.
	// +optional
	SigningCertificate SigningCertificateParentSigningCertificate `json:"signingCertificate,omitempty,omitzero"`
}

// SigningCertificateSecret references the canonical Secret backing a
// SigningCertificate.
type SigningCertificateSecret struct {
	// name is the metadata.name of the same-namespace Secret holding the
	// signing certificate in its "tls.crt" key.
	// This field is required so the observation controller can read the
	// canonical certificate material.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// SigningCertificateParentSigningCertificate references the parent
// SigningCertificate that issues an intermediate signing certificate.
type SigningCertificateParentSigningCertificate struct {
	// namespace is the metadata.namespace of the parent SigningCertificate.
	// When omitted, the reference defaults to this resource's
	// metadata.namespace.
	// When set, must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="namespace must be a lowercase RFC 1123 subdomain"
	// +optional
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the parent SigningCertificate.
	// This field is required whenever signingCertificate is specified, so
	// that intermediate signers resolve to exactly one parent.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// SigningCertificateStatus is the observed state of a SigningCertificate.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type SigningCertificateStatus struct {
	// current reflects the live signing certificate currently stored in
	// spec.secret. It is updated immediately when spec.secret changes, even
	// while a split signing workload is still rolling out, so downstream
	// trust propagation can proceed in parallel with the signer rollout.
	// When omitted, the backing Secret has not been observed yet.
	// +optional
	Current SigningCertificateStatusCurrent `json:"current,omitempty,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller resolved the spec references and read and parsed
	// the backing artifact at the condition's observedGeneration;
	// specifically:
	//  1. spec.secret was read and parsed at observedGeneration,
	//  2. for intermediate signers, spec.signingCertificate was resolved and
	//     readable, and
	//  3. for split signers (multiple signing replicas, such as csr-signer or
	//     the service-ca signer), all active signing replicas have loaded
	//     status.current.thumbprint.
	// Ready holds "False" with reason "SignerRolloutInProgress" while signing
	// replicas are still converging onto status.current.thumbprint; this is
	// separated from the cryptographic parent verification reported via
	// current.signingCertificateThumbprint, which never flips Ready to
	// "False".
	// Known reasons are "AsExpected", "SecretNotFound",
	// "InvalidCertificate", "SigningCertificateNotFound" and
	// "SignerRolloutInProgress".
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

// SigningCertificateStatusCurrent describes the live signing certificate
// currently stored in spec.secret.
type SigningCertificateStatusCurrent struct {
	// thumbprint is the lowercase hexadecimal SHA-256 digest of the
	// DER-encoded active signing certificate, always computed over certs[0]
	// in the PEM chain read from spec.secret.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// signingCertificateThumbprint is the lowercase hexadecimal SHA-256 DER
	// thumbprint of spec.signingCertificate's status.current certificate.
	// It is populated only for intermediate signers, and only when this
	// certificate cryptographically verifies against that live current
	// parent. It is omitted for root signers and during a rotation while the
	// certificate is still signed by a prior parent; omitting this field
	// does not flip Ready to "False".
	// When set, must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	SigningCertificateThumbprint string `json:"signingCertificateThumbprint,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to current.thumbprint or current.signingCertificateThumbprint.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

const (
	// SigningCertificateConditionReady is set by the observation controller
	// when the spec references resolve and the backing Secret is read,
	// parsed and (for split signers) loaded by all signing replicas.
	SigningCertificateConditionReady = "Ready"

	// SigningCertificateReasonAsExpected means the referenced Secret and, for
	// intermediates, the parent SigningCertificate were resolved and parsed
	// at the condition's observedGeneration.
	SigningCertificateReasonAsExpected = "AsExpected"

	// SigningCertificateReasonSecretNotFound means spec.secret could not be
	// found in this resource's namespace.
	SigningCertificateReasonSecretNotFound = "SecretNotFound"

	// SigningCertificateReasonInvalidCertificate means the certificate
	// material in spec.secret could not be parsed.
	SigningCertificateReasonInvalidCertificate = "InvalidCertificate"

	// SigningCertificateReasonSigningCertificateNotFound means the parent
	// SigningCertificate referenced by spec.signingCertificate could not be
	// resolved.
	SigningCertificateReasonSigningCertificateNotFound = "SigningCertificateNotFound"

	// SigningCertificateReasonSignerRolloutInProgress means the backing
	// Secret holds a new live certificate but not all signing replicas have
	// loaded it yet; Ready holds "False" until the rollout completes.
	SigningCertificateReasonSignerRolloutInProgress = "SignerRolloutInProgress"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningCertificateList is a collection of SigningCertificate resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type SigningCertificateList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of SigningCertificate resources.
	Items []SigningCertificate `json:"items"`
}
