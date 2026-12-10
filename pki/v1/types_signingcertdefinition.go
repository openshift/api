package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningCertDefinition represents a signing certificate definition.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1
// +kubebuilder:resource:path=signingcertdefinitions,scope=Cluster
// +kubebuilder:subresource:status
type SigningCertDefinition struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required desired configuration of the signing certificate definition.
	// +required
	Spec SigningCertDefinitionSpec `json:"spec"`

	// status is the observed state of the signing certificate definition.
	// It is optional and, when omitted, no state has been observed yet.
	// +optional
	Status SigningCertDefinitionStatus `json:"status,omitempty"`
}

// SigningCertDefinitionSpec defines the desired state of a signing certificate definition.
type SigningCertDefinitionSpec struct {
	// secretRef is the required reference to the Secret containing the signing certificate.
	// Both its name and namespace are required.
	// +required
	SecretRef SecretReference `json:"secretRef"`
}

// SigningCertDefinitionStatus defines the observed state of a signing certificate definition.
type SigningCertDefinitionStatus struct {
	// nextSigningCertOrdinal is the ordinal to use for the next signing certificate.
	// It is optional and defaults to zero when omitted.
	// +optional
	NextSigningCertOrdinal int64 `json:"nextSigningCertOrdinal,omitempty"`

	// conditions describe the current state of the signing certificate definition.
	// It is optional and, when omitted, no conditions have been reported.
	// Each condition type may appear at most once.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningCertDefinitionList is a collection of signing certificate definitions.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:compatibility-gen:level=1
type SigningCertDefinitionList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the signing certificate definitions in the list.
	// +required
	Items []SigningCertDefinition `json:"items"`
}
