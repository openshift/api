package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundleDefinition defines a certificate authority bundle assembled from signing certificate
// definitions and other certificate authority bundle definitions.
// Controllers resolve these references transitively and snapshot the resulting SigningCert
// references into a CABundle.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1
// +kubebuilder:resource:path=cabundledefinitions,scope=Cluster
// +kubebuilder:subresource:status
type CABundleDefinition struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required desired configuration of the certificate authority bundle definition.
	// +required
	Spec CABundleDefinitionSpec `json:"spec"`

	// status is the observed state of the certificate authority bundle definition.
	// It is optional and, when omitted, no state has been observed yet.
	// +optional
	Status CABundleDefinitionStatus `json:"status,omitempty"`
}

// CABundleDefinitionSpec defines the desired state of a certificate authority bundle definition.
type CABundleDefinitionSpec struct {
	// configMapRef references the ConfigMap containing the CA bundle by its required name and namespace.
	// It is optional. When omitted, no ConfigMap is explicitly referenced.
	// +optional
	ConfigMapRef *ConfigMapReference `json:"configMapRef,omitempty"`

	// caBundleDefinitions references other CABundleDefinition objects by their cluster-wide names.
	// Controllers resolve their signing certificate definitions transitively together with
	// signingCertDefinitions when creating a CABundle snapshot.
	// It is optional. When omitted, only directly referenced signing certificate definitions are used.
	// Each name may appear at most once.
	// +listType=map
	// +listMapKey=name
	// +optional
	CABundleDefinitions []CABundleDefinitionReference `json:"caBundleDefinitions,omitempty"`

	// signingCertDefinitions references SigningCertDefinition objects by their cluster-wide names.
	// It is optional. When omitted, signing certificate definitions are resolved only through caBundleDefinitions.
	// Each name may appear at most once.
	// +listType=map
	// +listMapKey=name
	// +optional
	SigningCertDefinitions []SigningCertDefinitionReference `json:"signingCertDefinitions,omitempty"`

	AdditionalTrustBundleDefinitions []AdditionalTrustBundleDefinitionsReference `json:"additionalTrustBundleDefinitions,omitempty"`
}

// CABundleDefinitionReference identifies a CABundleDefinition by name.
type CABundleDefinitionReference struct {
	// name is the required name of the CABundleDefinition in the cluster.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// CABundleDefinitionStatus defines the observed state of a certificate authority bundle definition.
type CABundleDefinitionStatus struct {
	// nextCABundleOrdinal is the ordinal to use for the next certificate authority bundle.
	// It is optional and defaults to zero when omitted.
	// +optional
	NextCABundleOrdinal int64 `json:"nextCABundleOrdinal,omitempty"`

	// conditions describe the current state of the certificate authority bundle definition.
	// It is optional and, when omitted, no conditions have been reported.
	// Each condition type may appear at most once.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// SigningCertDefinitionStatusReference identifies a signing certificate definition and an observed public-key digest.
type SigningCertDefinitionStatusReference struct {
	// name is the required name of the SigningCertDefinition in the cluster.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`

	// publicKeyDigest is the required digest of the signing certificate's public key.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	PublicKeyDigest string `json:"publicKeyDigest"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundleDefinitionList is a collection of certificate authority bundle definitions.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:compatibility-gen:level=1
type CABundleDefinitionList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the certificate authority bundle definitions in the list.
	// +required
	Items []CABundleDefinition `json:"items"`
}
