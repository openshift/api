package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=cabundles,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// CABundle observes a live PEM-encoded certificate authority bundle held in a
// canonical same-namespace ConfigMap, and reports the aggregate trust
// material it contains. The upstream inputs coalesced into the bundle are
// declared explicitly in spec.sources so the observation graph can be
// traversed deterministically. CABundle is part of the read-only,
// live-state pki.openshift.io observation graph: the companion controller
// mutates no Secrets, ConfigMaps or workloads, and spec holds references
// only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type CABundle struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the observed CA bundle and its
	// upstream trust inputs.
	// +required
	Spec CABundleSpec `json:"spec,omitzero"`

	// status reports the live CA bundle observed in spec.configMap.
	// When omitted, the backing ConfigMap has not been observed yet.
	// +optional
	Status CABundleStatus `json:"status,omitempty,omitzero"`
}

// CABundleSpec references the canonical artifacts backing a CABundle and
// declares its upstream trust inputs.
type CABundleSpec struct {
	// configMap identifies the canonical backing ConfigMap in the same
	// namespace holding the PEM-encoded CA certificate bundle.
	// Distribution copies (for example resourcesynccontroller copies or
	// per-namespace kube-root-ca.crt ConfigMaps) are not modeled; this field
	// is required to point at the canonical source.
	// +required
	ConfigMap CABundleConfigMap `json:"configMap,omitzero"`

	// sources explicitly declares the upstream trust inputs coalesced into
	// spec.configMap, enabling composable aggregation of SigningCertificate
	// resources, nested CABundle resources, and raw ConfigMaps holding
	// unmanaged user-supplied CAs. Entries are replaced as a whole (the list
	// is atomic; the canonical bundle digest is computed independently of
	// entry order).
	// When set, must have at least 1 entry and must not exceed 32 entries.
	// This field is required so the bundle contents always have a declared
	// provenance.
	// +listType=atomic
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +required
	Sources []CABundleSource `json:"sources,omitempty"`
}

// CABundleConfigMap references the canonical ConfigMap backing a CABundle.
type CABundleConfigMap struct {
	// name is the metadata.name of the same-namespace ConfigMap holding the
	// PEM-encoded CA bundle.
	// This field is required so the observation controller can read the
	// canonical bundle material.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`

	// key is the ConfigMap data key holding the PEM bundle (typically
	// "ca-bundle.crt").
	// This field is required because the backing ConfigMap is not validated
	// against a single well-known key.
	// Must be between 1 and 253 characters.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +required
	Key string `json:"key,omitempty"`
}

// CABundleSource is a discriminated union declaring one upstream trust input
// coalesced into the CABundle's backing ConfigMap.
// Each member is required when the discriminator type selects it, and
// forbidden otherwise.
//
// +kubebuilder:validation:XValidation:rule="has(self.type) && self.type == 'SigningCertificate' ? has(self.signingCertificate) : !has(self.signingCertificate)",message="signingCertificate is required when type is SigningCertificate, and forbidden otherwise"
// +kubebuilder:validation:XValidation:rule="has(self.type) && self.type == 'CABundle' ? has(self.caBundle) : !has(self.caBundle)",message="caBundle is required when type is CABundle, and forbidden otherwise"
// +kubebuilder:validation:XValidation:rule="has(self.type) && self.type == 'ConfigMap' ? has(self.configMap) : !has(self.configMap)",message="configMap is required when type is ConfigMap, and forbidden otherwise"
// +union
type CABundleSource struct {
	// type selects which upstream source kind this entry declares, and with
	// it which member of this union must carry the reference.
	// Valid values are "SigningCertificate", "CABundle" and "ConfigMap".
	// When set to "SigningCertificate", the live certificate of the
	// SigningCertificate named by the signingCertificate member is coalesced
	// into the bundle.
	// When set to "CABundle", the contents of the nested CABundle named by
	// the caBundle member are coalesced into the bundle, enabling aggregator
	// chains.
	// When set to "ConfigMap", the unmanaged, user-supplied CA material in
	// the raw ConfigMap named by the configMap member (for example
	// user-ca-bundle) is coalesced into the bundle.
	// This field is required so that every entry resolves to exactly one
	// upstream input.
	// +required
	// +unionDiscriminator
	// +kubebuilder:validation:Enum=SigningCertificate;CABundle;ConfigMap
	Type CABundleSourceType `json:"type,omitempty"`

	// signingCertificate references the upstream SigningCertificate whose
	// live certificate is coalesced into this bundle.
	// Required when type is "SigningCertificate", and forbidden otherwise.
	// +optional
	// +unionMember
	SigningCertificate CABundleSourceSigningCertificate `json:"signingCertificate,omitempty,omitzero"`

	// caBundle references a nested, aggregated CABundle whose contents are
	// coalesced into this bundle.
	// Required when type is "CABundle", and forbidden otherwise.
	// +optional
	// +unionMember
	CABundle CABundleSourceCABundle `json:"caBundle,omitempty,omitzero"`

	// configMap references a raw ConfigMap holding unmanaged, user-supplied
	// CA material that is coalesced into this bundle.
	// Required when type is "ConfigMap", and forbidden otherwise.
	// +optional
	// +unionMember
	ConfigMap CABundleSourceConfigMap `json:"configMap,omitempty,omitzero"`
}

// CABundleSourceSigningCertificate references an upstream SigningCertificate
// coalesced into a CABundle.
type CABundleSourceSigningCertificate struct {
	// namespace is the metadata.namespace of the upstream
	// SigningCertificate.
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

	// name is the metadata.name of the upstream SigningCertificate.
	// This field is required whenever the signingCertificate member is
	// selected, so that the entry resolves to exactly one signer.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// CABundleSourceCABundle references a nested, aggregated CABundle coalesced
// into a CABundle.
type CABundleSourceCABundle struct {
	// namespace is the metadata.namespace of the nested CABundle.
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

	// name is the metadata.name of the nested CABundle.
	// This field is required whenever the caBundle member is selected, so
	// that the entry resolves to exactly one aggregated bundle.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// CABundleSourceConfigMap references a raw ConfigMap holding unmanaged,
// user-supplied CA material coalesced into a CABundle.
type CABundleSourceConfigMap struct {
	// namespace is the metadata.namespace of the upstream ConfigMap.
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

	// name is the metadata.name of the upstream ConfigMap holding the
	// user-supplied CA material (for example user-ca-bundle).
	// This field is required whenever the configMap member is selected, so
	// that the entry resolves to exactly one ConfigMap.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`

	// key is the ConfigMap data key holding the PEM bundle.
	// This field is required whenever the configMap member is selected,
	// because unmanaged ConfigMaps are not validated against a single
	// well-known key.
	// Must be between 1 and 253 characters.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +required
	Key string `json:"key,omitempty"`
}

// CABundleSourceType declares the kind of upstream trust input a CABundle
// source entry references.
// Valid values are "SigningCertificate", "CABundle" and "ConfigMap".
//
// +kubebuilder:validation:Enum=SigningCertificate;CABundle;ConfigMap
type CABundleSourceType string

const (
	// CABundleSourceTypeSigningCertificate coalesces the live certificate of
	// a SigningCertificate resource into the bundle.
	CABundleSourceTypeSigningCertificate CABundleSourceType = "SigningCertificate"

	// CABundleSourceTypeCABundle coalesces the contents of a nested,
	// aggregated CABundle resource into the bundle.
	CABundleSourceTypeCABundle CABundleSourceType = "CABundle"

	// CABundleSourceTypeConfigMap coalesces unmanaged, user-supplied CA
	// material from a raw ConfigMap into the bundle.
	CABundleSourceTypeConfigMap CABundleSourceType = "ConfigMap"
)

// CABundleStatus is the observed state of a CABundle.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type CABundleStatus struct {
	// current reflects the live CA bundle observed in spec.configMap.
	// When omitted, the backing ConfigMap has not been observed yet.
	// +optional
	Current CABundleStatusCurrent `json:"current,omitempty,omitzero"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when the
	// companion controller successfully read and parsed the backing
	// ConfigMap key at the condition's observedGeneration; it is separated
	// from signer-match convergence, which is reported only via the
	// current thumbprints.
	// Known reasons are "AsExpected", "ConfigMapNotFound", "KeyNotFound"
	// and "InvalidBundle".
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

// CABundleStatusCurrent describes the live CA bundle observed in
// spec.configMap.
type CABundleStatusCurrent struct {
	// thumbprint is the canonical lowercase hexadecimal SHA-256 digest of
	// the bundle: the individual lowercase hexadecimal SHA-256 DER
	// certificate thumbprints are deduplicated, sorted lexicographically,
	// joined with "\n", and hashed again. This makes the digest insensitive
	// to certificate order and duplicates within the bundle.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// +kubebuilder:validation:MinLength=64
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +required
	Thumbprint string `json:"thumbprint,omitempty"`

	// certificateThumbprints is the sorted, deduplicated list of lowercase
	// hexadecimal SHA-256 DER thumbprints of all certificates currently
	// present in spec.configMap, so consumers can check for individual trust
	// anchors (for example, whether a newly rotated signer has been added)
	// without re-parsing the bundle. Entries are unique; list order is not
	// significant.
	// When set, must have at least 1 entry and must not exceed 64 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the individual certificate thumbprints of the bundle
	// have not been reported yet.
	// +listType=set
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=64
	// +kubebuilder:validation:items:MaxLength=64
	// +kubebuilder:validation:items:XValidation:rule="self.matches('^[0-9a-f]{64}$')",message="must be a lowercase hexadecimal SHA-256 digest: exactly 64 characters drawn from 0-9 and a-f"
	// +optional
	CertificateThumbprints []string `json:"certificateThumbprints,omitempty"`

	// lastTransitionTime is the RFC 3339 timestamp of the most recent change
	// to current.thumbprint.
	// This field is required so consumers can detect every live-state change.
	// +required
	LastTransitionTime metav1.Time `json:"lastTransitionTime"`
}

const (
	// CABundleConditionReady is set by the observation controller when the
	// backing ConfigMap key is read and parsed at the condition's
	// observedGeneration.
	CABundleConditionReady = "Ready"

	// CABundleReasonAsExpected means the backing ConfigMap key was read and
	// parsed at the condition's observedGeneration.
	CABundleReasonAsExpected = "AsExpected"

	// CABundleReasonConfigMapNotFound means spec.configMap.name could not be
	// found in this resource's namespace.
	CABundleReasonConfigMapNotFound = "ConfigMapNotFound"

	// CABundleReasonKeyNotFound means the ConfigMap exists but does not
	// carry the data key named by spec.configMap.key.
	CABundleReasonKeyNotFound = "KeyNotFound"

	// CABundleReasonInvalidBundle means the PEM bundle in the ConfigMap key
	// could not be parsed.
	CABundleReasonInvalidBundle = "InvalidBundle"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundleList is a collection of CABundle resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type CABundleList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of CABundle resources.
	Items []CABundle `json:"items"`
}
