# PKI rotation API design

## Resources and scope

The rotation API consists of two cluster-scoped resources in
`pki.openshift.io/v1`, enabled by `ClusterWideCertRotation`:

- `RotationRequest`: the user-facing request for one rotation and its
  aggregated progress. Administrators create it. Callers include
  administrators and controllers monitoring the cluster's
  `pkis.config.openshift.io` configuration.
- `ChainRotation`: the platform request for one signer's rotation and
  its progress. The rotation orchestrator creates it; the controller
  responsible for that single signer consumes it. `ChainRotation` is a
  platform primitive: end users interface with rotations only through
  `RotationRequest`, and RBAC restricts creation to platform controllers.

Creating a rotation request triggers exactly one operation. Subsequent
rotations require new resources. Both specs are immutable. Deleting a request
stops further orchestration and observation for that request, but does not
cancel issuance already triggered in other controllers.

A chain is one signer and its material: the SigningCertificateDefinition, the
CA bundles containing its trust, and the leaves it issued directly. One
`ChainRotation` rotates exactly one signer. Declared descendants of the
signer rotate through their own requests.

`SigningCertificateDefinition.spec.issuer` declares the desired-state
hierarchy: it references the SigningCertificateDefinition whose live signing
certificate is expected to issue this signer's certificate, and is omitted for
self-signed roots. Observed issuance is recorded on
`SigningCertificate.spec.issuer`. Controllers verify that observed issuance
matches the declared issuer before regenerating. The orchestrator uses these
declared edges to resolve rotation scopes, stage rotation fan-out, and detect
issuer cycles, which are refused at fan-out as terminal failure.

`RotationRequest.spec.type` selects the scope:

| Type | Scope |
| --- | --- |
| `All` | Every signer in the cluster, including signers whose material is consumed externally. |
| `InternalOnly` | Only signers whose entire declared subtree has no external consumers. |
| `SingleChain` | The signer identified by `spec.singleChain.signingCertificateDefinition` and its declared descendants. |

`singleChain` is required when `type` is `SingleChain` and forbidden
otherwise, enforced by a cross-field validation rule.

Every signer declared by a SigningCertificateDefinition is fully
platform-controlled, including signers whose material is consumed externally
(for example CSR-issued client certificates in kubeconfigs). "External" means
externally consumed, never externally controlled. Rotating an external signer
regenerates its material entirely under platform control; off-platform
consumers must independently re-obtain material, and the rotation does not
wait for them. Completion is reported plainly; there is no distinct terminal
reason or informational condition for rotations that included external
signers. User-supplied CA material in raw ConfigMaps (for example
user-ca-bundle) is never in rotation scope: it is not rooted at a
platform-managed signer, and rotation means regenerating platform-managed keys.

Which signers are internal is curated platform knowledge held by the
orchestrator. The determination is made at the finest granularity — which
signers' material requires external action — and propagates up the declared
issuer edges: a signer with any external material in its declared subtree is
external, and so are its ancestors. It is not represented in the API; a future
consumer API can take over this determination. `All` and `InternalOnly`
always resolve at least one signer in a healthy cluster; a controller that
resolves zero treats it as a bug and reports terminal failure. A `SingleChain`
request naming a SigningCertificateDefinition that does not exist is terminal
failure.

Rotation means regenerating keys and reissuing certificates. The chain
controller accepts changed thumbprints as evidence of new material. Algorithm
compliance and independent proof of key regeneration belong to other
controllers. Algorithms are configured separately through
`pkis.config.openshift.io`.

New material is relative to the beginning of the relevant rotation stage.
A change before that stage does not satisfy the requested regeneration.
The replacement signer identity and thumbprint are recorded on the chain
rotation's status after regeneration.

ServiceAccount signing keys and tokens remain part of the broader intended
capability, but their separately scoped APIs are deferred.

## Workflow and ownership

The rotation orchestrator watches `RotationRequest` objects, resolves the
requested scope into a set of signers through the declared issuer edges, and
creates one `ChainRotation` per signer, named
`<rotation-request-name>-<signing-certificate-definition-name>` and owned by
the parent request through ownerReferences. Deleting the parent
garbage-collects its chain rotations and stops their orchestration. The
orchestrator is the only creator of chain rotations; creation is restricted by
RBAC to platform controllers.

Creation is staged. The scope's roots — signers with no in-scope declared
issuer — are created immediately, and a signer's rotation is created once its
declared issuer's rotation passes `SignersRotated`. Staging makes replacement
parentage structural: a signer's replacement certificate is always issued by
its declared issuer's replacement material. Each rotation is created exactly
once; a retry is a new `RotationRequest`. Aggregated milestones are evaluated
against the scope resolved at fan-out, so request status does not depend on
creation timing.

Each chain rotation layers on existing issuance processes and triggers
regeneration. It does not own issuance and cannot assume issuers implement
cancellation, fencing, transactional execution, or generation-specific
private-key storage.

The per-signer workflow has these historical milestones:

1. The signer's replacement material generated.
2. Bundles containing its trust contain both predecessor and replacement
   trust.
3. The expanded bundles have rolled out.
4. Replacement leaves generated using the replacement signer.
5. Replacement leaves have rolled out.
6. Every declared child's rotation has terminally completed, and applicable
   predecessor signer trust is removed from the signer's bundles, including
   material left by incomplete rotations.
7. The resulting bundles have rolled out.

Rollout evidence for milestones 3, 5, and 7 is controller-defined; there is no
consumer acknowledgement API. Removing predecessor trust is unconditional for
in-scope signers: it proceeds once the platform-side milestones pass, without
waiting for off-platform consumers. Removal is per signer thumbprint, so a
bundle shared with other signers keeps their trust.

Milestone 6 gates on declared children because verification implementations
differ in chain termination: Go's verifier terminates a chain at any
certificate in the trust pool, while OpenSSL's default requires the chain to
reach a self-signed root in the trust store. Because the platform cannot know
which behavior each consumer uses, a signer's predecessor trust is treated as
load-bearing for full-chain verification of its declared children's material
until each child's rotation has fully completed; the old generation —
predecessor roots, intermediates, and leaves — is retired coherently rather
than piecemeal. The dependency is derived from declared edges and scoped
strictly to old-trust removal. It composes transitively: each rotation gates
only on its direct declared children, so a root's completion implies its
subtree's completion. A child's terminal failure fails the parent's rotation
like any other leaf. Children never wait on their parent's state beyond
creation staging.

Revoking trust means removing predecessor CA certificates from trust bundles.
It does not imply CRL/OCSP publication or private-key destruction.

The controller treats completed milestones as historical, preserving them when
later observations change.

## Rotation request

```yaml
apiVersion: pki.openshift.io/v1
kind: RotationRequest
metadata:
  name: example-rotation
spec:
  type: All
```

```yaml
apiVersion: pki.openshift.io/v1
kind: RotationRequest
metadata:
  name: example-internal-rotation
spec:
  type: InternalOnly
```

```yaml
apiVersion: pki.openshift.io/v1
kind: RotationRequest
metadata:
  name: example-chain-rotation
spec:
  type: SingleChain
  singleChain:
    signingCertificateDefinition:
      name: service-ca
```

The request's status contains aggregated conditions only. It does not
duplicate the per-rotation conditions or replacement identities recorded on
chain rotations, and it does not record the fan-out inventory; rotations are
discovered by listing `ChainRotation` objects and their parent
references.

A milestone condition is True once every chain rotation in scope has passed
it, and a True milestone is preserved when later observations change.

### Conditions and timing

Use standard `metav1.Condition` without additional message-length
restrictions.

| Type | Meaning when True |
| --- | --- |
| `Progressing` | The operation remains active, including waiting for chain rotations |
| `SignersRotated` | Every rotation in scope has replacement signer material |
| `TrustBundlesUpdated` | Bundles contain the required old and new trust for every rotation in scope |
| `TrustBundlesRolledOut` | Bundle rollout passed for every rotation in scope |
| `LeavesRotated` | Replacement leaf material observed for every rotation in scope |
| `LeavesRolledOut` | Leaf rollout passed for every rotation in scope |
| `OldTrustRemoved` | Applicable predecessor trust removed for every rotation in scope |
| `OldTrustRemovalRolledOut` | Old-trust-removal rollout passed for every rotation in scope |

`Progressing` is True while any chain rotation in scope is progressing,
including waiting and transient errors. `Progressing=False` is terminal:
reason `Completed` reports that every rotation succeeded, reason `Failed`
reports that any rotation failed. Milestones every rotation passed before a
terminal outcome are preserved; unreached milestones remain False or absent.
A missing `Progressing` condition means the controller has not classified the
request. `Unknown` does not establish activity or completion.

Milestone and terminal times come from condition `lastTransitionTime` values.
There is no separate phase or outcome enum.

Progression ordering, preservation of historical milestones, terminal
reporting, and condition combinations are controller responsibilities. The
initial schema does not enforce these through status-transition CEL rules or
status immutability, so controller implementation can evolve. The rotation
spec remains immutable.

## Chain rotation

```yaml
apiVersion: pki.openshift.io/v1
kind: ChainRotation
metadata:
  name: example-rotation-service-ca
spec:
  rotationRequest:
    name: example-rotation
  signingCertificate:
    name: service-ca-1
```

The rotation's status contains conditions and the previous and replacement
signer identities:

```text
status:
  conditions?: []metav1.Condition
  previous?:
    signingCertificate:
      name: <SigningCertificate instance name>
    thumbprint: SHA-256
  replacement?:
    signingCertificate:
      name: <SigningCertificate instance name>
    thumbprint: SHA-256
```

- `spec.rotationRequest` references the parent `RotationRequest`;
  `spec.signingCertificate` references the SigningCertificate instance being
  rotated (instances are named
  `<signing-certificate-definition-name>-<ordinal>`). Both are required.
- `previous` is the SigningCertificate instance and thumbprint being rotated
  away from; it matches the instance referenced by `spec.signingCertificate`.
  Omission means the thumbprint of the signer being rotated has not been
  observed yet.
- `replacement` is the SigningCertificate instance and thumbprint replacing
  the signer referenced by `spec.signingCertificate` and `previous`. It is
  populated after signer regeneration and identifies the desired replacement
  material for convergence. Omission means no replacement has been recorded
  yet.
- The chain controller resolves bundle observations and their constituent
  signer thumbprints to establish that the replacement material is trusted,
  and later that predecessor trust is removed. It resolves observed leaf
  certificates and their issuer identities to establish use of the replacement
  material.
- Leaf and bundle records and signer issuer thumbprints are not duplicated on
  the rotation; bundle and leaf convergence is established through the
  existing PKI observation APIs.
- Recording `previous` and `replacement` does not establish a frozen
  operation-wide inventory.

Chain-level conditions use the same types and timing rules as the request
level, scoped to one signer. `SignersRotated` covers the rotation's own signer
only. `OldTrustRemoved` and `OldTrustRemovalRolledOut` are reached only after
every declared child's rotation has terminally completed; a child's terminal
failure fails the rotation. `Progressing=False` with reason `Completed`
reports a successful rotation; reason `Failed` reports failure. The controller
defines the rollout evidence for the three `*RolledOut` milestones.

Two completions are distinct: a chain rotation completes after its own
milestones, including its gated trust removal, and the `RotationRequest`
completes when every rotation in scope fully completes.

## Bounds and compatibility

| Field | Bound |
| --- | --- |
| `RotationRequest.status`, `ChainRotation.status` | At least 1 property when present |
| `RotationRequest.status.conditions` | 1–16 when present |
| `ChainRotation.status.conditions` | 1–16 when present |
| Reference names | 1–253 characters; existing PKI reference naming rules |
| Thumbprints | Exactly 64 lowercase hexadecimal SHA-256 characters |

Condition lists are map-lists keyed by `type`. Omit a list to represent
absence instead of reporting an empty list. Omit `status` entirely to
represent no reported state; a present status must set at least one
property.

The API needs to be backportable to releases using Go versions older than
1.24. Struct-valued fields use pointers with `omitempty`, rather than
`omitzero` or value types: a nil pointer is omitted, so Go clients cannot
serialize an invalid zero-value struct object. Required fields remain required
by the API schema.

Condition types and reasons are not exported as Go constants in this
repository; the orchestrating controller implementation owns them so they can
expand, contract, or change without first updating this out-of-band
repository.

## Open questions and deferred work

### Concurrent rotations and coordination

**The initial implementation assumes one rotation event at a time. This is not
an API-enforced concurrency guarantee.**

No coordination strategy has been selected. Queuing, supersession, leases,
ownership records, fencing, serialized handoff, and best-effort checks remain
alternatives.

Unresolved questions include:

- Ordering and selection of competing requests.
- Queuing versus superseding an active request.
- Durable ownership and controller restart behavior.
- Associating regenerated material with a request when changes overlap.
- Previously triggered work during deletion or handoff.
- Delayed leaf issuance or trust removal conflicting with later rotations.
- Detection and representation of a rotation that can no longer progress.

### New definitions during rotation

Behavior when new `*Definition` objects appear during rotation is deferred.
There is no selected frozen-inventory policy. The established requirement is
that a new definition does not undo a completed progression milestone. The
milestone-6 child set is the fan-out-resolved declared children; a definition
appearing mid-rotation does not retroactively gate an in-flight rotation.

### Consumer metadata

Consumer registration and external acknowledgement APIs are deferred. Until
they exist, the internal/external distinction is curated orchestrator
knowledge, rollout evidence is controller-defined, and rotations do not wait
for off-platform consumers.

### Other deferred work

- ServiceAccount key and token APIs.
- Rollout evidence definitions for the `*RolledOut` milestones.
- Detailed progression-blocker reporting.
- Controller issuance/trigger protocols beyond the agreed observation contract.
