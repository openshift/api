package v1

// SecretReference identifies a Secret by its namespace and name.
type SecretReference struct {
	// namespace is the required namespace of the Secret.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Namespace string `json:"namespace"`

	// name is the required name of the Secret.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// ConfigMapReference identifies a ConfigMap by its namespace and name.
type ConfigMapReference struct {
	// namespace is the required namespace of the ConfigMap.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Namespace string `json:"namespace"`

	// name is the required name of the ConfigMap.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}

// AdditionalTrustBundleDefinitionsReference identifies a cluster-scoped additional trust bundle definition by name.
type AdditionalTrustBundleDefinitionsReference struct {
	// name is the required cluster-wide name of the additional trust bundle definition.
	// It must contain at least one character.
	// +kubebuilder:validation:MinLength=1
	// +required
	Name string `json:"name"`
}
