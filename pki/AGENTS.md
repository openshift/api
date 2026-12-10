# PKI Observation API (`pki.openshift.io/v1alpha1`)

Guidance for agents and humans working on the `pki.openshift.io` API group. The
authoritative design document lives at `pki/v1alpha1/design.md`; the repo-wide
rules (marker documentation, codegen workflow, testing) live in the root
`AGENTS.md` and apply on top of everything here.

## 1. What this group is

Phase 1 of the cluster-wide certificate rotation effort: a **pure-observation,
live-state graph** over the cluster's existing PKI. The companion controllers
(gitrepo TBD) read referenced Secrets, ConfigMaps and Nodes, verify
cryptographic trust, and report what they see — they mutate **nothing**.
`spec` contains references only. Adding actuation or management fields (key
algorithms, validity windows, rotation config, `activeThumbprint`, ...) is a
deliberate Phase-2 decision: do not add them casually, because desired
cryptographic state already has a home in the `config.openshift.io/v1alpha1`
`PKI` resource, and duplicating it here would create a false source of truth.

## 2. Topology

Ten kinds: seven namespaced (co-located with the canonical backing
Secret/ConfigMap or the fixed workload they describe) and three cluster-scoped
`Node*` kinds (anything that scales per-node):

| Kind | Scope | Backing source | Upstream edges (`spec`) | Convergence signal (`status`) |
| :--- | :--- | :--- | :--- | :--- |
| `SigningCertificate` | Namespaced | `Secret` (`tls.crt`) | optional parent `signingCertificate` | `current.thumbprint`, optional `current.signingCertificateThumbprint` |
| `CABundle` | Namespaced | `ConfigMap` (`key`) | `sources[]` (`SigningCertificate` \| `CABundle` \| `ConfigMap`) | `current.thumbprint` (canonical), `current.certificateThumbprints[]` |
| `LeafCertificate` | Namespaced | `Secret` (`TLS` \| `Kubeconfig`) | `signingCertificate` | `current.thumbprint`, `current.signingCertificateThumbprint` |
| `NodeLeafCertificate` | Cluster | Node disk (CSR-backed) | `signingCertificate`, `csr.signerName`, `nodeSelector` | the three fleet buckets |
| `SigningKey` | Namespaced | `secrets.staged` + `secrets.active` | none | `staged`/`active` thumbprints, `observedActiveThumbprints` |
| `PublicKeyBundle` | Namespaced | `ConfigMap` (one `.pub` key per data key) | `sources[]` (single `SigningKey` for now) | `current.thumbprint` (canonical), `current.publicKeyThumbprints[]` |
| `Verifier` | Namespaced | Workload runtime | `caBundles[]`, `publicKeyBundles[]` (≥1 combined) | per-bundle `observedThumbprints` |
| `NodeVerifier` | Cluster | Host / `DaemonSet` runtime | `caBundles[]`, `nodeSelector` | per-bucket `observedThumbprints`, `unobservedNodes` |
| `Presenter` | Namespaced | Workload runtime | `leafCertificates[]` | per-leaf `observedThumbprints` |
| `NodePresenter` | Cluster | `DaemonSet` runtime | `leafCertificates[]`, `nodeSelector` | per-bucket `observedThumbprints`, `unobservedNodes` |

Two trust branches converge on the verifiers: the X.509 branch
(`SigningCertificate` → `LeafCertificate` → presenters / `NodeLeafCertificate`;
`SigningCertificate` → `CABundle` [+ nested `CABundle`] → verifiers) and the
asymmetric signing-key branch (`SigningKey` → `PublicKeyBundle` → `Verifier`).
`NodeLeafCertificate` is self-presenting: there is intentionally no companion
Presenter/NodePresenter for it.

## 3. The distinct-types rule

**Every kind owns fully distinct nested types and constants.** Never share,
merge or "factor out" structurally identical types across kinds (e.g. the
namespace+name reference shapes, the thumbprint+count+sampleNodes bucket
shapes, or the enum types). Each kind's fields must remain independently
modifiable without a cross-kind API review. New shared "common" reference
types are forbidden, even though it looks repetitive — the repetition is the
design. Thumbprint fields are plain `string`s (no shared named string type),
each carrying its own `+kubebuilder:validation:XValidation` rule.

## 4. Thumbprinting standards

All thumbprints are lowercase hexadecimal SHA-256 digests, enforced by CRD
validation (exactly 64 characters, `[0-9a-f]`):

- **Certificates** (`SigningCertificate`, `LeafCertificate`): SHA-256 of the
  DER encoding of `certs[0]` in the PEM chain (never of the whole chain).
- **Keys** (`SigningKey`, `PublicKeyBundle`): SHA-256 of the public key's
  SubjectPublicKeyInfo (SPKI) DER bytes (RFC 5280). Algorithm-agnostic and
  invariant across PKCS#1 vs PKIX PEM headers.
- **Bundles** (`CABundle`, `PublicKeyBundle` canonical thumbprint): compute
  individual thumbprints (DER for certs, SPKI DER for keys) → deduplicate →
  sort lexicographically → join with `"\n"` → lowercase hex SHA-256 of the
  result. This makes the bundle thumbprint order-insensitive.

## 5. Status semantics

- `Ready: True` means only that the controller resolved `spec` references and
  parsed the backing artifact / inspected the fleet at the condition's
  `observedGeneration`. It says **nothing** about signer match, so a normal
  signer rotation never flips `Ready` to `False`.
- Signer-match convergence is reported separately: `LeafCertificate` and
  intermediate `SigningCertificate` populate
  `status.current.signingCertificateThumbprint` **only** when the artifact
  cryptographically verifies against the referenced signer's live
  `status.current` (omitted mid-rotation); `NodeLeafCertificate` partitions
  the fleet into `currentSignerNodes` / `nonCurrentSignerNodes` /
  `unobservedNodes`.
- Exclusive convergence for `Verifier`/`NodeVerifier`/`Presenter`/
  `NodePresenter` means `observedThumbprints == [target]` — a list *containing*
  the target among others is explicitly *not* converged (rolling skew
  `[old, new]` must fail the gate). The `Node*` kinds additionally require a
  single bucket for the target plus `unobservedNodes` within the Rotation
  controller's dead-node policy; nodes that could not be inspected are
  quarantined in `unobservedNodes`, never silently dropped.
- Deep-copy distributions (resourcesynccontroller copies, per-namespace
  `kube-root-ca.crt`, service-ca injections) are **never** modeled; only
  canonical source Secrets and ConfigMaps are.
- Timestamps: per-entry `lastTransitionTime` inside status lists; the only
  top-level status `lastTransitionTime` is on `NodeLeafCertificate` (most
  recent change to any fleet bucket). There is no top-level
  `status.observedGeneration` — each condition carries its own.

## 6. Feature gating & shipping

- Gate: `ClusterWideCertRotation`, registered in `features/features.go`,
  enabled in `DevPreviewNoUpgrade` and `TechPreviewNoUpgrade` (`CustomNoUpgrade`
  rides along automatically on generated manifests).
- CRD manifests are generated into
  `pki/v1alpha1/zz_generated.featuregated-crd-manifests/<plural>.pki.openshift.io/ClusterWideCertRotation.yaml`
  and `pki/v1alpha1/zz_generated.crd-manifests/0000_10_pki-operator_01_<plural>.crd.yaml`.
- Payload inclusion is wired through the `pki/v1alpha1/zz_generated.crd-manifests/*_pki-operator_*.crd*yaml`
  glob in `hack/update-payload-crds.sh`; `hack/verify-payload-crds.sh` keeps it
  in sync. The `release.openshift.io/feature-set` annotation is derived
  automatically during generation.
- All kinds are `v1alpha1` with compatibility level 4; the
  `api-approved.openshift.io` marker and the gate's enhancement PR are
  placeholders with TODO comments, replaced by the API owner at PR time.

## 7. Relationships

- The **desired-state** sibling is `config.openshift.io/v1alpha1` kind `PKI`
  (gate `ConfigurablePKI`): it says what cryptographic parameters certificates
  and keys *should* have; this group observes what the cluster *actually has*.
  Do not modify `config.openshift.io` from work on this group.
- The future **Rotation Orchestrator** (and `oc` TLS documentation tooling)
  consumes this graph as its deterministic sensor layer; rotation actuation,
  baselines and policy gates live there, not here.
- The observation controllers live outside this repository (a dedicated
  operator repo, per design.md §2.8); this repo ships only types, feature
  gate, generated artifacts and validation tests.

## 8. Dev workflow

- Fast feedback while iterating on one group:
  `make update-codegen API_GROUP_VERSIONS=pki.openshift.io/v1alpha1`
  (intentionally produces invalid OpenAPI — dev only).
- **Before finishing any change, a full `make update` is mandatory** so all
  generated files (deepcopy, swagger docs, model names, CRD manifests,
  payload copies, `features.md`, payload featuregate manifests) are
  regenerated consistently.
- Every kind must have at least one integration test suite under
  `pki/v1alpha1/tests/<plural>.pki.openshift.io/` (`hack/verify-integration-tests.sh`
  enforces presence); run them with `make -C pki/v1alpha1 test`.
- To capture real validation error strings for `expectedError` fields, put a
  `TODO` placeholder in the test and read the API server error out of the
  failing run (see `tests/README.md`).
- `make lint` (kube-api-linter) and `make verify` are the gates to green;
  field comments must document every validation marker (root `AGENTS.md`
  checklist).
