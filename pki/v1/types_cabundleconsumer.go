package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundleConsumer represents a consumer of certificate authority bundles.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1
// +kubebuilder:resource:path=cabundleconsumers,scope=Cluster
// +kubebuilder:subresource:status
type CABundleConsumer struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required desired configuration of the certificate authority bundle consumer.
	// +required
	Spec CABundleConsumerSpec `json:"spec"`

	// status is the observed state of the certificate authority bundle consumer.
	// It is optional and, when omitted, no state has been observed yet.
	// +optional
	Status CABundleConsumerStatus `json:"status,omitempty"`
}

// CABundleConsumerSpec defines the desired state of a certificate authority bundle consumer.
type CABundleConsumerSpec struct {
	// ManagedBy field indicates the controller that manages an item Job.
	// The format will be openshift.io/<foo>-controller.
	// This field is immutable.
	// +optional
	ManagedBy *string

	// caBundle references a cluster-scoped CABundleDefinition by name.
	// It is optional. When omitted, no certificate authority bundle is requested.
	// +optional
	CABundleDefinition *CABundleDefinitionReference `json:"caBundle,omitempty"`
}

// CABundleConsumerStatus defines the observed state of a certificate authority bundle consumer.
type CABundleConsumerStatus struct {
	// conditions describe the current state of the certificate authority bundle consumer.
	// It is optional and, when omitted, no conditions have been reported.
	// Each condition type may appear at most once.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// caBundles identifies the certificate authority bundles observed by the consumer.
	// It is optional. When omitted, no certificate authority bundles have been reported.
	// Each name may appear at most once.
	// +listType=map
	// +listMapKey=name
	// +optional
	CABundles []CABundleStatusReference `json:"caBundles,omitempty"`
}

// CABundleReference identifies a CABundle by name in the desired configuration.
type CABundleReference struct {
	// name is the required name of the CABundle in the cluster.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// CABundleStatusReference identifies a CABundle observed by a consumer.
type CABundleStatusReference struct {
	// name is the required name of the CABundle in the cluster.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`

	// count is the number of instances are using this CABundle.
	Count int64 `json:"count"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// CABundleConsumerList is a collection of certificate authority bundle consumers.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
// +openshift:compatibility-gen:level=1
type CABundleConsumerList struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the certificate authority bundle consumers in the list.
	// +required
	Items []CABundleConsumer `json:"items"`
}
