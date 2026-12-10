package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=publickeybundles,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// PublicKeyBundle observes a live bundle of PEM-encoded asymmetric public
// keys (for example, the public key set used to verify service-account
// tokens) held in a canonical same-namespace ConfigMap, with one public key
// per ConfigMap data key. PublicKeyBundle is part of the read-only,
// live-state pki.openshift.io observation graph: the companion controller
// mutates no Secrets, ConfigMaps or workloads, and spec holds references
// only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type PublicKeyBundle struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the observed public key bundle
	// and its upstream inputs.
	// +required
	Spec PublicKeyBundleSpec `json:"spec,omitzero"`

	// status reports the live public keys observed in spec.configMap.
	// When omitted, the backing ConfigMap has not been observed yet.
	// +optional
	Status PublicKeyBundleStatus `json:"status,omitempty,omitzero"`
}

// PublicKeyBundleSpec references the canonical artifacts backing a
// PublicKeyBundle and declares its upstream inputs.
type PublicKeyBundleSpec struct {
	// configMap identifies the canonical backing ConfigMap in the same
	// namespace. Every ConfigMap data key is read and must hold exactly one
	// PEM-encoded public key (for example service-account-001.pub), which is
	// why no data key is named here.
	// This field is required so the observation controller can read the
	// canonical key material.
	// +required
	ConfigMap PublicKeyBundleConfigMap `json:"configMap,omitzero"`

	// sources lists the upstream inputs coalesced into spec.configMap.
	// It mirrors the CABundle sources union and is extensible to further
	// source kinds in future, but is currently constrained to exactly one
	// entry of type "SigningKey", so the bundle always has a declared and
	// unambiguous provenance.
	// Must contain exactly 1 entry.
	// This field is required.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=1
	// +required
	Sources []PublicKeyBundleSource `json:"sources,omitempty"`
}

// PublicKeyBundleConfigMap references the canonical ConfigMap backing a
// PublicKeyBundle.
type PublicKeyBundleConfigMap struct {
	// name is the metadata.name of the same-namespace ConfigMap holding the
	// public key bundle, one PEM public key per data key.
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
}

// PublicKeyBundleSource is a discriminated union declaring one upstream
// input coalesced into the PublicKeyBundle's backing ConfigMap.
// The signingKey member is required when the discriminator type selects it,
// and forbidden otherwise.
//
// +kubebuilder:validation:XValidation:rule="has(self.type) && self.type == 'SigningKey' ? has(self.signingKey) : !has(self.signingKey)",message="signingKey is required when type is SigningKey, and forbidden otherwise"
// +union
type PublicKeyBundleSource struct {
	// type selects which upstream source kind this entry declares, and with
	// it which member of this union must carry the reference.
	// Valid values are "SigningKey", the only supported value. When set to
	// "SigningKey", the public key set is derived from the live staged and
	// active state of the SigningKey resource named by the signingKey
	// member. The union is extensible to further source kinds in future.
	// This field is required so that every entry resolves to exactly one
	// upstream input.
	// +required
	// +unionDiscriminator
	// +kubebuilder:validation:Enum=SigningKey
	Type PublicKeyBundleSourceType `json:"type,omitempty"`

	// signingKey references the upstream SigningKey whose live staged and
	// active public keys are coalesced into this bundle.
	// Required when type is "SigningKey", and forbidden otherwise.
	// +optional
	// +unionMember
	SigningKey PublicKeyBundleSourceSigningKey `json:"signingKey,omitempty,omitzero"`
}

// PublicKeyBundleSourceSigningKey references an upstream SigningKey
// coalesced into a PublicKeyBundle.
type PublicKeyBundleSourceSigningKey struct {
	// namespace is the metadata.namespace of the upstream SigningKey.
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

	// name is the metadata.name of the upstream SigningKey.
	// This field is required whenever the signingKey member is selected, so
	// that the entry resolves to exactly one signing key resource.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// PublicKeyBundleSourceType declares the kind of upstream input a
// PublicKeyBundle source entry references.
// The only valid value is "SigningKey".
//
// +kubebuilder:validation:Enum=SigningKey
type PublicKeyBundleSourceType string

const (
	// PublicKeyBundleSourceTypeSigningKey coalesces the live staged and
	// active public keys of a SigningKey resource into the bundle.
	PublicKeyBundleSourceTypeSigningKey PublicKeyBundleSourceType = "SigningKey"
)

// PublicKeyBundleStatus is the observed state of a PublicKeyBundle.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type PublicKeyBundleStatus struct {
	// current reflects the live public keys observed across all data keys of
	// spec.configMap.
	// When omitted, the backing ConfigMap has not been observed yet.
	// +optional
	Current PublicKeyBundleStatusCurrent `json:"current,omitempty,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller successfully read spec.configMap and parsed all
	// of its public keys into SPKI DER form at the condition's
	// observedGeneration.
	// Known reasons are "AsExpected", "ConfigMapNotFound" and
	// "InvalidPublicKey".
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

// PublicKeyBundleStatusCurrent describes the live public keys observed in
// spec.configMap.
type PublicKeyBundleStatusCurrent struct {
	// thumbprint is the canonical lowercase hexadecimal SHA-256 digest of
	// the bundle: the individual lowercase hexadecimal SHA-256 SPKI DER
	// public key thumbprints are deduplicated, sorted lexicographically,
	// joined with "\n", and hashed again. This makes the digest insensitive
	// to key order and duplicates within the bundle.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// publicKeyThumbprints is the sorted, deduplicated list of lowercase
	// hexadecimal SHA-256 SPKI DER thumbprints of the public keys currently
	// present across spec.configMap, so consumers can check for individual
	// trust anchors (for example, whether a newly staged key has been added)
	// without re-parsing the bundle. Entries are unique; list order is not
	// significant.
	// When set, must have at least 1 entry and must not exceed 16 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the individual public key thumbprints of the bundle
	// have not been reported yet.
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	// +kubebuilder:validation:items:MinLength=64
	// +kubebuilder:validation:items:MaxLength=64
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	PublicKeyThumbprints []string `json:"publicKeyThumbprints,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to current.thumbprint.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

const (
	// PublicKeyBundleConditionReady is set by the observation controller when
	// the backing ConfigMap is read and all of its public keys are parsed at
	// the condition's observedGeneration.
	PublicKeyBundleConditionReady = "Ready"

	// PublicKeyBundleReasonAsExpected means the backing ConfigMap was read
	// and all public keys were parsed at the condition's observedGeneration.
	PublicKeyBundleReasonAsExpected = "AsExpected"

	// PublicKeyBundleReasonConfigMapNotFound means spec.configMap.name could
	// not be found in this resource's namespace.
	PublicKeyBundleReasonConfigMapNotFound = "ConfigMapNotFound"

	// PublicKeyBundleReasonInvalidPublicKey means a public key in the backing
	// ConfigMap could not be parsed.
	PublicKeyBundleReasonInvalidPublicKey = "InvalidPublicKey"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// PublicKeyBundleList is a collection of PublicKeyBundle resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type PublicKeyBundleList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of PublicKeyBundle resources.
	Items []PublicKeyBundle `json:"items"`
}
