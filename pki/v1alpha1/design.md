# OpenShift PKI Observation API Design (`pki.openshift.io/v1alpha1`)

## 1. Executive Summary

This document defines the architecture, API primitives, and rotation orchestration assumptions for the `pki.openshift.io/v1alpha1` API suite in OpenShift.

In **Phase 1**, these 10 Custom Resource Definitions (CRDs) act strictly as a **read-only, continuous live-state observation graph** over OpenShift's existing PKI ecosystem. Primitive controllers perform **zero mutation** of cluster Secrets, ConfigMaps, or workloads. Instead, they map canonical PKI artifacts, verify cryptographic trust relationships, and report runtime convergence across control-plane and node-level workloads.

A future **Rotation Orchestrator** (and CLI tooling such as `oc` TLS documentation generators) will consume this graph as its deterministic sensor layer to drive legacy operators, enforce safe expand-and-contract barriers, and eventually migrate PKI lifecycle ownership onto these APIs without breaking schema compatibility.

---

## 2. Core Architectural Decisions

### 2.1 Pure-Observation, Live-State Model
* **No actuation or management fields in `spec`:** Fields such as `spec.config` (key algorithms, sizes, validity windows), `rotationReason`, and `activeThumbprint` are intentionally omitted in Phase 1. While legacy operators (`library-go` `certrotation`, `service-ca-operator`, KAS/KCM operators) still own key generation, putting desired cryptographic profiles in `spec` would create false sources of truth. All future management fields can be layered in as optional, backwards-compatible additions.
* **No `status.previous[]` history slices or immutable snapshot CRDs:** Every CRD tracks only current live state. Rather than minting immutable ordinal child objects (`*Definition` + `nextOrdinal` snapshots) that require garbage collection and create `CABundle` churn, the platform evaluates current state against desired state. Contraction safety is achieved through live-state set computation (`Actual - Desired`) and pre-rotation baselines recorded in the future Rotation controller's status.

### 2.2 Hybrid Namespace & Cluster Scope
The 10 CRDs are partitioned by **operational cardinality**, not arbitrarily:
* **7 Namespaced CRDs** (`SigningCertificate`, `CABundle`, `LeafCertificate`, `SigningKey`, `PublicKeyBundle`, `Verifier`, `Presenter`): Co-located with their canonical backing `Secret`/`ConfigMap` or fixed/low-cardinality workload (`StaticPod`, `Deployment`, `StatefulSet`). Preserves namespace RBAC/ownership boundaries and avoids globally unique naming collisions across platform operators.
* **3 Cluster-Scoped `Node*` CRDs** (`NodeLeafCertificate`, `NodeVerifier`, `NodePresenter`): Model anything scaling per-node—both host daemons (`kubelet`, `cri-o`, host IPsec) and per-node `DaemonSet`s (`ovnkube-node`, `node-exporter`, `machine-config-daemon`). All three share `spec.nodeSelector` and O(1) fleet aggregation (`nodeCount`, bounded `sampleNodes[]`, and top-level `unobservedNodes`) so the Rotation controller can apply one uniform dead-node policy across the entire fleet.

### 2.3 Canonical Sources Only (No Distribution Copies)
Only canonical source `Secret`s and `ConfigMap`s are modeled. Synced copies created by `resourcesynccontroller`, `service-ca` injectors, and per-namespace `kube-root-ca.crt` ConfigMaps are excluded. Modeling distribution copies turns a ~60–100 object cluster PKI graph into thousands of objects on multi-tenant clusters without adding verification fidelity.

### 2.4 Explicit Forward Graph Edges
Trust relationships are declared explicitly in `spec` (`CABundle.spec.sources[]`, `PublicKeyBundle.spec.sources[]`, `signingCertificate`, `caBundles[]`, `publicKeyBundles[]`, `leafCertificates[]`) rather than reverse-engineered from `ConfigMap` bytes. This guarantees deterministic topology traversal for contraction safety checks and automated `oc` documentation generation, and handles user-supplied CAs cleanly.

### 2.5 Separated Observation Health vs. Signer-Match Convergence
Because `status.previous[]` is omitted, a signer rotation (`S1 -> S2`) immediately changes `SigningCertificate.status.current` to `S2` while existing leaves are still validly signed by `S1`. To prevent normal rotations from triggering false-positive cluster-wide alerts:
* **`Ready: True`** means the controller successfully resolved `spec` references and parsed the backing artifact/fleet state.
* **Signer-match confirmation** is reported separately: `LeafCertificate` and intermediate `SigningCertificate` populate `status.current.signingCertificateThumbprint` *only* when cryptographically verified against the referenced signer's live `status.current` (omitting it otherwise). `NodeLeafCertificate` partitions inspected nodes into `currentSignerNodes` (tagged with the verified signer thumbprint) and `nonCurrentSignerNodes`.

### 2.6 Unified Consumer APIs
`Verifier`, `NodeVerifier`, `Presenter`, and `NodePresenter` model **workload identity**, not reload mechanics. Whether a component uses hot-reload, `StaticPod` revision rollouts, or MCO node reboots is encapsulated inside internal controller implementations so the API never breaks when a component upgrades its reload mechanism.

### 2.7 Cryptographic Thumbprinting Standards
All thumbprints are lowercase hexadecimal SHA-256 digests:
* **X.509 Certificate (`SigningCertificate`, `LeafCertificate`):** SHA-256 of the DER-encoded `certs[0]` in the PEM chain.
* **Asymmetric Public/Private Key (`SigningKey`, `PublicKeyBundle`):** SHA-256 of the public key's SubjectPublicKeyInfo (SPKI) DER bytes (RFC 5280). Algorithm-agnostic across RSA, ECDSA, Ed25519, and post-quantum algorithms (e.g., ML-DSA), and invariant across PKCS#1 vs. PKIX PEM block headers.
* **Canonical Bundle (`CABundle`, `PublicKeyBundle`):** Compute individual lowercase hex SHA-256 thumbprints (DER for certs, SPKI DER for public keys) $\rightarrow$ deduplicate $\rightarrow$ sort lexicographically $\rightarrow$ join with `"\n"` $\rightarrow$ lowercase hex SHA-256.

### 2.8 Implementation & Testing Assumptions
* **Centralized Inspection Binary:** Phase 1 runs as a single lightweight binary (e.g., `openshift-payload-certificate-inspection-operator`) using scoped single-item field-selector watches per referenced `Secret`/`ConfigMap` rather than cluster-wide informers.
* **Server-Side Apply & Fixture Testing:** Controllers use `ApplyStatus` and are validated with declarative directory-fixture integration tests backed by structural cert/key/bundle matchers.

---

## 3. API Topology & Relationship Graph

The 10 CRDs form two parallel trust branches converging on `Verifier` / `NodeVerifier`:

```text
X.509 Trust Branch:
  SigningCertificate (root)
        ▲
        │ (optional parent ref)
  SigningCertificate (intermediate) ◄── LeafCertificate ◄── Presenter / NodePresenter
        ▲                           ◄── NodeLeafCertificate (cluster-scoped, self-presenting)
        │
     CABundle (source) ◄── CABundle (aggregator) ◄── Verifier / NodeVerifier

Asymmetric Signing Key Branch (ServiceAccount Tokens):
  SigningKey (staged + active) ◄── PublicKeyBundle ◄── Verifier
```

### Summary of All 10 Primitives

| CRD | Scope | Backing Source | Upstream Graph Edges (`spec`) | Primary Convergence Signal (`status`) |
| :--- | :--- | :--- | :--- | :--- |
| **`SigningCertificate`** | Namespaced | `Secret` (`tls.crt`) | Optional parent `signingCertificate` | `current.thumbprint`, optional `current.signingCertificateThumbprint`, `Ready: True` (includes split-signer rollout) |
| **`CABundle`** | Namespaced | `ConfigMap` (`key`) | `sources[]` (`SigningCertificate` \| `CABundle` \| `ConfigMap`) | `current.thumbprint` (canonical), `certificateThumbprints[]`, `Ready: True` |
| **`LeafCertificate`** | Namespaced | `Secret` (`TLS` \| `Kubeconfig`) | `signingCertificate` | `current.thumbprint`, `current.signingCertificateThumbprint == S2`, `Ready: True` |
| **`NodeLeafCertificate`** | Cluster | Node disk (CSR-backed) | `signingCertificate`, `csr.signerName`, `nodeSelector` | `currentSignerNodes.signingCertificateThumbprint == S2`, `nonCurrentSignerNodes.nodeCount == 0`, `unobservedNodes` policy, `Ready: True` |
| **`SigningKey`** | Namespaced | `secrets.staged` + `secrets.active` | None | `staged.thumbprint`, `active.thumbprint`, `observedActiveThumbprints == [K2]`, `Ready: True` |
| **`PublicKeyBundle`** | Namespaced | `ConfigMap` (`.pub` keys) | `sources[]` (single `SigningKey` ref initially) | `current.thumbprint` (canonical), `publicKeyThumbprints[]`, `Ready: True` |
| **`Verifier`** | Namespaced | Workload runtime | `caBundles[]`, `publicKeyBundles[]` ($\ge 1$ combined) | Per-bundle `observedThumbprints == [targetHash]`, `Ready: True` |
| **`NodeVerifier`** | Cluster | Host / `DaemonSet` runtime | `caBundles[]`, `nodeSelector` | Single `observedThumbprints` bucket for `targetHash`, `unobservedNodes` policy, `Ready: True` |
| **`Presenter`** | Namespaced | Workload runtime | `leafCertificates[]` | Per-leaf `observedThumbprints == [targetLeaf]`, `Ready: True` |
| **`NodePresenter`** | Cluster | `DaemonSet` runtime | `leafCertificates[]`, `nodeSelector` | Single `observedThumbprints` bucket for `targetLeaf`, `unobservedNodes` policy, `Ready: True` |

---

## 4. Rotation Orchestration Model & Scenarios

Because the 10 primitives are read-only, the future **Rotation Controller** owns all actuation (driving legacy operators, Secrets, or ConfigMaps) and uses these CRDs strictly as its topology and convergence sensors.

### 4.1 Core Orchestration Invariants
1. **Level-Triggered Baselines (Never Edge-Triggered):** Before actuating any rotation, the Rotation controller persists the pre-rotation `baselineThumbprint` (`S1`, `L1`, or `K1`) in `Rotation.status`. Convergence is always checked via level-triggered state comparison (`current.thumbprint != baseline`), making the controller resilient to restarts.
2. **Split-Signer Rollout Gate:** For signers with separate signing workloads (`csr-signer` in `kube-controller-manager`, `service-ca`), `SigningCertificate.status.current` updates as soon as the `Secret` changes so trust expansion can run in parallel, while `Ready` stays `False` (`SignerRolloutInProgress`) until all signing replicas load `S2`. Leaf rotation must wait for **both** trust convergence **and** `SigningCertificate` `Ready: True`.
3. **Exclusive Convergence:** A `Verifier` or `Presenter` is converged to target `T` **only** when `observedThumbprints == [T]` (not merely *contains* `T`, which would pass during rolling skew `[T_old, T_new]`). Cluster-scoped `Node*` CRDs require a single bucket for `T` plus `unobservedNodes` within the Rotation's dead-node policy.
4. **Safe Shared-Bundle Contraction:** `CABundle`s are append-only during expansion. To drop stale certs without breaking concurrent rotations on shared bundles (e.g., `client-ca` aggregating multiple signers), the Rotation controller either **(a)** surgically removes only its recorded `baselineThumbprint` (`S1`), or **(b)** runs a full `Actual - Desired` sweep only when *every* upstream `SigningCertificate` source is idle and 100% of its leaves have converged to `current`.
5. **`PublicKeyBundle` Desired-Set Rule:** The live desired set for a `PublicKeyBundle` is always `union(SigningKey.status.staged, SigningKey.status.active)`. While `K2` is staged (`staged=K2, active=K1`), both keys are retained; once promoted (`staged=K2, active=K2`), the union collapses to `{K2}` so `K1.pub` is cleanly identified as stale.

---

### 4.2 Scenario 1: Standard Signer Rotation (`S1 -> S2`)
1. **Baseline:** Record `baselineThumbprint: S1` from `SigningCertificate.status.current` in `Rotation.status`.
2. **Actuate Signer:** Trigger legacy rotation of the signer `Secret`. Wait until `SigningCertificate.status.current.thumbprint != S1` (`S2`), and validate cryptographic constraints (algorithm, key size, validity) against the backing `Secret`.
3. **Trust Expansion:** Wait until `S2` appears in `status.current.certificateThumbprints[]` of every downstream `CABundle` (walking `spec.sources[]` transitively), and every `Verifier` / `NodeVerifier` referencing those bundles converges exclusively onto `[CABundle.status.current.thumbprint]`.
4. **Signer Rollout Gate:** Confirm `SigningCertificate` reports `Ready: True` (all split-signer replicas loaded `S2`).
5. **Leaf Rotation:** Trigger rotation of all downstream `LeafCertificate`s and `NodeLeafCertificate`s. Wait until:
   * Every `LeafCertificate` reports `Ready: True`, `current.signingCertificateThumbprint == S2`, and passes Secret constraint checks.
   * Every `Presenter` / `NodePresenter` converges exclusively onto `[LeafCertificate.status.current.thumbprint]`.
   * Every `NodeLeafCertificate` reports `Ready: True`, `currentSignerNodes.signingCertificateThumbprint == S2`, `nonCurrentSignerNodes.nodeCount == 0`, and `unobservedNodes` within policy.
6. **Trust Contraction:** Mutate downstream `CABundle` `ConfigMap`s to strip `S1` (per Invariant 4), then wait for all `Verifier` / `NodeVerifier` CRs to converge exclusively onto the contracted bundle thumbprints.

### 4.3 Scenario 2: Root $\rightarrow$ Intermediate $\rightarrow$ Leaf Rotation (`R1 -> R2`, `I1 -> I2`, `L1 -> L2`)
1. **Rotate Root (`R1 -> R2`):** Execute Steps 1–4 of Scenario 1 for the root `SigningCertificate` (`R2` propagated to all `CABundle`s and `Verifier`s; root `Ready: True`).
2. **Rotate Intermediate (`I1 -> I2`):** Trigger intermediate rotation. Wait until intermediate `SigningCertificate` reports `Ready: True`, `current.thumbprint != I1` (`I2`), and `current.signingCertificateThumbprint == R2`. Wait for `I2` trust expansion across `CABundle`s and `Verifier`s.
3. **Rotate Leaves (`L1 -> L2`):** Rotate all leaves under the intermediate until `LeafCertificate`s / `NodeLeafCertificate`s verify against `I2` and all `Presenter`s / `NodePresenter`s converge exclusively.
4. **Contract:** Strip both `R1` and `I1` from `CABundle`s and wait for `Verifier` / `NodeVerifier` convergence.

### 4.4 Scenario 3: Leaf-Certificate-Only Rotation (`L1 -> L2` under unchanged `S1`)
1. **Baseline:** Record `baselineThumbprint: L1` from `LeafCertificate.status.current` in `Rotation.status`; confirm `SigningCertificate` is `S1`.
2. **Actuate Leaf:** Trigger leaf rotation. Wait until `LeafCertificate.status.current.thumbprint != L1` (`L2`), `current.signingCertificateThumbprint == S1`, `Ready: True`, and Secret constraints pass.
3. **Presenter Convergence:** Wait until all `Presenter` / `NodePresenter` CRs referencing the leaf converge exclusively onto `[L2]`.
4. **Complete:** No `CABundle` or `Verifier` changes occur.
*(Note: For leaf-only rotations on `NodeLeafCertificate` under an unchanged signer `S1`, `currentSignerNodes.signingCertificateThumbprint` remains `S1` throughout. Supporting fleet-wide leaf-only rotations without rotating `csr-signer` later would require adding one O(1) read-only field such as `oldestCertificateNotBefore` to `NodeLeafCertificate.status`.)*

### 4.5 Scenario 4: Asymmetric `SigningKey` Rotation (`K1 -> K2` for SA Tokens)
1. **Baseline:** Record `baselineThumbprint: K1` from `SigningKey.status.active` in `Rotation.status`.
2. **Stage New Key:** Trigger key generation into `spec.secrets.staged`. Wait until `SigningKey.status.staged.thumbprint != K1` (`K2`) and validate key constraints on the staged `Secret`. (`status.active` and `observedActiveThumbprints` remain `K1`.)
3. **Public Key Expansion:** Wait until `K2` appears in `PublicKeyBundle.status.current.publicKeyThumbprints[]` and every `Verifier` referencing that bundle converges exclusively onto `[PublicKeyBundle.status.current.thumbprint]` (plus any external OIDC/STS sync gate).
4. **Promote Active Key:** Promote `K2` to `spec.secrets.active`. Wait until `SigningKey` reports `status.active.thumbprint == K2`, `observedActiveThumbprints == [K2]`, and `Ready: True`.
5. **Contraction Policy Gate:** Because Kubernetes cannot observe all external consumers of legacy or bound SA tokens, wait for required policy gates (legacy `kubernetes.io/service-account-token` Secret regeneration, kubelet token-projection soak window / node ripple-restart, and/or explicit user acknowledgement).
6. **Contract `PublicKeyBundle`:** Recompute from live `SigningKey` state (`union(staged, active) = {K2}`), remove `K1.pub` from `PublicKeyBundle.spec.configMap`, and wait for `Verifier`s to converge exclusively.

---

## 5. API Reference (All 10 CRDs)

All CRDs live in `apiVersion: pki.openshift.io/v1alpha1`. All `conditions[]` follow standard Kubernetes `metav1.Condition` semantics (`listType=map`, `listMapKey=type`) with a single `Ready` condition carrying `observedGeneration` (no top-level `status.observedGeneration`).

---

### 5.1 `SigningCertificate` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: SigningCertificate
metadata:
  namespace: openshift-kube-controller-manager-operator
  name: csr-signer
spec:
  # secret identifies the canonical backing Secret in the same namespace that holds
  # this signing certificate (always read from the standard TLS key, e.g. tls.crt).
  # Synced copies created by resourcesynccontroller are not modeled.
  # Required.
  secret:
    # name is the metadata.name of the same-namespace Secret.
    # Required.
    name: csr-signer

  # signingCertificate optionally references the parent SigningCertificate CR that
  # issues this certificate when modeling an intermediate signer (e.g., csr-signer
  # issued by csr-signer-signer). Omit for root / self-signed signers.
  # Cross-namespace references are supported and must target the canonical parent CR.
  # Optional.
  signingCertificate:
    # namespace is the metadata.namespace of the parent SigningCertificate CR.
    # Optional; defaults to this CR's metadata.namespace when omitted.
    namespace: openshift-kube-controller-manager-operator
    # name is the metadata.name of the parent SigningCertificate CR.
    # Required when signingCertificate is specified.
    name: csr-signer-signer

status:
  # current reflects the live signing certificate currently stored in spec.secret.
  # Updated immediately when spec.secret changes (even while a split signing
  # workload is still rolling out) so downstream trust propagation can proceed
  # in parallel with signer rollout.
  # Optional (omitted until the backing Secret is first observed).
  current:
    # thumbprint is the lowercase hex SHA-256 hash of the DER-encoded active signing
    # certificate (always computed over certs[0] in the PEM chain).
    thumbprint: <sha256-der-s2>

    # signingCertificateThumbprint is the lowercase hex SHA-256 DER thumbprint of
    # spec.signingCertificate's status.current certificate, populated ONLY for
    # intermediate signers AND ONLY when this certificate cryptographically verifies
    # against that live current parent.
    # Omitted for root signers or mid-rotation while still signed by a prior parent;
    # omitting this field does NOT flip Ready to "False".
    signingCertificateThumbprint: <sha256-der-root-r2>

    # lastTransitionTime is the RFC 3339 timestamp of the most recent change to
    # current.thumbprint or current.signingCertificateThumbprint.
    lastTransitionTime: "2026-12-10T14:00:00Z"

  conditions:
    - type: Ready
      # "True" means:
      #   1. spec.secret was read and parsed at observedGeneration,
      #   2. if intermediate, spec.signingCertificate was resolved and readable, and
      #   3. for split signers (e.g., csr-signer in kube-controller-manager or
      #      service-ca), all active signing replicas loaded status.current.thumbprint.
      # Holds "False" (reason: SignerRolloutInProgress) while signing replicas are
      # still converging onto status.current.thumbprint.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, SecretNotFound, InvalidCertificate,
      # SigningCertificateNotFound, SignerRolloutInProgress.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:00:00Z"
```

---

### 5.2 `CABundle` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: CABundle
metadata:
  namespace: openshift-kube-apiserver
  name: client-ca
spec:
  # configMap identifies the canonical backing ConfigMap in the same namespace
  # holding the PEM-encoded CA certificate bundle.
  # Synced copies (e.g., resourcesynccontroller, per-namespace kube-root-ca.crt)
  # are not modeled.
  # Required.
  configMap:
    # name is the metadata.name of the same-namespace ConfigMap.
    # Required.
    name: client-ca
    # key is the ConfigMap data key holding the PEM bundle (typically "ca-bundle.crt").
    # Required.
    key: ca-bundle.crt

  # sources explicitly declares the upstream trust inputs coalesced into
  # spec.configMap. Supports composable aggregation (SigningCertificates, nested
  # CABundles, and raw ConfigMaps for user-supplied CAs like user-ca-bundle).
  # Required; minItems: 1.
  sources:
    - # type is a discriminated union: "SigningCertificate" | "CABundle" | "ConfigMap".
      type: SigningCertificate
      # signingCertificate is required when type == "SigningCertificate".
      signingCertificate:
        # namespace defaults to this CR's metadata.namespace when omitted.
        namespace: openshift-kube-controller-manager-operator
        name: csr-signer
    - type: CABundle
      # caBundle is required when type == "CABundle".
      caBundle:
        namespace: openshift-kube-apiserver-operator
        name: admin-kubeconfig-client-ca
    - type: ConfigMap
      # configMap is required when type == "ConfigMap" (for unmanaged/user CAs).
      configMap:
        namespace: openshift-config
        name: user-ca-bundle
        key: ca-bundle.crt

status:
  # current reflects the live CA bundle observed in spec.configMap.
  # Optional (omitted until the backing ConfigMap is first observed).
  current:
    # thumbprint is the canonical lowercase hex SHA-256 hash of the sorted,
    # deduplicated DER SHA-256 certificate thumbprints joined with "\n".
    thumbprint: <canonical-ca-bundle-sha256>

    # certificateThumbprints is the sorted, deduplicated list of lowercase hex
    # SHA-256 DER thumbprints of all certificates currently present in spec.configMap.
    # CRD markers: listType=set.
    certificateThumbprints:
      - <sha256-der-s1>
      - <sha256-der-s2>

    # lastTransitionTime is the RFC 3339 timestamp of the most recent change to
    # current.thumbprint.
    lastTransitionTime: "2026-12-10T14:05:00Z"

  conditions:
    - type: Ready
      # "True" means spec.configMap was successfully read and parsed at
      # observedGeneration.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ConfigMapNotFound, KeyNotFound, InvalidBundle.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:05:00Z"
```

---

### 5.3 `LeafCertificate` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: LeafCertificate
metadata:
  namespace: openshift-monitoring
  name: prometheus-k8s-tls
spec:
  # signingCertificate references the canonical SigningCertificate CR that issues
  # this leaf certificate. Cross-namespace references are supported.
  # Required.
  signingCertificate:
    # namespace defaults to this CR's metadata.namespace when omitted.
    namespace: openshift-service-ca
    name: signing-key

  # secret identifies the canonical backing Secret in the same namespace holding
  # this leaf certificate.
  # Required.
  secret:
    name: prometheus-k8s-tls
    # type is a discriminated union: "TLS" | "Kubeconfig".
    #   - TLS: reads PEM chain from "tls.crt".
    #   - Kubeconfig: parses kubeconfig at kubeconfig.key and reads client-certificate-data.
    # Required.
    type: TLS
    # kubeconfig is required when type == "Kubeconfig"; forbidden when type == "TLS".
    # kubeconfig:
    #   key: kubeconfig

status:
  # current reflects the live leaf certificate stored in spec.secret.
  # Optional (omitted until the backing Secret is first observed).
  current:
    # thumbprint is the lowercase hex SHA-256 DER hash of certs[0] in spec.secret.
    thumbprint: <sha256-der-l2>

    # signingCertificateThumbprint is the lowercase hex SHA-256 DER thumbprint of
    # spec.signingCertificate's status.current certificate, populated ONLY when
    # this leaf cryptographically verifies against that live current signer.
    # Omitted mid-rotation while still signed by a prior signer; omitting it does
    # NOT flip Ready to "False".
    signingCertificateThumbprint: <sha256-der-s2>

    # lastTransitionTime is the RFC 3339 timestamp of the most recent change to
    # current.thumbprint or current.signingCertificateThumbprint.
    lastTransitionTime: "2026-12-10T14:15:00Z"

  conditions:
    - type: Ready
      # "True" means spec.secret was read/parsed and spec.signingCertificate was
      # resolved/readable at observedGeneration. Separated from signer-match status.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, SecretNotFound, InvalidCertificate,
      # SigningCertificateNotFound.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:15:00Z"
```

---

### 5.4 `NodeLeafCertificate` (Cluster-Scoped)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: NodeLeafCertificate
metadata:
  # Cluster-scoped. Models per-node CSR-backed unique leaf certificates
  # (e.g., kubelet serving/client certs, OVN-Kubernetes IPsec certs).
  # Self-presenting: no companion Presenter or NodePresenter CR is needed.
  name: kubelet-serving
spec:
  # signingCertificate references the canonical SigningCertificate CR issuing
  # these per-node certificates.
  # Required.
  signingCertificate:
    # namespace is required (NodeLeafCertificate is cluster-scoped).
    namespace: openshift-kube-controller-manager-operator
    name: csr-signer

  # csr identifies the Kubernetes CSR workflow minting these certificates.
  # Required.
  csr:
    # signerName is the exact Kubernetes CSR spec.signerName.
    # Required.
    signerName: kubernetes.io/kubelet-serving

  # nodeSelector optionally selects the subset of Nodes expected to hold this
  # certificate. When omitted, all Nodes in the cluster are expected.
  # Optional.
  # nodeSelector:
  #   matchLabels:
  #     kubernetes.io/os: linux

status:
  # Fleet state is partitioned into three mutually exclusive O(1) buckets across
  # all Nodes matching spec.nodeSelector.

  # currentSignerNodes summarizes matching Nodes whose active leaf certificate
  # cryptographically verified against SigningCertificate.status.current.
  currentSignerNodes:
    # signingCertificateThumbprint records the exact SigningCertificate.status.current
    # thumbprint verified against (prevents stale-status races right after S1 -> S2).
    signingCertificateThumbprint: <sha256-der-s2>
    nodeCount: 246
    # Optional bounded list (e.g., max 10) of Node names.
    # sampleNodes: []

  # nonCurrentSignerNodes summarizes inspected Nodes whose active certificate did
  # NOT verify against currentSignerNodes.signingCertificateThumbprint (e.g., Nodes
  # still holding S1 certs mid-rotation). Fails closed during contraction.
  nonCurrentSignerNodes:
    nodeCount: 3
    sampleNodes: ["worker-12", "worker-41", "worker-88"]

  # unobservedNodes summarizes matching Nodes whose certificate could not be
  # inspected (e.g., NotReady or unreachable Nodes).
  unobservedNodes:
    nodeCount: 1
    sampleNodes: ["worker-99"]

  # lastTransitionTime is the RFC 3339 timestamp of the most recent change to
  # any of the three fleet buckets.
  lastTransitionTime: "2026-12-10T14:25:00Z"

  conditions:
    - type: Ready
      # "True" means spec.signingCertificate was resolved/readable at
      # observedGeneration and fleet inspection completed. Lagging or offline Nodes
      # are reported via nonCurrentSignerNodes and unobservedNodes.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, SigningCertificateNotFound, ObservationFailed.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:25:00Z"
```

---

### 5.5 `SigningKey` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: SigningKey
metadata:
  namespace: openshift-kube-apiserver-operator
  name: bound-service-account-signing-key
spec:
  # secrets identifies the canonical staged and active Secrets for this raw
  # asymmetric signing key (e.g., bound or legacy ServiceAccount token signing keys).
  # Cross-namespace references are supported; synced operand copies are not modeled.
  # Required.
  secrets:
    # staged references the Secret where newly generated private keys are staged
    # before promotion.
    # Required.
    staged:
      # namespace defaults to this CR's metadata.namespace when omitted.
      namespace: openshift-kube-apiserver-operator
      name: next-bound-service-account-signing-key
      # key is required because raw asymmetric signing keys have no standard Secret key.
      key: service-account.key

    # active references the canonical Secret promoted for live signing after all
    # downstream PublicKeyBundle Verifiers trust the staged public key.
    # Required.
    active:
      namespace: openshift-kube-apiserver
      name: bound-service-account-signing-key
      key: service-account.key

status:
  # staged reflects the live private key currently stored in spec.secrets.staged.
  # Desired PublicKeyBundle key set is always union(staged.thumbprint, active.thumbprint).
  staged:
    # thumbprint is the lowercase hex SHA-256 hash of the derived public key's
    # SubjectPublicKeyInfo (SPKI) DER bytes (RFC 5280).
    thumbprint: <sha256-spki-k2>
    lastTransitionTime: "2026-12-10T14:00:00Z"

  # active reflects the live private key currently stored in spec.secrets.active.
  active:
    thumbprint: <sha256-spki-k1>
    lastTransitionTime: "2026-12-10T10:00:00Z"

  # observedActiveThumbprints is a sorted, deduplicated list of SPKI DER thumbprints
  # currently loaded in memory across all running replicas of the signing workload.
  #   - Staged only: staged=K2, active=K1, observedActiveThumbprints=[K1]
  #   - Promoting:   staged=K2, active=K2, observedActiveThumbprints=[K1, K2]
  #   - Converged:   staged=K2, active=K2, observedActiveThumbprints=[K2] (Ready=True)
  # CRD markers: optional, listType=set.
  observedActiveThumbprints:
    - <sha256-spki-k1>

  conditions:
    - type: Ready
      # "True" means both Secrets were read/parsed at observedGeneration AND all
      # active signing replicas converged onto status.active.thumbprint.
      # Holds "False" (reason: SignerRolloutInProgress) during active-key rollout.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, SecretNotFound, InvalidKey, SignerRolloutInProgress.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:00:00Z"
```

---

### 5.6 `PublicKeyBundle` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: PublicKeyBundle
metadata:
  namespace: openshift-kube-apiserver-operator
  name: bound-sa-token-signing-certs
spec:
  # configMap identifies the canonical backing ConfigMap in the same namespace
  # holding one PEM-encoded public key per data key (e.g., service-account-001.pub).
  # Required.
  configMap:
    name: bound-sa-token-signing-certs

  # sources lists the inputs coalesced into spec.configMap.
  # Extensible discriminated union mirroring CABundle.spec.sources; initially
  # constrained via CRD validation to minItems: 1, maxItems: 1, and type: SigningKey.
  # Required.
  sources:
    - type: SigningKey
      signingKey:
        # namespace defaults to this CR's metadata.namespace when omitted.
        namespace: openshift-kube-apiserver-operator
        name: bound-service-account-signing-key

status:
  # current reflects the live public keys observed across all keys in spec.configMap.
  current:
    # thumbprint is the canonical lowercase hex SHA-256 hash of the sorted,
    # deduplicated SPKI DER thumbprints joined with "\n".
    thumbprint: <canonical-pk-bundle-sha256>

    # publicKeyThumbprints is the sorted, deduplicated list of lowercase hex
    # SHA-256 SPKI DER thumbprints currently present across spec.configMap.
    # CRD markers: listType=set.
    publicKeyThumbprints:
      - <sha256-spki-k1>
      - <sha256-spki-k2>

    lastTransitionTime: "2026-12-10T14:05:00Z"

  conditions:
    - type: Ready
      # "True" means spec.configMap was successfully read and all public keys
      # parsed into SPKI DER at observedGeneration.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ConfigMapNotFound, InvalidPublicKey.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:05:00Z"
```

---

### 5.7 `Verifier` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: Verifier
metadata:
  # Together, metadata.namespace and metadata.name identify the fixed/low-cardinality
  # verifying workload (StaticPod, Deployment, StatefulSet).
  namespace: openshift-kube-apiserver
  name: kube-apiserver
spec:
  # CEL validation rule: caBundles and publicKeyBundles are individually optional,
  # but at least one entry must be present across the two lists combined.
  # References must target canonical source/aggregator CRs.

  # caBundles lists canonical CABundles used for X.509 TLS verification.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  caBundles:
    - # namespace is required (even if equal to metadata.namespace) for listMapKey.
      namespace: openshift-kube-apiserver
      name: client-ca
    - namespace: openshift-service-ca
      name: signing-cabundle

  # publicKeyBundles lists canonical PublicKeyBundles used for asymmetric token
  # signature verification.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  publicKeyBundles:
    - namespace: openshift-kube-apiserver-operator
      name: bound-sa-token-signing-certs
    - namespace: openshift-kube-controller-manager-operator
      name: sa-token-signing-certs

status:
  # caBundles reports runtime trust state across all replicas for each CABundle.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  caBundles:
    - namespace: openshift-kube-apiserver
      name: client-ca
      # Sorted, deduplicated canonical CABundle thumbprints active across all
      # running replicas. Converged to target H when observedThumbprints == [H].
      observedThumbprints:
        - <canonical-ca-bundle-sha256>
      lastTransitionTime: "2026-12-10T14:05:00Z"
    - namespace: openshift-service-ca
      name: signing-cabundle
      observedThumbprints:
        - <canonical-ca-bundle-sha256>
      lastTransitionTime: "2026-12-10T14:05:00Z"

  # publicKeyBundles reports runtime trust state across all replicas for each
  # PublicKeyBundle.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  publicKeyBundles:
    - namespace: openshift-kube-apiserver-operator
      name: bound-sa-token-signing-certs
      # Converged to target H when observedThumbprints == [H].
      observedThumbprints:
        - <canonical-pk-bundle-sha256>
      lastTransitionTime: "2026-12-10T14:05:00Z"
    - namespace: openshift-kube-controller-manager-operator
      name: sa-token-signing-certs
      observedThumbprints:
        - <canonical-pk-bundle-sha256>
      lastTransitionTime: "2026-12-10T14:05:00Z"

  conditions:
    - type: Ready
      # "True" means all replicas of this verifier were successfully inspected for
      # every referenced bundle at observedGeneration.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ObservationFailed, InstancesUnavailable.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:05:00Z"
```

---

### 5.8 `NodeVerifier` (Cluster-Scoped)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: NodeVerifier
metadata:
  # Cluster-scoped. Covers host daemons (kubelet, cri-o, host IPsec) and per-node
  # DaemonSets (ovnkube-node, machine-config-daemon).
  name: kubelet
spec:
  # nodeSelector optionally selects the subset of Nodes expected to hold these
  # trust bundles. When omitted, all Nodes in the cluster are expected.
  # Optional.
  # nodeSelector:
  #   matchLabels:
  #     kubernetes.io/os: linux

  # caBundles lists canonical CABundles verified on each matching Node.
  # CRD markers: required, minItems: 1, listType=map, listMapKey=[namespace, name].
  caBundles:
    - namespace: openshift-kube-apiserver-operator
      name: kube-apiserver-to-kubelet-client-ca
    - namespace: openshift-kube-apiserver-operator
      name: kube-apiserver-complete-server-ca

status:
  # caBundles reports O(1) fleet-aggregated trust state for each CABundle.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  caBundles:
    - namespace: openshift-kube-apiserver-operator
      name: kube-apiserver-to-kubelet-client-ca
      # Aggregated by canonical CABundle thumbprint across inspected Nodes.
      # Converged to target H when this has a single entry for H and
      # unobservedNodes satisfies policy.
      observedThumbprints:
        - thumbprint: <canonical-ca-bundle-sha256-h2>
          nodeCount: 246
        - thumbprint: <canonical-ca-bundle-sha256-h1>
          nodeCount: 3
          sampleNodes: ["worker-12", "worker-41", "worker-88"]
      lastTransitionTime: "2026-12-10T14:30:00Z"
    - namespace: openshift-kube-apiserver-operator
      name: kube-apiserver-complete-server-ca
      observedThumbprints:
        - thumbprint: <canonical-ca-bundle-sha256-h2>
          nodeCount: 249
      lastTransitionTime: "2026-12-10T14:30:00Z"

  # unobservedNodes summarizes matching Nodes whose trust state could not be
  # inspected (e.g., NotReady or unreachable Nodes).
  unobservedNodes:
    nodeCount: 1
    sampleNodes: ["worker-99"]

  conditions:
    - type: Ready
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ObservationFailed.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:30:00Z"
```

---

### 5.9 `Presenter` (Namespaced)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: Presenter
metadata:
  # Together, metadata.namespace and metadata.name identify the fixed/low-cardinality
  # workload presenting one or more Secret-backed LeafCertificates.
  namespace: openshift-monitoring
  name: prometheus-k8s
spec:
  # leafCertificates lists canonical LeafCertificates presented by this workload
  # (serving or client TLS handshakes).
  # CRD markers: required, minItems: 1, listType=map, listMapKey=[namespace, name].
  leafCertificates:
    - # namespace is required (even if equal to metadata.namespace) for listMapKey.
      namespace: openshift-monitoring
      name: prometheus-k8s-tls

status:
  # leafCertificates reports runtime presented certificates across all replicas.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  leafCertificates:
    - namespace: openshift-monitoring
      name: prometheus-k8s-tls
      # Sorted, deduplicated active leaf certificate thumbprints (DER SHA-256 of
      # certs[0]) currently presented across all running replicas.
      # Converged to target L when observedThumbprints == [L].
      observedThumbprints:
        - <sha256-der-l2>
      lastTransitionTime: "2026-12-10T14:20:00Z"

  conditions:
    - type: Ready
      # "True" means all replicas of this presenter were successfully inspected at
      # observedGeneration.
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ObservationFailed, InstancesUnavailable.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:20:00Z"
```

---

### 5.10 `NodePresenter` (Cluster-Scoped)

```yaml
apiVersion: pki.openshift.io/v1alpha1
kind: NodePresenter
metadata:
  # Cluster-scoped. Covers per-node DaemonSets presenting a shared Secret-backed
  # LeafCertificate (e.g., node-exporter, dns-default, ovnkube-node, machine-config-daemon).
  name: openshift-monitoring-node-exporter
spec:
  # nodeSelector optionally selects the subset of Nodes expected to run this
  # presenter. When omitted, all Nodes in the cluster are expected.
  # Optional.
  nodeSelector:
    matchLabels:
      kubernetes.io/os: linux

  # leafCertificates lists canonical LeafCertificates presented on each matching Node.
  # CRD markers: required, minItems: 1, listType=map, listMapKey=[namespace, name].
  leafCertificates:
    - namespace: openshift-monitoring
      name: node-exporter-tls

status:
  # leafCertificates reports O(1) fleet-aggregated presented state for each leaf.
  # CRD markers: optional, listType=map, listMapKey=[namespace, name].
  leafCertificates:
    - namespace: openshift-monitoring
      name: node-exporter-tls
      # Aggregated by active leaf thumbprint (DER SHA-256 of certs[0]) across
      # inspected Nodes. Converged to target L when this has a single entry for L
      # and unobservedNodes satisfies policy.
      observedThumbprints:
        - thumbprint: <sha256-der-l2>
          nodeCount: 246
        - thumbprint: <sha256-der-l1>
          nodeCount: 3
          sampleNodes: ["worker-12", "worker-41", "worker-88"]
      lastTransitionTime: "2026-12-10T14:35:00Z"

  # unobservedNodes summarizes matching Nodes whose presented certificate could
  # not be inspected (e.g., NotReady or unreachable Nodes).
  unobservedNodes:
    nodeCount: 1
    sampleNodes: ["worker-99"]

  conditions:
    - type: Ready
      status: "True"
      observedGeneration: 1
      # Reasons: AsExpected, ObservationFailed.
      reason: AsExpected
      message: ""
      lastTransitionTime: "2026-12-10T14:35:00Z"
```
