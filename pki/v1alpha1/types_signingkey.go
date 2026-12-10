package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=signingkeys,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// SigningKey observes a live raw asymmetric signing key (for example a bound
// or legacy service-account token signing key) held in canonical Secrets,
// across the staged and active slots of its rotation workflow. SigningKey is
// part of the read-only, live-state pki.openshift.io observation graph: the
// companion controller mutates no Secrets, ConfigMaps or workloads, and spec
// holds references only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type SigningKey struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the canonical staged and active
	// Secrets of the signing key.
	// +required
	Spec SigningKeySpec `json:"spec,omitzero"`

	// status reports the live staged and active key material and the
	// thumbprints currently loaded by the signing workload.
	// When omitted, the backing Secrets have not been observed yet.
	// +optional
	Status SigningKeyStatus `json:"status,omitempty,omitzero"`
}

// SigningKeySpec references the canonical Secrets backing a SigningKey.
type SigningKeySpec struct {
	// secrets identifies the canonical staged and active Secrets holding
	// this raw asymmetric signing key. Operand distribution copies are not
	// modeled, and per the canonical-sources rule only the canonical
	// Secrets are referenced.
	// This field is required so both slots of the key rotation workflow are
	// always observed.
	// +required
	Secrets SigningKeySecrets `json:"secrets,omitzero"`
}

// SigningKeySecrets references the staged and active Secrets of a
// SigningKey.
type SigningKeySecrets struct {
	// staged references the canonical Secret where newly generated private
	// keys are staged before promotion.
	// This field is required so the staging slot is always observed.
	// +required
	Staged SigningKeySecretRef `json:"staged,omitzero"`

	// active references the canonical Secret promoted for live signing
	// after all downstream PublicKeyBundle verifiers trust the staged
	// public key.
	// This field is required so the active slot is always observed.
	// +required
	Active SigningKeySecretRef `json:"active,omitzero"`
}

// SigningKeySecretRef references a canonical Secret holding raw signing-key
// material.
type SigningKeySecretRef struct {
	// namespace is the metadata.namespace of the referenced Secret.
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

	// name is the metadata.name of the referenced Secret.
	// This field is required so the observation controller can read the
	// canonical key material.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`

	// key is the Secret data key holding the raw private key material.
	// This field is required because raw asymmetric signing keys have no
	// standard Secret key (unlike TLS certificate Secrets).
	// Must be between 1 and 253 characters.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +required
	Key string `json:"key,omitempty"`
}

// SigningKeyStatus is the observed state of a SigningKey.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type SigningKeyStatus struct {
	// staged reflects the live private key currently stored in
	// spec.secrets.staged. The desired downstream PublicKeyBundle key set is
	// always the union of the staged and active thumbprints, so consumers
	// treat both slots as trusted while a new key is staged.
	// When omitted, the staged Secret has not been observed yet.
	// +optional
	Staged SigningKeyStatusStaged `json:"staged,omitempty,omitzero"`

	// active reflects the live private key currently stored in
	// spec.secrets.active, the key promoted for live signing.
	// When omitted, the active Secret has not been observed yet.
	// +optional
	Active SigningKeyStatusActive `json:"active,omitempty,omitzero"`

	// observedActiveThumbprints is the sorted, deduplicated list of SPKI DER
	// thumbprints currently loaded in memory across all running replicas of
	// the signing workload. The rotation workflow progresses through:
	// staged only (staged=K2, active=K1, observedActiveThumbprints=[K1]),
	// promoting (staged=K2, active=K2, observedActiveThumbprints=[K1, K2]),
	// and converged (staged=K2, active=K2, observedActiveThumbprints=[K2],
	// Ready=True). Entries are unique; list order is not significant.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, no signing replica state has been inspected yet.
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MinLength=64
	// +kubebuilder:validation:items:MaxLength=64
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	ObservedActiveThumbprints []string `json:"observedActiveThumbprints,omitempty"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when both
	// Secrets were read and parsed at the condition's observedGeneration and
	// all active signing replicas have converged onto
	// status.active.thumbprint (observedActiveThumbprints equals the active
	// thumbprint alone). Ready holds "False" with reason
	// "SignerRolloutInProgress" during an active-key rollout while replicas
	// are still converging.
	// Known reasons are "AsExpected", "SecretNotFound", "InvalidKey" and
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

// SigningKeyStatusStaged describes the live private key currently stored in
// spec.secrets.staged.
type SigningKeyStatusStaged struct {
	// thumbprint is the lowercase hexadecimal SHA-256 digest of the derived
	// public key's SubjectPublicKeyInfo (SPKI) DER bytes (RFC 5280). It is
	// algorithm-agnostic and invariant across PEM block headers.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to staged.thumbprint.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

// SigningKeyStatusActive describes the live private key currently stored in
// spec.secrets.active.
type SigningKeyStatusActive struct {
	// thumbprint is the lowercase hexadecimal SHA-256 digest of the derived
	// public key's SubjectPublicKeyInfo (SPKI) DER bytes (RFC 5280). It is
	// algorithm-agnostic and invariant across PEM block headers.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to active.thumbprint.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

const (
	// SigningKeyConditionReady is set by the observation controller when both
	// Secrets are read and parsed and all signing replicas have converged
	// onto the active key at the condition's observedGeneration.
	SigningKeyConditionReady = "Ready"

	// SigningKeyReasonAsExpected means both Secrets were read and parsed and
	// the signing replicas converged onto status.active.thumbprint at the
	// condition's observedGeneration.
	SigningKeyReasonAsExpected = "AsExpected"

	// SigningKeyReasonSecretNotFound means one of spec.secrets.staged or
	// spec.secrets.active could not be found.
	SigningKeyReasonSecretNotFound = "SecretNotFound"

	// SigningKeyReasonInvalidKey means the key material in a referenced
	// Secret could not be parsed.
	SigningKeyReasonInvalidKey = "InvalidKey"

	// SigningKeyReasonSignerRolloutInProgress means spec.secrets.active holds
	// the promoted key but not all signing replicas have loaded it yet;
	// Ready holds "False" until the rollout completes.
	SigningKeyReasonSignerRolloutInProgress = "SignerRolloutInProgress"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningKeyList is a collection of SigningKey resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type SigningKeyList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of SigningKey resources.
	Items []SigningKey `json:"items"`
}
