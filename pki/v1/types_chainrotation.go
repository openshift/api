package v1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +genclient
// +genclient:nonNamespaced
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:resource:path=chainrotations,scope=Cluster
// +kubebuilder:subresource:status
// +openshift:api-approved.openshift.io=https://github.com/openshift/api/pull/3241
// +openshift:file-pattern=cvoRunLevel=0000_10,operatorName=pki-operator,operatorOrdering=01
// +openshift:enable:FeatureGate=ClusterWideCertRotation
// +openshift:compatibility-gen:level=1

// ChainRotation requests the rotation of one platform-managed signer
// and retains its progress and outcome. It is a platform primitive created
// only by the rotation orchestrator for a parent RotationRequest — immediately
// for the scope's roots, and for a signer's declared children once the
// signer's own rotation passes its SignersRotated milestone — and is consumed
// by the controller responsible for rotating that single signer. End users
// interface with rotations only through RotationRequest.
//
// The rotation covers exactly one signer: its key and certificate are
// regenerated, the CA bundles containing its trust are expanded, the leaves it
// issued are reissued, and its predecessor trust is removed. Declared children
// of the signer are not part of this rotation; they rotate through their own
// requests. Because verification implementations differ in whether a chain may
// terminate at a non-self-signed trust anchor, predecessor trust remains
// load-bearing for full-chain verification of declared children's material
// until each child's rotation has terminally completed: the OldTrustRemoved
// milestone waits for every declared child's terminal outcome, and a child's
// terminal failure fails this rotation like any other leaf.
//
// Creating another request requests another rotation. Deleting a request stops
// further orchestration and observation for that request, but does not cancel
// issuance already triggered in other controllers.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
type ChainRotation struct {
	// TypeMeta identifies the API version and kind of this resource.
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard object's metadata.
	// When omitted on creation, the request is rejected because metadata.name
	// or metadata.generateName must be provided. The name is chosen by the
	// orchestrator; the convention is
	// <rotation-request-name>-<signing-certificate-definition-name>.
	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// spec is the required, immutable identity of the chain to rotate and the
	// parent rotation request that triggered it.
	// +required
	// +immutable
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
	Spec *ChainRotationSpec `json:"spec,omitempty"`

	// status records historical milestones and the desired replacement
	// identity for one signer. When omitted, no state has been reported.
	// +optional
	Status *ChainRotationStatus `json:"status,omitempty"`
}

// ChainRotationSpec identifies the signer to rotate and the parent
// rotation request that triggered it.
type ChainRotationSpec struct {
	// rotationRequest references the RotationRequest that triggered this chain
	// rotation. The orchestrator owns the referenced request; deleting it
	// garbage-collects this request and stops this chain's orchestration.
	// This field is required.
	// +required
	RotationRequest *RotationRequestReference `json:"rotationRequest,omitempty"`

	// signingCertificate references the SigningCertificate instance
	// this request rotates: its key and certificate are
	// regenerated, the CA bundles containing its trust are expanded, the leaves
	// it issued are reissued, and its predecessor trust is removed. When the
	// signer has a declared issuer, the replacement certificate is signed by
	// the issuer's live material.
	// This field is required.
	// +required
	SigningCertificate *SigningCertificateReference `json:"signingCertificate,omitempty"`
}

// ChainRotationStatus records historical milestones and the desired
// replacement identity for one signer. It does not declare a frozen inventory
// of bundles or leaves; bundle and leaf convergence is established through the
// existing PKI observation APIs and is not duplicated here. Milestones
// completed before a terminal outcome are preserved. Condition transition
// times record milestone achievement and the terminal outcome; separate
// stage-start times are not retained. The controller manages progression,
// historical milestones, and terminal outcomes. The schema does not constrain
// status transitions or condition combinations, allowing controller
// implementation to evolve.
// +kubebuilder:validation:MinProperties=1
type ChainRotationStatus struct {
	// conditions are the optional historical milestones and the current
	// Progressing condition. When omitted, the controller has not classified
	// the request. There must be between 1 and 16 conditions when present, with
	// unique types. Progressing=True includes waiting for rollout, transient
	// errors, and waiting for declared children's rotations. Progressing=False
	// is terminal: reason Completed reports success, reason Failed reports
	// failure; its lastTransitionTime records when the rotation terminated.
	// The milestones, in order, are SignersRotated, TrustBundlesUpdated,
	// TrustBundlesRolledOut, LeavesRotated, LeavesRolledOut, OldTrustRemoved,
	// and OldTrustRemovalRolledOut. SignersRotated covers this rotation's own
	// signer only. OldTrustRemoved and OldTrustRemovalRolledOut are reached
	// only after every declared child's rotation has terminally completed; a
	// child's terminal failure fails this rotation. The controller defines the
	// rollout evidence for the TrustBundlesRolledOut, LeavesRolledOut, and
	// OldTrustRemovalRolledOut milestones. Other condition types are permitted.
	// +optional
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=16
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// previous is the SigningCertificate and its thumbprint that is going to be rotated away from.
	// This reference will match the spec.signingCertificate value.
	// previous is optional.
	// When omitted, we have not yet observed the thumbprint of the signing certificate to rotate.
	// +optional
	Previous *SigningCertificateThumbprint `json:"previous,omitempty"`

	// replacement is the SigningCertificate and its thumbprint that is replacing the signing certificate
	// referenced in spec.signingCertificate and previous.
	// replacement is optional.
	// When omitted, we have not yet observed the replacement signing certificate.
	// +optional
	Replacement *SigningCertificateThumbprint `json:"replacement,omitempty"`
}

// SigningCertificateThumbprint is a reference to a SigningCertificate instance
// and its thumbprint. Both the reference and the thumbprint are required.
type SigningCertificateThumbprint struct {
	// signingCertificate is a reference to the SigningCertificate associated
	// with the thumbprint.
	// signingCertificate is required.
	// +required
	SigningCertificate *SigningCertificateReference `json:"signingCertificate,omitempty"`

	// thumbprint is the lowercase hexadecimal SHA-256 digest of the DER-encoded certificate.
	// Must be exactly 64 characters drawn from 0-9 and a-f.
	// thumbprint is required.
	// +required
	Thumbprint SHA256Digest `json:"thumbprint,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +openshift:compatibility-gen:level=1

// ChainRotationList is a collection of chain rotation requests.
//
// Compatibility level 1: Stable within a major release for a minimum of 12 months or 3 minor releases (whichever is longer).
type ChainRotationList struct {
	// TypeMeta identifies the API version and kind of this list.
	metav1.TypeMeta `json:",inline"`

	// metadata is the standard list's metadata.
	// When omitted, no list resource version or pagination information is provided.
	// +optional
	metav1.ListMeta `json:"metadata,omitempty"`

	// items contains the chain rotation requests in the list.
	// +required
	Items []ChainRotation `json:"items"`
}
