package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningCert represents a signing certificate.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1
// +kubebuilder:resource:path=signingcerts,scope=Cluster
// +kubebuilder:subresource:status
type SigningCert struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// the name will always be SigningCertDefinition.name-<.status.nextOrdinal
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required desired configuration of the signing certificate.
	// +required
	Spec SigningCertSpec `json:"spec"`

	// status is the observed state of the signing certificate.
	// It is optional and, when omitted, no state has been observed yet.
	// +optional
	Status SigningCertStatus `json:"status,omitempty"`
}

// SigningCertSpec defines the desired state of a signing certificate.
type SigningCertSpec struct {
	// signingCertDefinitionRef is the required reference to the SigningCertDefinition
	// that defines this signing certificate in the cluster.
	// +required
	SigningCertDefinitionRef SigningCertDefinitionReference `json:"signingCertDefinitionRef"`

	// algorithm specifies the desired algorithm for the signing certificate.
	// It is optional. When omitted, no algorithm is specified.
	// +optional
	Algorithm string `json:"algorithm,omitempty"`

	// secretRef references the Secret containing the signing certificate by name and namespace.
	// It is optional. When omitted, no Secret is explicitly referenced.
	// +optional
	SecretRef *SecretReference `json:"secretRef,omitempty"`

	// digest is the desired digest of the signing certificate.
	// It is optional. When omitted, no digest is specified.
	// +optional
	Digest string `json:"digest,omitempty"`
}

// SigningCertDefinitionReference identifies a SigningCertDefinition by name.
type SigningCertDefinitionReference struct {
	// name is the required name of the SigningCertDefinition in the cluster.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// SigningCertStatus defines the observed state of a signing certificate.
type SigningCertStatus struct {
	// conditions describe the current state of the signing certificate.
	// It is optional and, when omitted, no conditions have been reported.
	// Each condition type may appear at most once.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// SigningCertList is a collection of signing certificates.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:compatibility-gen:level=1
type SigningCertList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the signing certificates in the list.
	// +required
	Items []SigningCert `json:"items"`
}
