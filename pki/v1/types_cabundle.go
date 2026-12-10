package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundle represents a snapshot of signing certificate references resolved from a CABundleDefinition.
// Its references identify concrete SigningCert objects, including those resolved transitively
// through other CABundleDefinitions.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1
// +kubebuilder:resource:path=cabundles,scope=Cluster
// +kubebuilder:subresource:status
type CABundle struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// the name will always be CABundleDefinition.name-<.status.nextOrdinal>
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required desired configuration of the certificate authority bundle.
	// +required
	Spec CABundleSpec `json:"spec"`

	// status is the observed state of the certificate authority bundle.
	// It is optional and, when omitted, no state has been observed yet.
	// +optional
	Status CABundleStatus `json:"status,omitempty"`
}

// CABundleSpec defines the desired state of a certificate authority bundle.
type CABundleSpec struct {
	// Each name may appear multiple times with distinct keys/digests.
	// We need to represent the distinct CABundles included here
	// We
	// +listType=map
	// +listMapKey=name
	// +optional
	SigningCerts []SigningCertStatusReference `json:"signingCerts,omitempty"`
}

// CABundleStatus defines the observed state of a certificate authority bundle.
type CABundleStatus struct {
	// caBundleDigest is the aggregate digest of all publicKeyDigest values in status.signingCerts.
	// It is optional. When omitted, no bundle digest has been reported.
	// +optional
	CABundleDigest string `json:"caBundleDigest,omitempty"`

	// conditions describe the current state of the certificate authority bundle.
	// It is optional and, when omitted, no conditions have been reported.
	// Each condition type may appear at most once.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// SigningCertStatusReference identifies a signing certificate and its observed public-key digest.
type SigningCertStatusReference struct {
	// name is the required name of the SigningCert in the cluster.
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

// CABundleList is a collection of certificate authority bundles.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:compatibility-gen:level=1
type CABundleList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the certificate authority bundles in the list.
	// +required
	Items []CABundle `json:"items"`
}
