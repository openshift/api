package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=rotationrequests,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/3241
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1

// RotationRequest requests one rotation of platform-managed PKI material and
// retains its aggregated progress and outcome. Creating another request
// requests another rotation. The rotation orchestrator resolves the requested
// scope into a set of signers through the declared issuer edges on
// SigningCertificateDefinitions, fans the request out to one
// ChainRotation per signer, and aggregates their outcomes; per-rotation
// conditions and replacement identities are recorded on the chain rotations,
// not duplicated here. The initial implementation assumes only one rotation
// event at a time; this API does not enforce exclusivity or specify concurrent
// request handling. Deleting a request stops further orchestration and
// observation for that request through garbage collection of its chain
// rotations, but does not cancel issuance already triggered in other
// controllers.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
type RotationRequest struct {
	// TypeMeta identifies the API version and kind of this resource.
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// When omitted on creation, the request is rejected because metadata.name
	// or metadata.generateName must be provided.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required, immutable scope of this rotation.
	// +required
	// +immutable
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
	Spec *RotationRequestSpec `json:"spec,omitempty"`

	// status records aggregated rotation progress across every chain in scope.
	// When omitted, no state has been reported.
	// +optional
	Status *RotationRequestStatus `json:"status,omitempty"`
}

// RotationRequestSpec selects the scope of one rotation. The scope determines
// which signers the orchestrator fans out to ChainRotations, resolved
// through the declared issuer edges on SigningCertificateDefinitions.
// Rotation means regenerating keys and reissuing certificates; algorithms are
// configured separately through pkis.config.openshift.io.
//
// +kubebuilder:validation:XValidation:rule="self.type == 'SingleChain' ? has(self.singleChain) : !has(self.singleChain)",message="singleChain is required when type is SingleChain, and forbidden otherwise"
type RotationRequestSpec struct {
	// type is the required scope of the rotation.
	// Valid values are "All", "InternalOnly" and "SingleChain".
	// When set to All, every signer in the cluster is rotated, including
	// signers whose material is consumed externally: the orchestrator creates
	// one ChainRotation per signer, staged by declared issuer
	// relationships, and applicable predecessor signer trust is removed
	// unconditionally.
	// When set to InternalOnly, only signers whose entire declared subtree has
	// no external consumers are rotated. The internal/external determination
	// is curated platform knowledge that propagates up declared issuer edges:
	// a signer whose material, or any material derived from it through
	// declared descendants, requires external action is excluded together with
	// its ancestors and left untouched.
	// When set to SingleChain, the signer identified by the singleChain field
	// and its declared descendants are rotated. Every signer declared by a
	// SigningCertificateDefinition is fully platform-controlled, including
	// externally consumed ones, and off-platform consumers must independently
	// re-obtain material.
	// ServiceAccount keys and tokens are deferred.
	// This field is required.
	// +required
	Type RotationType `json:"type,omitempty"`

	// singleChain identifies the specific signer to rotate, together with its
	// declared descendants. It is required when type is SingleChain and
	// forbidden otherwise. When omitted, type is All or InternalOnly and no
	// specific signer is selected.
	// +optional
	SingleChain *RotationRequestSingleChain `json:"singleChain,omitempty"`
}

// RotationRequestSingleChain identifies the single signer selected for
// rotation.
type RotationRequestSingleChain struct {
	// signingCertificateDefinition references the SigningCertificateDefinition
	// whose signer, and whose declared descendants, are selected for rotation.
	// Rotating a signer whose declared issuer is not in scope leaves the issuer
	// untouched: the signer's replacement certificate is signed by the
	// issuer's live material.
	// This field is required.
	// +required
	SigningCertificateDefinition *SigningCertificateDefinitionReference `json:"signingCertificateDefinition,omitempty"`
}

// RotationType selects a rotation scope. All rotates every signer,
// InternalOnly rotates only signers whose declared subtree has no external
// consumers, and SingleChain rotates the signer identified by the singleChain
// field together with its declared descendants.
// +kubebuilder:validation:Enum=All;InternalOnly;SingleChain
type RotationType string

const (
	// RotationTypeAll rotates every signer in the cluster, including signers
	// whose material is consumed externally.
	RotationTypeAll RotationType = "All"

	// RotationTypeInternalOnly rotates only signers whose entire declared
	// subtree has no external consumers.
	RotationTypeInternalOnly RotationType = "InternalOnly"

	// RotationTypeSingleChain rotates the signer identified by
	// spec.singleChain together with its declared descendants.
	RotationTypeSingleChain RotationType = "SingleChain"
)

// RotationRequestStatus records aggregated rotation progress across every
// chain rotation in scope. It does not duplicate the per-rotation conditions
// or replacement identities recorded on ChainRotations; the fan-out
// inventory is discovered by listing ChainRotations and their parent
// references. Milestones completed before a terminal outcome are preserved.
// Condition transition times record milestone achievement and the terminal
// outcome; separate stage-start times are not retained. The controller manages
// progression, historical milestones, and terminal outcomes. The schema does
// not constrain status transitions or condition combinations, allowing
// controller implementation to evolve.
// +kubebuilder:validation:MinProperties=1
type RotationRequestStatus struct {
	// conditions are the aggregated states of individual certificate chain rotations and the current
	// Progressing condition. When omitted, the controller has not classified
	// the request. There must be between 1 and 16 conditions when present, with
	// unique types.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +openshift:compatibility-gen:level=1

// RotationRequestList is a collection of rotation requests.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
type RotationRequestList struct {
	// TypeMeta identifies the API version and kind of this list.
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// When omitted, no list resource version or pagination information is provided.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the rotation requests in the list.
	// +required
	Items []RotationRequest `json:"items"`
}
