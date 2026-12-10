package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=verifiers,scope=Namespaced
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/XXXXX
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=4

// Verifier observes the trust state of a fixed, low-cardinality verifying
// workload (for example a StaticPod, Deployment or StatefulSet): together,
// metadata.namespace and metadata.name identify the workload. The workload
// is verified against the trust bundles referenced from spec, and status
// reports which bundle thumbprints its replicas have actually loaded. The
// reload mechanics (hot reload, static-pod revision rollout, or otherwise)
// are deliberately not modeled: Verifier captures workload identity and
// runtime trust state only. Verifier is part of the read-only, live-state
// pki.openshift.io observation graph: the companion controller mutates no
// Secrets, ConfigMaps or workloads, and spec holds references only.
//
// TODO: the api-approved.openshift.io annotation above is a placeholder;
// replace XXXXX with the real openshift/api pull request number once this
// API has one.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
type Verifier struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	// +required
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec holds the references identifying the trust bundles the workload
	// verifies with.
	// +required
	Spec VerifierSpec `json:"spec,omitzero"`

	// status reports the runtime trust state observed across the replicas of
	// the workload.
	// When omitted, the workload has not been inspected yet.
	// +optional
	Status VerifierStatus `json:"status,omitempty,omitzero"`
}

// VerifierSpec declares the trust bundles a verifying workload uses.
// The two lists are individually optional, but at least one entry must be
// present across them combined: a verifier that verifies nothing is a
// configuration error.
//
// +kubebuilder:validation:XValidation:rule="has(self.caBundles) || has(self.publicKeyBundles)",message="at least one entry must be specified across caBundles and publicKeyBundles"
type VerifierSpec struct {
	// caBundles lists the canonical CABundle resources used by the workload
	// for X.509 TLS verification. References must target canonical source or
	// aggregator resources.
	// Entries are unique by [namespace, name].
	// When set, must have at least 1 entry and must not exceed 32 entries.
	// When omitted, the workload uses no X.509 CA bundles; at least one
	// entry must then be present in publicKeyBundles.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +optional
	CABundles []VerifierSpecCABundle `json:"caBundles,omitempty"`

	// publicKeyBundles lists the canonical PublicKeyBundle resources used by
	// the workload for asymmetric token signature verification. References
	// must target canonical source or aggregator resources.
	// Entries are unique by [namespace, name].
	// When set, must have at least 1 entry and must not exceed 32 entries.
	// When omitted, the workload uses no public key bundles; at least one
	// entry must then be present in caBundles.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +optional
	PublicKeyBundles []VerifierSpecPublicKeyBundle `json:"publicKeyBundles,omitempty"`
}

// VerifierSpecCABundle references a canonical CABundle verified by a
// workload.
type VerifierSpecCABundle struct {
	// namespace is the metadata.namespace of the referenced CABundle. It is
	// required (even when equal to this resource's metadata.namespace)
	// because the entries are keyed by [namespace, name].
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
	// one bundle.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// VerifierSpecPublicKeyBundle references a canonical PublicKeyBundle
// verified by a workload.
type VerifierSpecPublicKeyBundle struct {
	// namespace is the metadata.namespace of the referenced PublicKeyBundle.
	// It is required (even when equal to this resource's metadata.namespace)
	// because the entries are keyed by [namespace, name].
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="namespace must be a lowercase RFC 1123 subdomain"
	// +required
	Namespace string `json:"namespace,omitempty"`

	// name is the metadata.name of the referenced PublicKeyBundle.
	// This field is required so the observation controller resolves exactly
	// one bundle.
	// Must be between 1 and 253 characters and a lowercase RFC 1123
	// subdomain: alphanumeric characters, '-' or '.', starting and ending
	// with an alphanumeric character.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$')",message="name must be a lowercase RFC 1123 subdomain"
	// +required
	Name string `json:"name,omitempty"`
}

// VerifierStatus is the observed state of a Verifier.
// When set, at least one property must be set: status is never an empty
// object.
// +kubebuilder:validation:MinProperties=1
type VerifierStatus struct {
	// caBundles reports the runtime X.509 trust state observed across the
	// replicas of the workload for each referenced CABundle. Entries are
	// unique by [namespace, name] and correspond to spec.caBundles.
	// When set, must not exceed 32 entries.
	// When omitted, no CABundle state has been observed yet.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	// +optional
	CABundles []VerifierStatusCABundle `json:"caBundles,omitempty"`

	// publicKeyBundles reports the runtime asymmetric trust state observed
	// across the replicas of the workload for each referenced
	// PublicKeyBundle. Entries are unique by [namespace, name] and
	// correspond to spec.publicKeyBundles.
	// When set, must not exceed 32 entries.
	// When omitted, no PublicKeyBundle state has been observed yet.
	// +listType=map
	// +listMapKey=namespace
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=32
	// +optional
	PublicKeyBundles []VerifierStatusPublicKeyBundle `json:"publicKeyBundles,omitempty"`

	// conditions reports the most recently observed state of this resource.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// unique by type.
	// When omitted, no conditions have been reported yet.
	// The only known condition type is "Ready". Ready is "True" when all
	// replicas of the workload were successfully inspected for every
	// referenced bundle at the condition's observedGeneration.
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

// VerifierStatusCABundle reports the runtime trust state of one referenced
// CABundle across all replicas of a verifying workload.
type VerifierStatusCABundle struct {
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

	// observedThumbprints is the sorted, deduplicated list of canonical
	// CABundle thumbprints active across all running replicas of the
	// workload. The bundle target is converged only when this list holds
	// exactly one entry equal to it: during a rolling rotation the list
	// holds both the old and new bundle thumbprints, which must not be
	// mistaken for convergence. Entries are unique; list order is not
	// significant.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the runtime state of this bundle across the workload's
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

// VerifierStatusPublicKeyBundle reports the runtime trust state of one
// referenced PublicKeyBundle across all replicas of a verifying workload.
type VerifierStatusPublicKeyBundle struct {
	// namespace is the metadata.namespace of the referenced PublicKeyBundle,
	// as declared in spec.publicKeyBundles.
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

	// name is the metadata.name of the referenced PublicKeyBundle, as
	// declared in spec.publicKeyBundles.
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

	// observedThumbprints is the sorted, deduplicated list of canonical
	// PublicKeyBundle thumbprints active across all running replicas of the
	// workload. The bundle target is converged only when this list holds
	// exactly one entry equal to it: during a rolling rotation the list
	// holds both the old and new bundle thumbprints, which must not be
	// mistaken for convergence. Entries are unique; list order is not
	// significant.
	// When set, must have at least 1 entry and must not exceed 8 entries,
	// and each entry must be exactly 64 characters drawn from 0-9 and a-f.
	// When omitted, the runtime state of this bundle across the workload's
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
	// VerifierConditionReady is set by the observation controller when all
	// replicas of the workload are successfully inspected for every
	// referenced bundle at the condition's observedGeneration.
	VerifierConditionReady = "Ready"

	// VerifierReasonAsExpected means every referenced bundle was inspected
	// across all replicas at the condition's observedGeneration.
	VerifierReasonAsExpected = "AsExpected"

	// VerifierReasonObservationFailed means the runtime trust state of one or
	// more referenced bundles could not be inspected.
	VerifierReasonObservationFailed = "ObservationFailed"

	// VerifierReasonInstancesUnavailable means no replicas of the workload
	// were running to inspect.
	VerifierReasonInstancesUnavailable = "InstancesUnavailable"
)

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// VerifierList is a collection of Verifier resources.
//
// Compatibility level 4: No compatibility is provided, the API can change at any point for any reason. These capabilities should not be used by applications needing long term support.
// +openshift:compatibility-gen:level=4
type VerifierList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#metadata
	metav1.ListMeta `json:"metadata"`

	// items is a list of Verifier resources.
	Items []Verifier `json:"items"`
}
