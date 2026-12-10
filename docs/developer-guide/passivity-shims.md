# Passivity shims and migration strategy

This document is for ngrok-operator maintainers. It describes how we stage
backwards-incompatible changes across multiple releases using **passivity
shims** — small pieces of read-side and/or write-side compatibility code
that let an older operator coexist with a newer one during rolling
upgrades and (where possible) survive a `helm rollback`. User-facing
instructions belong in release-specific upgrade guides under `docs/`, such as
[`docs/upgrading-to-0.24.md`](../upgrading-to-0.24.md) and
[`docs/upgrading-to-0.25.md`](../upgrading-to-0.25.md). A PR that ships any
step of a shim with user-visible effect (a cleanup that removes a legacy form,
a new canonical form users should adopt) updates the guide for the release it
lands in.

## Why we need shims

A `helm upgrade` (and a rolling `kubectl apply`) does not atomically swap
the operator. For a window of seconds to minutes:

1. The new manifest (with new label selectors expected on AEPs/CEPs,
   etc.) has been applied.
2. The **old** operator pod is still running, watching, and reconciling.
3. The new operator pod is starting up.

During that window the old operator can interpret newly-written objects in
ways that destroy resources or stall finalizers, unless we constrain *what
the new operator writes* during the migration release.

Rollbacks are worse: a `helm rollback` returns the cluster to the prior
operator image but leaves objects in whatever state the newer operator
stamped them. Anything the newer operator wrote that the older release
doesn't understand becomes a hazard.

## Two-release pattern (deprecated-field-style cases)

Used when the legacy form does not gate lifecycle and the old operator can
keep operating on objects that still carry the legacy field. CRD field
deprecations fall here.

- **R1 (migration release):** the CRD CEL relaxes to accept both legacy
  and canonical fields together; the controller dual-reads both shapes;
  when both are set the canonical field wins and the legacy field is
  ignored with a `DeprecatedField` warning event. Rollback to the prior
  release is safe because objects carrying only the legacy field still
  resolve in the old operator.
- **R-cleanup (later release):** legacy field removed from the CRD,
  controller normalization removed, `LEGACY-*` sentinels deleted.

## The default pattern: three-release

This is the default for any migration that touches state on K8s objects
(labels, annotations, spec/status fields, CR fields). Three releases are
required because two constraints interact: rollback safety needs the new
operator to leave the legacy key readable for the prior version, and the
delete-on-reconcile migration of existing objects needs an in-flight
release where the operator can still *see* legacy-only objects.

- **R1 (migration release):** read both prefixes; **dual-write** both
  prefixes; never delete the legacy key. The legacy key stays present on
  every object the operator writes.
- **R2 (write-side cleanup):** write the new prefix only; delete the
  legacy key from objects on next reconcile; **keep** dual-read so that
  objects which have not yet been reconciled remain visible.
- **R3 (read-side cleanup):** drop dual-read and every `Legacy*` symbol.
  Safe because R2 had a full release window to delete-on-reconcile every
  reachable object.

The roles map to releases as follows. R1 and R2 are shipped; R3 may still
move, so the code and the rest of this guide refer to the roles by name
rather than by version:

| Role | What it does                                                     | Release          |
| ---- | ---------------------------------------------------------------- | ---------------- |
| R1   | read both, write both, never delete legacy                       | 0.24             |
| R2   | write new only, delete legacy on reconcile, keep dual-read       | 0.25 (#872)      |
| R3   | drop dual-read and all `Legacy*` symbols                         | 0.26 (planned)   |

Rollback from R1 to the prior release works because the legacy key is
still on every object the operator wrote. Rollback from R2 to R1 works
because R1 reads both prefixes *and* dual-writes, so any R2-stamped
object gets re-stamped with the legacy key on next reconcile. Rollback
from R3 to R2 works because R2 still reads both prefixes.

Used for: operator-written controller labels on `AgentEndpoint` /
`CloudEndpoint`, the `ngrok.com/computed-url` annotation on Services, and
the bindings labels on Services owned by `BoundEndpoint`.

## When two releases is enough

R3 exists to migrate legacy-only objects safely. You can skip it —
collapsing R2 and R3 into a single cleanup release — when *either* of the
following conditions holds:

- **The migration touches no K8s object state.** Function signatures,
  in-memory data, internal RPCs, CRD storage-version conversions with a
  webhook. No reconcile churn, no external watchers reading the legacy
  shape. The `endpointURI` → `endpointURL` rename in #779 is close to
  this: the dual-read lives in `BoundEndpoint.Spec.GetEndpointURL()`, so
  once every stored object has been migrated through the API, the helper
  can collapse without a separate read-side release.

- **An operator-driven backfill guarantees 100% coverage before R2
  ships.** An init job or startup pass that lists every affected object
  and rewrites it under the new prefix. We don't have this pattern in
  the repo today; adopting it trades "one more release in the pipeline"
  for "a backfill that has to be defensive against every shape of
  legacy state, including objects that appear during the backfill."

For the migrations currently in flight, neither applies. Stick with the
three-release default.

## Three-release pattern (finalizer-style cases)

A different three-release shape is required when the legacy key gates
object lifecycle. Finalizers are the canonical case: Kubernetes will not
let an object delete until *every* finalizer is removed, and an older
operator only knows how to remove the finalizer key it knew about.
Dual-writing both finalizers is **worse** than single-writing — it just
guarantees the old operator can't drive a deletion to completion. So
unlike the default pattern above, R1 here single-writes the *legacy* key.

- **R1 (migration release):** read both prefixes; `Add` writes the
  **legacy** key only (no write-side change from the prior release); the
  `Remove` path removes both keys. R1 is rollback-safe to the prior
  release (no new-prefix keys exist yet) and forward-safe to R2 (R2 finds
  objects already carrying the legacy key it knows how to remove).
- **R2 (next release):** read both prefixes; `Add` writes the **new** key
  and removes the legacy. `Remove` removes both. Rollback to R1 is safe
  because R1 knows how to remove the new key.
- **R3 (cleanup release):** read and write the new key only.

Used for: the operator finalizer (`ngrok.com/finalizer`).

## `LEGACY-*` sentinels

Every code site that exists *only* to support a legacy form during a
migration window carries a `LEGACY-<short-tag>` marker. The tag identifies
the migration so each cleanup is an independent sweep. Forms:

```go
// LEGACY-PREFIX-MIGRATION: BEGIN
// ... block to delete ...
// LEGACY-PREFIX-MIGRATION: END

someLegacyCall(...) // LEGACY-PREFIX-MIGRATION (read-side cleanup): drop the legacy read
```

In the cleanup releases for each migration, run:

```sh
git grep '// LEGACY-'
```

then narrow by tag (e.g. `git grep 'LEGACY-trafficpolicy-name'`). For each
hit, delete the block between `BEGIN` / `END` or delete the marked line.

`BEGIN` / `END` means *everything between the two markers goes*. Never wrap
a region that contains a line the cleanup has to keep. When the lines to
remove are interleaved with lines that survive — a legacy read near the top
of a function and a legacy `delete` near the bottom, say — use a separate
line marker on each piece instead, and have each marker name what it covers
(`setComputedURLAnnotation` in
`internal/controller/service/controller.go` is the worked example). One
marker whose text describes lines further down is the failure mode to avoid:
the sweep deletes what sits under the marker and silently leaves the rest.

Markers say what *kind* of cleanup they are: a `(write-side cleanup)`
marker stops dual-writing the legacy key, a `(read-side cleanup)` marker
stops reading it. That distinction is the load-bearing part — write-side
cleanup must ship a release before read-side cleanup, or a rollback to the
previous release can no longer find legacy-stamped objects. This guide
prefers the cleanup-kind label over a release number in the marker text,
since the target version may still change; a few earlier markers (the
finalizer shim) instead embed a specific release like
`drop ... in 1.0`, and the `LEGACY-trafficpolicy-*` tags embed `drop in
cleanup release`. Either form is a valid `git grep` target. The sentinel
exists so each cleanup release is a single, auditable sweep rather than
archaeology.

## The `LEGACY-FIELD-MIGRATION` sentinel

CRD **field renames** (a `json:` tag changing name) are a different
migration from the prefix unification, so they carry their own marker,
`LEGACY-FIELD-MIGRATION`, using the same `BEGIN` / `END` block and
`(read-side cleanup)` / `(write-side cleanup)` line forms as above. Keeping
the two families separate means the prefix-migration cleanup sweep
(`git grep 'LEGACY-PREFIX-MIGRATION'`) and the field-rename cleanup sweep
(`git grep 'LEGACY-FIELD-MIGRATION'`) stay independent — they ship on
different release cadences.

One CRD-specific gotcha: the doc comment immediately above a struct field
becomes that field's description in the generated CRD (`kubectl explain`).
A `LEGACY-FIELD-MIGRATION` marker placed there would leak implementation
detail into user-facing API docs, so separate the marker from the field's
doc comment with a blank line — controller-gen only reads the contiguous
comment block directly above the field.

Current sentinel tags:

- `LEGACY-PREFIX-MIGRATION` — `k8s.ngrok.com/` → `ngrok.com/` prefix renames.
- `LEGACY-FIELD-MIGRATION` — CRD field (`json:` tag) renames, e.g.
  `Domain.spec.resolves_to` → `resolvesTo`.
- `LEGACY-trafficpolicy-name` — `CloudEndpoint.spec.trafficPolicyName` → `spec.trafficPolicy.targetRef.name`. Removed in 0.25 (K8SOP-298).
- `LEGACY-trafficpolicy-policy` — `CloudEndpoint.spec.trafficPolicy.policy` → `spec.trafficPolicy.inline`. Removed in 0.25 (K8SOP-298).
- `LEGACY-trafficpolicy-kind` — CRD **kind and group** rename:
  `ngrok.k8s.ngrok.com/v1alpha1 NgrokTrafficPolicy` →
  `ngrok.com/v1 TrafficPolicy`. Covers both the kind change and the group
  move, since we fold them into a single dual-CRD migration rather than
  paying two dual-read cycles.
- `LEGACY-kubernetesoperator-kind` — CRD **kind and group** move for an
  operator-written kind: `ngrok.k8s.ngrok.com/v1alpha1 KubernetesOperator` →
  `ngrok.com/v1 KubernetesOperator`. Unlike `LEGACY-trafficpolicy-kind`, users
  never re-stamp anything; the operator adopts the ID and leaves the legacy
  object passive.
- `LEGACY-domain-kind` — CRD **group** move for a kind that both users and
  the operator write, and that owns an ngrok resource:
  `ingress.k8s.ngrok.com/v1alpha1 Domain` → `ngrok.com/v1 Domain`. The kind
  keeps its name.
- `LEGACY-agentendpoint-kind` — CRD **group** move:
  `ngrok.k8s.ngrok.com/v1alpha1 AgentEndpoint` → `ngrok.com/v1 AgentEndpoint`.
  Users and the operator both write it; it owns the agent's tunnel, not an
  ngrok API resource.
- `LEGACY-metadata-format` — CRD `spec.metadata` raw JSON **string** → `map[string]string` (a field *type* change, not a rename; same `json:` tag).
- `LEGACY-enabledfeatures-format` — `KubernetesOperator.status.enabledFeatures` comma-separated **string** → `[]string` (a field *type* change on an operator-only, operator-written status field; same `json:` tag).
- `LEGACY-values-layout` — Helm values moved in the 0.25 layout. `templates/_legacy-values.tpl` fails the render when an old top-level key is set, naming its new path, so old values are never silently ignored. `templates/credentials-secret.yaml` also fails on `ngrok.credentials.apiKey` or `ngrok.credentials.authtoken`, the 0.24 key names moved without being renamed. Delete the file, its include, the tagged check and the tagged tests once 0.25 is the oldest release users upgrade from.
- `LEGACY-cloudendpoint-kind` — CRD **group** move: `ngrok.k8s.ngrok.com/v1alpha1 CloudEndpoint` → `ngrok.com/v1 CloudEndpoint` (spec identical except `spec.metadata`, a `map[string]string` in v1). See the CloudEndpoint catalog entry below.

## Per-shim catalog: `k8s.ngrok.com/` → `ngrok.com/` migration

Each entry below describes one passivity shim, which release does what,
and the precise code touched at each step.

### Controller labels on AgentEndpoint / CloudEndpoint (operator-written)

- **R1 — migration release:** `internal/controller/labels/controller.go`:
  - `ControllerLabels(...)` returns a map with **both** the new and legacy
    label pairs.
  - `EnsureControllerLabels(...)` writes both pairs and **does not**
    delete `LegacyControllerName` / `LegacyControllerNamespace`.
  - `HasControllerLabels(...)` matches either pair.
  - `ControllerLabelSelectors(...)` returns both selectors so List queries
    find legacy-labeled objects.
  - `internal/domain/manager.go::ensureControllerLabels` short-circuits
    only when the operator would not change any label (probed via a
    clone-and-`EnsureLabels` no-op check), so the legacy pair gets
    backfilled on every object during the migration window.
- **R2 — write-side cleanup:**
  - `ControllerLabels(...)`: drop the legacy entries from the returned
    map; collapses back to the new pair only.
  - `EnsureControllerLabels(...)`: replace the legacy ensure-set with
    `delete(l, LegacyControllerNamespace)` / `delete(l, LegacyControllerName)`
    so existing objects shed the legacy pair on next reconcile.
  - `domain.ensureControllerLabels`: no change needed — because it probes
    by running `EnsureLabels` on a clone, it automatically tracks whatever
    `EnsureLabels` writes once the legacy ensure-set is dropped.
  - **Keep** `HasControllerLabels` dual-match and
    `ControllerLabelSelectors` dual-selectors so R2 can still find and
    migrate legacy-only objects.
- **R3 — read-side cleanup:** drop the legacy const block, the
  legacy match branch in `HasControllerLabels`,
  `LegacyControllerLabelSelector`, and `ControllerLabelSelectors`.
  Delete `pkg/managerdriver/controller_label_list.go` and re-inline a
  single `c.List(ctx, &out, d.controllerLabels.Selector())` call in
  `driver.go::Sync` and `endpoints.go::SyncEndpoints`.

### `ngrok.com/computed-url` annotation on Services (operator-written)

- **R1 — migration release:** `internal/controller/service/controller.go`:
  - `setComputedURLAnnotation` writes both keys and does **not** delete
    the legacy key.
  - `clearComputedURLAnnotation` deletes both keys (aggressive deletes
    are fine; only writes need dual-write).
  - Reader `ExtractComputedURL` (in
    `internal/annotations/annotations.go`) prefers the new key and falls
    back to legacy.
  - **Known interleaving (self-healing, no outage path):** R1's
    `clearComputedURLAnnotation` deletes *both* keys, but a pre-migration
    operator's clear deletes only the legacy `k8s.ngrok.com/computed-url`.
    A narrow rollback sequence — downgrade to the old operator, the user
    switches a Service away from `tcp://`, the old operator clears only the
    legacy key, then roll forward — leaves a stale new-key
    `ngrok.com/computed-url` behind. This is **not** the finalizer-class
    hazard: leader election (on by default, `api-manager.go`) means there is
    never a second concurrent writer on the same Service, and the TCP branch
    is gated on the *listener URL* derived from the user's `url`/`domain`
    annotation (`controller.go`, `if listenerEndpointURL == "tcp://"`), not on
    the stored annotation. A Service that is no longer TCP never reaches the
    `ExtractComputedURL` read; it falls to the non-TCP branch that re-stamps
    both keys via `setComputedURLAnnotation`, so the stale value is overwritten
    on the next reconcile. No code change —
    documented because it is the one place R1's "never delete legacy on the
    write path" property does not extend across a version boundary.
- **R2 — write-side cleanup:**
  - `setComputedURLAnnotation`: drop the legacy write and the legacy
    comparison; add
    `delete(a, annotations.LegacyComputedURLAnnotation)` so existing
    Services shed the legacy key on next reconcile. The early return also
    gains a `hadLegacy` guard — without it a Service whose new-prefix value
    is already correct returns before reaching the delete and keeps its
    legacy key forever.
  - **Keep** the legacy fallback read in `ExtractComputedURL`.
  - **Keep** the legacy delete in `clearComputedURLAnnotation` (no harm).
- **R3 — read-side cleanup:** drop the
  `LegacyComputedURLAnnotation` const, the legacy fallback branch in
  `ExtractComputedURL`, the legacy delete in
  `clearComputedURLAnnotation`, and — in `setComputedURLAnnotation` — the
  `hadLegacy` read, the `&& !hadLegacy` clause, and the R2-added delete.
  Those three sit in one function but are not contiguous (the lines between
  them survive), so they carry two separate line markers rather than one
  `BEGIN` / `END` block; see the note on non-contiguous regions under
  [`LEGACY-*` sentinels](#legacy--sentinels).

### Bindings labels on Services owned by BoundEndpoint (operator-written)

- **R1 — migration release:** `internal/controller/bindings/boundendpoint_controller.go`:
  - `LegacyLabelEndpointURL` declared alongside the existing
    `LegacyLabelBoundEndpoint{Name,Namespace}` consts.
  - `convertBoundEndpointToServices` dual-writes both label pairs in
    `thisBindingLabels` and the legacy `endpoint-url` annotation in
    `upstreamAnnotations`.
  - `boundEndpointLabelsFor` reads either prefix.
- **R2 — write-side cleanup:**
  - `convertBoundEndpointToServices`: drop the legacy label entries from
    `thisBindingLabels` and the legacy `endpoint-url` from
    `upstreamAnnotations`. The Service update overwrites labels, so
    existing legacy keys disappear automatically on next reconcile.
  - **Keep** the legacy branch in `boundEndpointLabelsFor` so the
    BoundEndpoint owner index can still find Services that haven't been
    reconciled yet.
- **R3 — read-side cleanup:** drop the three `Legacy*` consts and
  the legacy lookup in `boundEndpointLabelsFor`.

### Operator finalizer (operator-written, lifecycle-gating)

- **Pattern:** Three-release dance (finalizer-style; see above).
- **R1 (0.24):** `internal/util/k8s.go`:
  - `HasFinalizer` checks both (already implemented).
  - `AddFinalizer` adds `LegacyFinalizerName` only; **does not** add
    `FinalizerName` and does **not** remove `LegacyFinalizerName`.
  - `RemoveFinalizer` removes both (already implemented).
  - Update the doc comments on `AddFinalizer` and on the package to make
    clear this is R1 of the three-release pattern.
- **R2 (0.25, #872):** `AddFinalizer` switches to adding `FinalizerName` and
  removing `LegacyFinalizerName`. `HasFinalizer` and `RemoveFinalizer`
  unchanged (still bridge both).
- **R3 cleanup (0.26):** delete `LegacyFinalizerName`, the legacy branches
  in `HasFinalizer`, and the legacy `RemoveFinalizer` call.

#### Why we don't shortcut the finalizer

A few alternatives were considered and rejected:

- **Keep the legacy finalizer forever.** Lowest-risk option; the operator
  finalizer name is internal and users don't select on it. Rejected
  because the prefix unification is being done specifically to make all
  ngrok-owned keys consistent ahead of 1.0.
- **Two-release dual-write of both finalizers.** Forward-safe but
  rollback-broken: the older operator only knows how to strip the legacy
  finalizer, so the new finalizer would block deletion of any object that
  reached `Terminating` after rollback. The finalizer **must** be
  single-written at any given time — only the *identity* of the
  single-written key changes between R1 and R2.
- **Skip R1 entirely (flip writes in 0.24).** Equivalent to the current
  PR's first cut, and the reason this strategy exists at all.

If you find yourself adding a new finalizer rename, follow the
three-release pattern above; there is no two-release shortcut that
preserves rollback safety.

## Per-shim catalog: CloudEndpoint traffic policy field renames

Each entry below describes one passivity shim, which release does what,
and the precise code touched at each step.

### `CloudEndpoint.spec.trafficPolicyName` → `spec.trafficPolicy.targetRef.name`

- **Pattern:** Two-release (deprecated field). Tag: `LEGACY-trafficpolicy-name`.
- **R1 (0.24):**
  - CRD: the CloudEndpoint schema never carried a spec-level CEL rule
    rejecting `trafficPolicyName` + `trafficPolicy`; the R1 CRD stays
    permissive, so the two can coexist at admission during a staged
    rollout or a rollback that resurrects an older manifest. What
    changes in R1 is the **controller**: the previous runtime rejection
    of the coexistence (`ErrInvalidTrafficPolicyConfig`) is relaxed so
    the fields can be set together. Note the 0.23 controller still
    rejects the coexistence at runtime, so **dual-setting top-level
    fields is not rollback-safe**. Users keep `trafficPolicyName`
    alone during the migration window; the controller normalizes
    legacy-only manifests in-memory.
  - `cloudendpoint_controller.go::normalizeLegacyTrafficPolicy`: when an
    effective `spec.trafficPolicy` is set alongside `trafficPolicyName`,
    emit a `DeprecatedField` warning event and use `spec.trafficPolicy`.
    An empty struct (`trafficPolicy: {}`) is **not** treated as
    effective, so a templating system that emits `{}` does not silently
    detach the legacy attachment. When only `trafficPolicyName` is set
    (or `trafficPolicy` is empty), normalize in-memory to
    `spec.trafficPolicy.targetRef`.
  - Deprecation events are suppressed for operator-managed
    CloudEndpoints — those carrying either a controller OwnerReference
    (Service path) or the operator's controller label
    (`k8s.ngrok.com/controller-name`, managerdriver Ingress/Gateway
    path) — because the user can't act on them and we'd otherwise
    spam events every reconcile.
  - `indexCloudEndpointTrafficPolicyRefs` falls back to the legacy
    name field only when `spec.trafficPolicy` carries no effective
    policy (no inline, no targetRef, no nested `policy`). When the
    canonical field is effective — including inline-only — the
    legacy field is not indexed, so updates to a TrafficPolicy that
    matches `trafficPolicyName` cannot stale-requeue an endpoint
    whose canonical field has already won.
- **Cleanup release (0.25, K8SOP-298):** deleted the `TrafficPolicyName`
  field from `CloudEndpointSpec`, `normalizeLegacyTrafficPolicy` (and with
  it the `resolveTrafficPolicy` wrapper and the `isOperatorOwned` /
  `hasEffectivePolicy` helpers), and the legacy key emission in
  `indexCloudEndpointTrafficPolicyRefs`. The CloudEndpoint controller now
  calls `TrafficPolicyManager.Resolve` directly, like AgentEndpoint. Listed
  as a required pre-upgrade step in the 0.25 upgrade guide.

### `CloudEndpoint.spec.trafficPolicy.policy` → `spec.trafficPolicy.inline`

- **Pattern:** Two-release (deprecated nested field). Tag: `LEGACY-trafficpolicy-policy`.
- **R1 (0.24):**
  - CRD: union CEL on `CloudEndpointTrafficPolicyCfg` relaxed from
    "exactly one of inline/targetRef/policy" to "at most one of
    inline/targetRef" so `policy` may coexist with either canonical
    field. (`inline + targetRef` is still rejected — those are both
    canonical and ambiguous.)
  - `CloudEndpointTrafficPolicyCfg.ToTrafficPolicyCfg` folds `policy`
    into `inline` only when neither canonical field is set.
  - When `policy` is set alongside `inline` or `targetRef`, the controller
    emits a `DeprecatedField` warning event noting `policy` is ignored.
    The wording is differentiated for canonical=`inline` vs
    canonical=`targetRef` so users get the right replacement field
    in the message.
  - **Operator-generated CloudEndpoints dual-write `policy + inline`.**
    The 0.23 CRD prunes the unknown `inline` field but preserves
    `policy`, so dual-writing keeps generated objects rollback-safe.
    The new controller prefers `inline`. The deprecation event is
    suppressed for these objects because they are operator-managed
    (controller OwnerReference for the Service path, operator
    controller label for the managerdriver Ingress/Gateway path).
- **Cleanup release (0.25, K8SOP-298):** deleted the `Policy` field,
  `HasDeprecatedPolicy`, the CloudEndpoint-specific configuration type and
  `ToTrafficPolicyCfg` conversion helper, the deprecation events in the
  controller, and the dual-write in
  `pkg/managerdriver/translator.go` and
  `internal/controller/service/controller.go`. Rollback to 0.24 stays safe
  for generated objects because 0.24 reads `inline`. Listed as a required
  pre-upgrade step in the 0.25 upgrade guide. Both endpoint kinds now use
  `TrafficPolicyCfg` from `api/ngrok/v1alpha1/common_types.go`, including its
  exactly-one-of validation for `inline` and `targetRef`.

#### Why we don't shortcut the CloudEndpoint trafficpolicy migration

A few alternatives were considered and rejected for the two `CloudEndpoint`
trafficpolicy field renames:

- **Reject the legacy field at admission once the canonical shape exists**
  (the original CEL on `CloudEndpointSpec` did this). Rejected because it
  is not passive: a user who migrates their manifest to the canonical
  field and then needs to roll back hits admission rejection from the
  prior release's controller — or, worse, the legacy R0 operator reads
  no policy at all from the new-shape manifest. R1 must accept the
  legacy + canonical combination so the legacy field can stay as a
  rollback fallback.
- **Three-release dance like the finalizer migration.** Rejected because
  CloudEndpoint traffic policy attachment does not gate object lifecycle.
  The worst rollback consequence here is a detached policy: a canonical-only
  object that is rolled back has its `inline`/`targetRef` pruned by the API
  server, so the prior-release controller sees no policy. In practice this
  surfaces as a persistent failing reconcile (`CloudEndpointCreationFailed`,
  since a CloudEndpoint with no terminal traffic-policy action is rejected
  by the ngrok API) rather than a silent blip — but it is fully recoverable
  by re-adding the legacy field, and because the failing call is an *update*
  of an already-created endpoint, ngrok keeps the last-good policy live on
  the data plane. With finalizers, by contrast, the worst consequence is an
  object stuck in `Terminating` forever. A two-release pattern is sufficient.
- **Skip R1 entirely and remove the legacy fields in 0.24.** Rejected
  because it gives users no rollback-safe migration window and no
  deprecation signal in their reconcile events.
- **Force-normalize the legacy field by writing back the canonical
  shape to the API.** Rejected because it would mutate user manifests
  silently and leave the user's working copy diverged from the cluster
  state. We normalize in-memory only.

If you find yourself adding another `CloudEndpoint` field rename, follow
this two-release pattern: relax CEL to accept coexistence, dual-read,
emit `DeprecatedField` events, normalize in-memory only, sentinel-tag
every legacy-only code path.

## 1.0 decisions for the CRD moves

The per-kind sections below were written before the 1.0 cleanup started.
Where their R2 items disagree, these decisions (2026-12) win, and each kind's
cleanup PR corrects its own section:

- No late ID adoption. Users migrate on 0.25 before upgrading.
- The alpha Go types, scheme registration and legacy CRDs stay until 1.1 for
  every kind.
- Each kind's cleanup PR removes its `PROJECT` entry and its SA1019 lint
  exclusion. Nothing in the build reads `PROJECT`, and once the controllers
  stop using the alpha type the exclusion has nothing left to suppress.
- The drainer drops its legacy entries at 1.0.
- The api-manager role keeps one rule per legacy kind for the finalizer
  sweeper, with `get`, `list`, `watch` and `patch`, tagged
  `# LEGACY-<kind>-kind: drop with the legacy CRD in 1.1.` The sweeper patches
  `metadata.finalizers` on the object itself, so it needs no `/finalizers` or
  `/status` rule. The other legacy rule blocks for the kind go.
  KubernetesOperator also keeps api-manager's legacy cache entry, which the
  sweeper needs to see the release namespace.
- Leftover legacy objects, operator-generated ones included, go inert and
  disappear with their CRDs in 1.1.

## Per-shim catalog: TrafficPolicy CRD kind + group rename

This is the pattern for renaming a CRD **kind** or moving it between API
**groups**. Kubernetes has no primitive that lets one storage back two
names: a CRD is keyed by `plural.group`, and conversion webhooks convert
*versions* within one CRD — they can't cross group or kind boundaries.
So the only passive option is to serve **two CRDs** for one policy
concept during the migration window and let the controller resolve either.

### `ngrok.k8s.ngrok.com/v1alpha1 NgrokTrafficPolicy` → `ngrok.com/v1 TrafficPolicy`

- **Pattern:** Two-release (deprecated kind + group, both change together
  in one dual-CRD migration; see
  [Why we don't shortcut](#why-we-dont-shortcut-the-trafficpolicy-kind--group-migration)
  for why kind + group are folded into one sentinel rather than staged).
  Tag: `LEGACY-trafficpolicy-kind`.
- **R1 — migration release (0.25, #875):**
  - Two CRDs ship: canonical `trafficpolicies.ngrok.com` (`api/ngrok/v1`)
    and deprecated `ngroktrafficpolicies.ngrok.k8s.ngrok.com`
    (`api/ngrok/v1alpha1`). Spec is byte-compatible so a user migration
    is a manifest re-stamp (`kind` + `apiVersion`) plus re-apply.
  - The legacy kind carries `+kubebuilder:deprecatedversion:warning=...`,
    which generates `deprecated: true` + `deprecationWarning` on the CRD's
    only version, so `kubectl apply` on a legacy manifest prints the
    migration instruction server-side. That covers users who never reach
    the operator's `DeprecatedAPIGroup` event because they don't have an
    endpoint referencing the policy yet. The Go type also carries a
    `Deprecated:` doc comment for downstream importers of
    `api/ngrok/v1alpha1`; since the operator's own dual-read code must keep
    referencing it, `.golangci.yml` excludes the resulting `SA1019` (the
    exclusion is sentinel-tagged and deletes at cleanup).
  - Both kinds are structurally identical (schemaless `spec.policy` plus an
    `observedGeneration`/`conditions` status), so they are reconciled by a
    single generic implementation rather than a copied pair:
    - `internal/trafficpolicy/resource.go` defines
      `TrafficPolicyResource` (the kind-agnostic interface: `client.Object`
      plus `GetPolicy`/`GetConditions`/`GetObservedGeneration`+`SetObservedGeneration`) and the
      `TrafficPolicyResourcePtr[T]` constraint that lets generic code
      allocate a fresh typed object with `PT(new(T))`. Both API types carry
      the accessors and a compile-time assertion pins the contract.
    - `PolicyReconciler[T, PT]`
      (`internal/controller/ngrok/trafficpolicy_controller.go`) holds the
      whole reconcile body once. Two aliases in the same file are the
      entire per-kind surface: `TrafficPolicyReconciler` for the canonical
      kind and `NgrokTrafficPolicyReconciler` (sentinel-tagged) for the
      deprecated one. Controller names still derive from the concrete kind,
      so the two registrations do not collide.
    - `setTrafficPolicyConditions` (`trafficpolicy_conditions.go`) takes the
      interface, so both kinds get byte-identical `Valid`/`Ready`
      conditions from one implementation. The `Condition*`/`Reason*`
      constants live in the same file and are unaffected by cleanup.
    - `trafficpolicy_conditions_test.go` runs its whole table against both
      kinds via a `trafficPolicyKinds` fixture, so the kinds cannot drift.
  - `internal/store`:
    - `CacheStores.TrafficPolicyV1` is the canonical cache;
      `CacheStores.NgrokTrafficPolicyV1` is the legacy cache (tagged).
    - `Store.ResolveTrafficPolicy(name, ns)` is canonical-first: try the
      v1 cache, fall back to the v1alpha1 cache on miss. The returned
      `TrafficPolicyLookup` carries a `LegacyKind` bool so callers know
      to emit a deprecation event.
    - `Store.GetNgrokTrafficPolicyV1` and the `LegacyKind` field are both
      sentinel-tagged and both go away at cleanup.
  - `internal/trafficpolicy/manager.go::resolveRef` does canonical-first
    resolve directly against the API (endpoint reconcilers use client
    Gets, not the store). On legacy fallback it emits a
    `DeprecatedAPIGroup` warning event on the referring endpoint. When
    both kinds exist under the same name the canonical wins silently —
    no warning, to match the natural collision case during a staged
    migration.
  - `pkg/managerdriver`:
    - `handleExtensionRef` accepts both `TrafficPolicy` and
      `NgrokTrafficPolicy` `ExtensionRef.Kind` values so a HTTPRoute
      authored against the legacy kind still resolves once the user
      re-stamps the policy without needing to edit the route.
    - Ingress and Gateway API translators accept either group in the
      resource reference / extensionRef `Group` field and route through
      `Store.ResolveTrafficPolicy`.
  - Endpoint controllers `Watches(&ngrokv1alpha1.NgrokTrafficPolicy{}, ...)`
    alongside the canonical watch so legacy-kind updates re-enqueue
    referring endpoints. The `Watches` block is `LEGACY-trafficpolicy-kind`-tagged
    and deletes at cleanup.
  - RBAC: `helm/ngrok-operator/templates/{api-manager,agent}/role.yaml`
    keep the `ngroktrafficpolicies` rule blocks tagged
    `LEGACY-trafficpolicy-kind`; the canonical `trafficpolicies` rules
    are on the same files and stay after cleanup. The
    `ngroktrafficpolicy-editor.yaml` / `ngroktrafficpolicy-viewer.yaml`
    aggregation templates are tagged for whole-file deletion; the
    `trafficpolicy-editor.yaml` / `trafficpolicy-viewer.yaml` siblings
    replace them.
- **R-cleanup:** `git grep 'LEGACY-trafficpolicy-kind'` and sweep:
  - Delete `api/ngrok/v1alpha1/ngroktrafficpolicy_types.go` (regen
    `zz_generated.deepcopy.go` drops the `NgrokTrafficPolicy*` method
    set), the two entries in `groupversion_info.go::addKnownTypes`.
  - `internal/controller/ngrok/trafficpolicy_controller.go`: delete the
    `NgrokTrafficPolicyReconciler` alias and the `ngrokv1alpha1` import;
    the generic `PolicyReconciler` and the canonical alias stay untouched.
    Delete the matching setup block in `cmd/api-manager.go`.
  - `internal/trafficpolicy/resource.go`: drop the `NgrokTrafficPolicy`
    compile-time assertion. The interface and constraint stay.
  - `internal/controller/ngrok/trafficpolicy_conditions_test.go`: drop the
    legacy entry from `trafficPolicyKinds` and the legacy
    `reconcile.Reconciler` assertion. The tables keep working with one kind.
  - `internal/store/cachestores.go`: drop the `NgrokTrafficPolicyV1`
    field, its initializer, and the `*ngrokv1alpha1.NgrokTrafficPolicy`
    dispatch cases in Get/Add/Delete.
  - `internal/store/store.go`: drop `GetNgrokTrafficPolicyV1`, drop the
    `LegacyKind` field on `TrafficPolicyLookup`, and collapse
    `ResolveTrafficPolicy` to a bare `GetTrafficPolicyV1` call.
  - `internal/trafficpolicy/manager.go`: delete the fallback block in
    `resolveRef`, `warnDeprecatedAPIGroup`, `EventDeprecatedAPIGroup`,
    and inline `marshalTrafficPolicy` back into the canonical branch.
  - `pkg/managerdriver`: drop the `NgrokTrafficPolicy` case in
    `handleExtensionRef` and the LegacyKind log branch; drop the
    `NgrokTrafficPolicy` case in `listObjectsForType` and the Seed
    entry; narrow the kind/group acceptance in
    `translate_ingresses.go` and `translate_gatewayapi.go`; collapse
    the `owningKind` LegacyKind branch.
  - Endpoint controllers: delete the legacy `Watches` calls; narrow the
    mapper type switches to `*ngrokv1.TrafficPolicy` only.
  - Helm: delete
    `helm/ngrok-crds/templates/ngrok.k8s.ngrok.com_ngroktrafficpolicies.yaml`,
    the two `ngroktrafficpolicy-{editor,viewer}.yaml` templates, and the
    tagged rule blocks in `api-manager/role.yaml` and `agent/role.yaml`.
    Drop the two `ngroktrafficpolicy-*` entries and the deprecated-kind case
    from `tests/rbac/crd-access_test.yaml`, then
    `make helm-update-snapshots` and regenerate `manifest-bundle.yaml`.
    Note the CRD manifest is controller-gen output, so it carries no
    sentinel of its own — deleting `ngroktrafficpolicy_types.go` is what
    stops it being emitted.
  - Tests: delete `internal/testutils::NewTestNgrokTrafficPolicy` and the
    legacy-kind fixtures
    `pkg/managerdriver/testdata/translator/ingress-trafficpolicy-mixed-kind.yaml`
    and `gwapi-trafficpolicy-annotation.yaml`; narrow
    `TranslatorTestCase.Input.TrafficPolicies` back to
    `[]*ngrokv1.TrafficPolicy` and drop the type switch in
    `loadTranslatorTestCase`; drop the legacy specs in
    `driver_test.go`'s "dual-kind extensionRef resolution" context.
  - `.golangci.yml`: delete the `SA1019 ... NgrokTrafficPolicy is
    deprecated` exclusion rule.
  - `PROJECT`: delete the legacy scaffold entry.

#### Why we don't shortcut the TrafficPolicy kind + group migration

A few alternatives were considered and rejected:

- **Conversion webhook.** A CRD conversion webhook can retype a live key
  but is registered on a *single* `plural.group`. It cannot cross group
  boundaries, and cannot fold two different kinds onto the same storage.
  So it can't serve `NgrokTrafficPolicy@ngrok.k8s.ngrok.com` →
  `TrafficPolicy@ngrok.com` at all. The user-facing docs used to imply
  the group move would use a conversion webhook; that's wrong per
  Kubernetes semantics and is fixed alongside this shim.
- **Ship the kind rename at v1alpha1 first, then the group move
  separately.** Would cost two dual-CRD dual-read migrations — every
  user does two manifest re-stamps and the operator implements the same
  fallback infrastructure twice on the same conceptual resource. The
  intermediate state also has three shapes (`TP@old + NTP@old + TP@new`)
  in the release where the second migration overlaps the first cleanup,
  which is a materially harder debugging surface. A v1alpha1-only rename
  also bought users nothing functional (same schema, same behavior), so
  paying for it separately was all cost. The first cut of the rename
  (`84c12924`) was a hard, non-passive rename at v1alpha1; it was reworked
  into this single dual-CRD migration before it shipped.
- **Operator-driven backfill copies legacy CRs into canonical CRs at
  R1.** Rejected because it creates duplicate storage rows that diverge
  on status (each CRD has its own status subresource) and mutates user
  manifests silently. R1 is discover-and-warn only; users re-stamp
  manifests on their own schedule.

If you find yourself adding another CRD kind or group rename, follow
this pattern: two coexisting CRDs, canonical-first dual-read helper on
the store, `DeprecatedAPIGroup` warning event on legacy fallback,
sentinel-tag every legacy-only code path, no operator-driven backfill.
That pattern is for **user-written** kinds with no ngrok-side state. For a
kind the operator writes itself, or one whose `status.id` owns an ngrok
resource, see the KubernetesOperator section below.

## Per-shim catalog: KubernetesOperator CRD kind + group move (operator-written)

### `ngrok.k8s.ngrok.com/v1alpha1 KubernetesOperator` → `ngrok.com/v1 KubernetesOperator`

- **Pattern:** Three-release, shared with every kind that moves to
  `ngrok.com/v1`: R1 (0.25) serves both kinds, R2 (1.0) strips legacy
  finalizers, and R3 (1.1) drops the legacy CRD. Tag:
  `LEGACY-kubernetesoperator-kind`. Plan and twin rules:
  `specs/crd-group-migration.md`.
- **Why it differs from TrafficPolicy.** Users never write a
  KubernetesOperator, so there is nothing for them to re-stamp. It also backs
  an ngrok API resource, and deleting it runs the full drain.
- **R1 — 0.25 (K8SOP-318):**
  - **Types.** The v1 type drops both shape shims:
    - `spec.metadata` is a strict `map[string]string`;
    - `status.enabledFeatures` is a plain `[]string`.

    The legacy type keeps `LEGACY-enabledfeatures-format` and carries
    `+kubebuilder:deprecatedversion:warning` plus a `Deprecated:` doc comment,
    with the SA1019 exclusion tagged in `.golangci.yml`.
  - **The operator writes and reconciles only v1:**
    - `createKubernetesOperator` in `cmd/api-manager.go`;
    - `KubernetesOperatorReconciler`;
    - `drain.Orchestrator`.

    `findExisting` adopts the ngrok KubernetesOperator the legacy object
    registered, matching deployment name, namespace and the `namespace.uid`
    metadata key. The ID, bindings cert and endpoints carry over.
  - **The legacy object is passive, never deleted**
    (`reconcileLegacy` in
    `internal/controller/ngrok/kubernetesoperator_legacy.go`). One reconciler
    watches both kinds under the same key. After the v1 object has its ID:
    - a live legacy object keeps its finalizer and gets `Ready=False`,
      reason `SupersededByV1`. No `DeprecatedAPIGroup` warning: users never
      write this object, so there is nothing for them to act on;
    - a deleted legacy object has its finalizer released with no ngrok call.

    It is never deleted, and keeps its finalizer, so `helm rollback` hands
    0.24 the object exactly as it left it.
  - **Readers** use `internal/kubernetesoperator.Lookup`:
    - the drain state checker in api-manager and agent-manager;
    - the bindings forwarder.

    It returns the v1 object once it is registered or draining, and otherwise
    falls back to the legacy object. That covers the window before api-manager
    registers the v1 object. The BoundEndpoint poller reads v1 only.
  - **Caches:** the api-manager and agent-manager caches pin both kinds to the
    release namespace. The legacy entries are tagged.
  - **Drain guard** (`shouldSkipDrain`, tagged). The v1 `delete()` first reads
    the same-named legacy object, uncached, and fails closed:
    - a drain already in progress (`Draining=True`) always continues;
    - a legacy twin exists, or the read is Forbidden: skip the drain and the
      ngrok delete, and emit `LegacyTwinSkippedDrain`;
    - NotFound, or the legacy kind is not served: drain as before;
    - any other error: requeue.
  - **CRD retention.** Both `ngrok.com` CRDs (KubernetesOperator and
    TrafficPolicy) carry `helm.sh/resource-policy: keep`
    (`+kubebuilder:metadata:annotations`, tagged), so `helm rollback` to 0.24
    leaves them and their objects in place. Keep also stops `helm uninstall`
    from deleting them. That is deliberate: after the drain they are empty,
    and a reinstall into the same release adopts them.
  - **Helm:**
    - `ngrok.com` rules sit next to tagged legacy rules in the api-manager,
      agent, bindings-forwarder and cleanup-hook roles;
    - the `kubernetesoperator-{editor,viewer}` aggregated roles keep their
      file and role names and gain `ngrok.com` rules, with the legacy rules
      tagged. The kind name did not change, so new files would collide;
    - the uninstall hook deletes the legacy object and lets the operator
      release its finalizer, clearing it itself only if that times out, then
      deletes the v1 object (which drains). All names are fully qualified,
      because both kinds share the plural.
- **R2 — 1.0:** run `git grep 'LEGACY-kubernetesoperator-kind'` and sweep:
  - Delete `api/ngrok/v1alpha1/kubernetesoperator_types.go`,
    `kubernetesoperator_status_compat.go` and both tests. This ends
    `LEGACY-enabledfeatures-format`, K8SOP-306 and K8SOP-321. Drop the tagged
    `addKnownTypes` entries in `api/ngrok/v1alpha1/groupversion_info.go` and
    regenerate deepcopy. The legacy CRD itself stays in the chart until R3
    (keep its generated template by hand, or generate it from a frozen copy).
  - Delete `internal/controller/ngrok/kubernetesoperator_legacy.go` and its
    test, the legacy `Watches`, the tagged `reconcileLegacy` block in
    `Reconcile`, and the tagged drain-guard block at the top of `delete()`.
  - In `internal/kubernetesoperator/lookup.go`, collapse `Lookup` to a plain
    v1 Get. Delete `isAuthoritative` and `fromLegacy`.
  - Drop the tagged legacy cache entries in `cmd/api-manager.go` and
    `cmd/agent-manager.go`.
  - Remove both `helm.sh/resource-policy: keep` markers. Helm deletes the
    bundled CRDs on uninstall again.
  - Helm: delete the tagged legacy rule blocks in the agent,
    bindings-forwarder and cleanup-hook roles and in the two crd-access
    roles, and the legacy block in `cleanup-hook/job.yaml`. The shared R2
    finalizer sweeper brings its own list/watch/patch on the legacy groups.
  - Delete the SA1019 exclusion in `.golangci.yml` and the legacy `PROJECT`
    entry.
  - **Keep** `LEGACY-metadata-format`. `MetadataAPIString` and friends are
    still used by Domain, IPPolicy, CloudEndpoint and AgentEndpoint.
- **R3 — 1.1:** drop the legacy CRD template from `ngrok-crds`. Helm deletes
  it on upgrade, and the legacy objects, finalizer-free since R2, go with it.
  0.25 and 1.0 are required stops (`specs/crd-group-migration.md`, "Required
  stops").

## Per-shim catalog: Domain CRD group move (user- and operator-written)

### `ingress.k8s.ngrok.com/v1alpha1 Domain` → `ngrok.com/v1 Domain`

- **Pattern:** the shared CRD group migration in
  [`specs/crd-group-migration.md`](../../specs/crd-group-migration.md):
  R1 (0.25) serves both kinds with one pair reconciler, R2 (1.0) makes legacy
  inert and strips its finalizers, R3 (1.1) removes the legacy CRD. The twin
  rules there are the contract; this entry says how Domain implements them.
  Tag: `LEGACY-domain-kind`.
- **What makes Domain different.**
  - A Domain owns a reserved domain in ngrok, and `reclaimPolicy: Delete`
    releases it when the CR is deleted. For a custom domain a re-reservation
    gets a new CNAME target, so releasing a reservation the other kind still
    uses is a DNS outage. The delete path is the hazard.
  - A reservation is keyed by hostname, and `create()` adopts an existing one,
    so a v1 Domain and a legacy Domain for the same hostname always end up on
    one reservation.
  - Both users and the operator write Domains.
  - Domain status feeds Ingress, Gateway and Service load balancer status and
    endpoint readiness, so readers must not switch to a v1 Domain that isn't
    ready yet.
- **R1 — 0.25:**
  - **Types.** `api/ngrok/v1/domain_types.go` is the legacy schema except
    `spec.metadata` is `map[string]string`. The legacy type carries
    `+kubebuilder:deprecatedversion:warning` and a `Deprecated:` comment; the
    SA1019 exclusion in `.golangci.yml` is tagged.
    `HyphenatedDomainNameFromURL` lives in `api/ngrok/v1`; the legacy one
    delegates.
  - **`helm.sh/resource-policy: keep`** on the `domains.ngrok.com` CRD, from
    the `+kubebuilder:metadata:annotations` marker on the `Domain` type (as for
    IPPolicy), so a rollback to 0.24 leaves v1 Domains in place. Uninstall
    leaves the CRD behind (`docs/uninstall.md`).
  - **Kind-agnostic layer** (`internal/domain`): `Resource` is the view every
    reconciler and reader uses. Its `Status()` is always `*ngrokv1.DomainStatus`;
    the legacy adapter (`resource_legacy.go`) bridges status through JSON
    and `CommitStatus` writes it back. `TestDomainKindsHaveTheSameShape` fails
    if the two kinds' JSON fields drift. Conditions moved here from
    `internal/controller/ingress`.
  - **Readers** use `domain.GetPair(...).Authoritative()` or
    `domain.ByHostname(...)`: a v1 Domain wins only once it is alive and either
    Ready or the one its legacy twin was superseded for (`v1TakesOver`); until
    then the legacy one is used. Callers: `internal/domain/manager.go`
    (endpoint `DomainReady`), `pkg/managerdriver/driver.go::getDomainsByDomain`
    (Ingress and Gateway status), `internal/controller/service/controller.go`
    (`updateStatus`, tls).
  - **Writers** (`ensureDomains` in the spec): the driver's `applyDomains` and
    `domain.Manager.getOrCreateDomain` (CloudEndpoint/AgentEndpoint) create v1
    only, through `domain.EnsureV1`:
    - no legacy Domain at the name: a default v1 Domain;
    - a legacy Domain the operator created (it carries this operator's
      controller labels): a v1 copy of its spec as-is (`domain.V1FromLegacy`).
      Labels and annotations are not copied (a GitOps tool's tracking label
      would make it prune the copy); the writers stamp the controller labels;
    - a legacy Domain a user created: nothing (`ErrLegacyDomainNotOwned`); the
      legacy Domain keeps serving until the user re-stamps it;
    - legacy metadata a map can't hold: nothing (`ErrMigrationBlocked`), plus a
      `DomainMigrationBlocked` event on the endpoint.

    Operators before 0.25 stamped their labels onto a user's Domain when an
    endpoint used it, so such a Domain counts as operator-created and is
    copied. The copy keeps its spec, so its reservation doesn't change.
    The stale-binding cleanup deletes only the v1 Domain (rule 7).
  - **One pair reconciler** (`internal/controller/ngrok/domain_controller.go`,
    `.Named("domain")`): `For(&ngrokv1.Domain{})` plus a tagged legacy
    `Watches` with `EnqueueRequestForObject`, so twins share a workqueue key
    (rules 1 and 2). Predicates are per source, not `WithEventFilter`. Each
    pass (`reconcilePair`):
    0. Adopt (rule 3): a v1 Domain with no reservation takes the legacy twin's
       `status.id` and persists it first, when both name the same hostname.
       Skipped while draining.
    1. Deletes (rules 5, 9): a deleting Domain keeps the reservation while its
       twin holds it, meaning the twin is alive and has the same ID or names
       the same hostname. A cached twin with a finalizer is trusted; otherwise
       the twin is re-read through `APIReader` (`liveTwinHolding`), failing
       closed: NotFound or NoMatch means no twin, Forbidden means a twin,
       anything else requeues.
    2. Writer (rules 4, 6): v1 while alive, else legacy. Deleting v1 hands the
       reservation back to legacy in the same pass.
    3. Supersede (rule 4): once v1 is backed and its sync succeeded, the legacy
       twin gets `Ready=True` with reason `SupersededByV1` (written only when
       that or observedGeneration changes) and a `DeprecatedAPIGroup` warning
       on takeover and on each edit. It makes no ngrok API calls, its other
       status fields stay frozen, and it keeps its finalizer (rule 8). R1 never
       deletes it (rule 7).

    Twins that name different hostnames are still a pair: v1 writes, legacy
    is superseded with a message saying so, a `DomainTwinMismatch` warning is
    recorded, and since they don't share a reservation there's no adoption and
    no delete guard between them. Adopting a reservation pushes the Domain's
    spec immediately.
  - **Watches/caches:** both kinds in `internal/store` (`DomainV1` is the
    canonical cache; `LegacyDomainV1` is tagged), `BaseSeededTypes`,
    `listObjectsForType`, the Ingress/Gateway/HTTPRoute `storeFedResources`,
    and both endpoint controllers (`domain.HostnameOf` in the mappers).
  - **Drain** (rule 10): the legacy entry runs before the v1 entry.
  - **RBAC:** `ngrok.com` domains rules in the api-manager and agent roles,
    and in the existing `domain-{editor,viewer}` roles (names unchanged);
    legacy rules tagged.
  - **Users** re-stamp the Domains they created, with the `jq` snippet in
    the 0.25 upgrade guide.
- **R2 — 1.0** (see the spec, K8SOP-360): 1.0 removes the pair reconciler.
  `DomainReconciler` is back on `BaseController`, as in 0.24, and reconciles
  only the v1 Domain; the code reads like 0.24's with the v1 types, plus the
  changes made since that aren't about the migration (wildcard coverage,
  server-side filtering, pushing the spec on adoption, the 413 adoption). The
  shared legacy finalizer sweeper strips finalizers from legacy Domains. No
  late adoption for Domain: a re-stamped v1 Domain re-finds its reservation by
  hostname, and nothing reconciles a legacy-only Domain. Removed in 1.0:
  - The kind-agnostic layer: `internal/domain/resource.go`,
    `resource_legacy.go`, `lookup.go` and `ensure.go`. Conditions stay in
    `internal/domain/conditions.go` (the manager reads them, and the
    controller package imports `internal/domain`) but take `*ngrokv1.Domain`.
    Readers and writers use `ngrokv1.Domain` directly again: the driver's
    `applyDomains` is `CreateOrPatch` and `getOrCreateDomain` is a Get then a
    Create, as in 0.24. The `WithAPIReader` options were removed with
    `EnsureV1`.
  - The twin logic and migration events in `domain_controller.go`; the legacy
    watches, storeFed entries, seed and list cases, store field and drain
    entry; the operator-role rule blocks; the migration tests and the
    chainsaw `domain-migration` test; the SA1019 exclusion.
  - The `helm.sh/resource-policy: keep` marker on the `domains.ngrok.com`
    CRD. Helm deletes that CRD on uninstall again.
- **Kept in 1.0, removed in 1.1** (all tagged `LEGACY-domain-kind`):
  - The legacy Go type `api/ingress/v1alpha1/domain_types.go`, its
    `addKnownTypes` entries and the `ingressv1alpha1.AddToScheme` calls. Every
    kind keeps its alpha Go types until 1.1, so no 1.0 PR removes them.
  - The legacy CRD and the legacy `PROJECT` entry (now without a controller).
  - The api-manager role's `get;list;watch;patch` on legacy `domains`, which
    the finalizer sweeper uses, and the sweeper's Domain entry.
- **R3 — 1.1:** delete the static legacy CRD template and the remaining legacy
  RBAC (the tagged rules in the `domain-{editor,viewer}` roles), together with
  the other kinds.

#### Why we don't shortcut the Domain migration

- **Dual-write both kinds for operator-generated Domains.** Doubles the
  objects per hostname and gains nothing on rollback: a 0.24 driver recreates
  its legacy Domain for every Ingress host anyway.
- **Copy defaults, not the legacy spec, for operator-created Domains.** A
  legacy Domain an endpoint uses may have been edited; the copy would lose
  its `resolvesTo` and `reclaimPolicy` the moment it became the writer.
- **Copy user-created legacy Domains too.** A user's Domain lives in their
  manifests; a copy they didn't create would take over silently and make their
  manifest stop mattering. The spec makes re-stamping theirs.
- **A CRD-read guard instead of `keep`.** Needs a cluster-scoped `get` on the
  CRD and an RBAC-ordering argument on rollback; the KubernetesOperator move
  removed exactly that. `keep` stops the cascade at the source.

## Per-shim catalog: IPPolicy CRD group move

### `ingress.k8s.ngrok.com/v1alpha1 IPPolicy` → `ngrok.com/v1 IPPolicy`

- **Pattern:** Three-release, dual CRD, per
  [specs/crd-group-migration.md](../../specs/crd-group-migration.md), which
  defines the release plan (R1 0.25, R2 1.0, R3 1.1) and the twin rules this
  shim implements. Tag: `LEGACY-ippolicy-kind`.
- **Why it isn't a copy of the TrafficPolicy shim:** a TrafficPolicy CR has
  no ngrok-side object, so its two kinds never interact. An IPPolicy CR owns
  a remote ngrok IP policy, and users reference that policy's `ipp_...` ID in
  traffic policy `restrict-ips` actions. Two independent controllers would
  give a re-stamped manifest a second remote policy with a new ID, and
  deleting the legacy CR would then delete the policy those references point
  at. So the two kinds are reconciled **as a pair**, and the v1 object takes
  over (adopts) the legacy object's remote ID.
- **R1 — migration release (0.25):**
  - Two CRDs ship: canonical `ippolicies.ngrok.com` (`api/ngrok/v1`) and
    deprecated `ippolicies.ingress.k8s.ngrok.com`
    (`api/ingress/v1alpha1`), which carries
    `+kubebuilder:deprecatedversion:warning=...`. The spec is the same
    except that v1 `metadata` (policy and rules) is `map[string]string`;
    the legacy kind keeps its schemaless string-or-object form.
  - `internal/ippolicy` holds the kind-agnostic contract:
    `IPPolicyResource` (with `GetMetadataAPIString`, so each kind keeps the
    exact metadata encoding the operator has always sent), the
    `IPPolicyResourcePtr[T]` constraint, `Rule`/`DecodeRules`, the
    conditions helpers, the rule diff, and `Syncer`, which pushes one object
    to the ngrok API and only changes it in memory.
  - `internal/controller/ngrok/ippolicy_controller.go`: one
    `IPPolicyReconciler` with `For(&ngrokv1.IPPolicy{})` and a tagged
    `Watches(&ingressv1alpha1.IPPolicy{}, &handler.EnqueueRequestForObject{})`.
    Both kinds enqueue the same namespace/name key, so a pair is never
    reconciled concurrently. Each pass loads both objects and applies the
    spec's twin rules: v1 adopts the legacy ID first and persists it; while
    v1 is alive it is the only writer, and the legacy object is passive
    (`Ready=True`, reason `SupersededByV1`, no ngrok API calls) even when it
    holds a different ID; a remote policy is deleted only when no surviving
    object holds its ID. Before that irreversible delete the twin is re-read
    with the manager's uncached API reader and the result fails closed
    (NotFound/NoMatch: no twin; Forbidden: twin present, skip the delete;
    other errors: requeue). Legacy finalizers stay in R1, and R1 never
    deletes legacy objects. Controller name stays `ippolicy`.
  - The `ippolicies.ngrok.com` CRD carries `helm.sh/resource-policy: keep`,
    so a rollback to 0.24 leaves v1 objects and their IDs in place.
  - `internal/drain`: drains the legacy kind before v1.
  - RBAC: `ngrok.com` `ippolicies` rules in
    `helm/ngrok-operator/templates/api-manager/role.yaml` and in the
    `ippolicy-{editor,viewer}.yaml` aggregation roles, next to the tagged
    `ingress.k8s.ngrok.com` rules. The role names are unchanged.
  - The unused `DefaultIPPolicyResolver`/`StaticIPPolicyResolver` were
    deleted rather than taught about the new group.
- **R2 (1.0):** the legacy kind is unsupported. Per
  [specs/crd-group-migration.md](../../specs/crd-group-migration.md#r2-10):
  - Delete the pair reconciler's legacy half (the list below, from
    `ippolicy_controller.go` down to `internal/drain`), leaving a
    single-kind controller.
  - Add one-way late adoption: a v1 IPPolicy with no ID reads the
    same-named legacy object as `unstructured` and adopts `status.id`, so a
    late re-stamp keeps its `ipp_...` ID.
  - The shared legacy finalizer sweeper strips ngrok finalizers from legacy
    IPPolicies, and the legacy Go types can then be deleted. The legacy CRD
    stays installed; removal is opt-in. Drop the keep annotation.
- **R3 (1.1):** the legacy CRD, its RBAC and late adoption are deleted.
- **Sweep:** `git grep 'LEGACY-ippolicy-kind'`:
  - Delete `api/ingress/v1alpha1/ippolicy_types.go` and its scheme entries
    (regenerate deepcopy). That stops the legacy CRD manifest being emitted.
  - `ippolicy_controller.go`: delete the legacy `Watches`, the `legacy` half
    of `ipPolicyPair`, `adopt`, `setPassive`, the stale-ID clear in
    `syncSurvivors`, and the legacy cases in `writeStatus` and
    `liveTwinCheck`. What remains is a single-object reconcile; move
    it back onto `BaseController` if that reads better.
  - `internal/ippolicy`: drop the legacy compile-time assertion,
    `ReasonSupersededByV1`, and the legacy test fixtures. `Rule.Metadata`
    can become `map[string]string`.
  - `internal/drain`: drop the legacy handler entry and the twin test.
  - Helm: drop the tagged rule blocks, then
    `make helm-update-snapshots` and regenerate `manifest-bundle.yaml`.
  - `.golangci.yml`: delete the `SA1019 ... IPPolicy is deprecated`
    exclusion. `PROJECT`: delete the `group: ingress`, `kind: IPPolicy`
    entry.

## Per-shim catalog: AgentEndpoint CRD group move

### `ngrok.k8s.ngrok.com/v1alpha1 AgentEndpoint` → `ngrok.com/v1 AgentEndpoint`

- **Pattern:** Three-release CRD group move. The general plan, the twin rules,
  and the required stops are in
  [specs/crd-group-migration.md](../../specs/crd-group-migration.md). Tag:
  `LEGACY-agentendpoint-kind`.
- **Why a pair reconciler:** an AgentEndpoint has no remote ID, but it does own
  live state: the agent driver's tunnel, keyed by `namespace/name`. A legacy
  object and its v1 twin address the same tunnel. Two independent controllers
  would both drive it with different specs, and deleting the legacy object
  would close the tunnel the v1 object serves through.
- **R1 — migration release (0.25):**
  - Two CRDs ship. The v1 spec matches the legacy one except `spec.metadata`,
    which is a `map[string]string`. The sub-structs (`EndpointUpstream`,
    `EndpointTLSTermination`, `EndpointMutualTLS`) and the status live in
    `api/ngrok/v1` and are aliased from `api/ngrok/v1alpha1`, so both kinds use
    one Go type and the legacy schema is unchanged. The shared reference and
    traffic policy types (`K8sObjectRef`, `TrafficPolicyCfg`,
    `EndpointWithDomain`, ...) moved the same way, so the domain and traffic
    policy managers serve both kinds unchanged.
  - The legacy kind carries a `deprecatedversion` warning and a Go
    `Deprecated:` comment (`SA1019` excluded in `.golangci.yml`). The v1 CRD
    carries `helm.sh/resource-policy: keep`.
  - `pkg/agent`: `Driver.CreateAgentEndpoint` takes `agent.EndpointSpec`, a
    group-independent view with metadata already in its API string form. A
    legacy object and its v1 twin with the same spec produce equal
    `EndpointSpec`s, so the take-over reuses the live tunnel without a
    rebind.
  - `internal/controller/agent/agent_endpoint_controller.go`: one reconciler
    per pair, `For` the v1 kind and `Watches` the legacy kind with
    `EnqueueRequestForObject`. While v1 is alive it is the only writer; the
    legacy twin is `Ready=True` with reason `SupersededByV1`, and a
    user-created one gets a `DeprecatedAPIGroup` warning event. Deleting
    either twin keeps the tunnel while the other is alive; before closing it,
    the twin is re-read through the `APIReader` and the read fails closed
    (`keepTunnelForTwinRead`). Deleting v1 hands the tunnel back to legacy in
    the same pass.
  - Writers:
    - `pkg/managerdriver` creates and updates v1 AgentEndpoints. Its legacy
      AgentEndpoints are left alone while still desired, so a rollback finds
      them intact, and deleted when no longer desired. Without that, the
      legacy twin would take the tunnel back once the v1 one is deleted.
    - The Service controller owns v1 AgentEndpoints. The first one it
      creates for a Service takes the name of the Service's legacy
      AgentEndpoint (their names come from `GenerateName`, so nothing else
      would pair them). The legacy one is deleted when the Service no longer
      wants an AgentEndpoint. Until the v1 one has a `domainRef`, the
      Service's load balancer status is computed from its legacy twin, so a
      TLS Service doesn't lose its hostname mid-upgrade.
    - Any other legacy AgentEndpoint the Service owns is deleted: it has no
      twin and would serve a second tunnel on the same URL. A rollback to 0.24
      creates one for a Service whose v1 AgentEndpoint was made by 0.25.
  - Drain lists the legacy kind before the v1 kind, so for a twin pair the v1
    delete is the one that closes the tunnel.
  - RBAC: `ngrok.com` `agentendpoints` rules in the api-manager and agent
    roles and the `agentendpoint-{editor,viewer}` roles; the legacy rules are
    tagged.
- **R2 (1.0):** the pair reconciler goes back to a single-kind reconcile on
  the v1 kind. Delete the legacy watch and indexes, `agentEndpointPair`'s
  legacy half, `setPassive`, `liveTwinCheck`, the legacy re-read in
  `closeOrphanedTunnel`, the legacy deletes in the managerdriver and the
  Service controller, and the Service name reuse and status fallback. The
  kind-agnostic finalizer sweeper from the spec strips the legacy finalizers.
  There is no late adoption: an AgentEndpoint has no remote ID.
  - Remove the `helm.sh/resource-policy: keep` marker on the
    `agentendpoints.ngrok.com` CRD, so Helm deletes it on uninstall again.
  - Unlike the kinds with a remote resource, an unmigrated legacy
    AgentEndpoint does not keep running: its tunnel lives in the agent, so it
    goes offline when the 1.0 agent starts. The 1.0 guide must say so.
  - Once the managerdriver's legacy deletes are gone, an Ingress- or
    Gateway-generated legacy AgentEndpoint (no owner reference) outlives its
    source and shows up in the "legacy with no v1 twin" listing as if the user
    had to migrate it. The spec's sweeper only strips finalizers and has no
    delete permission, so R2 must decide who deletes legacy AgentEndpoints
    that carry a controller-name label: the sweeper with added delete RBAC,
    or a one-shot in the managerdriver.
- **R3 (1.1):** `git grep 'LEGACY-agentendpoint-kind'` and delete the rest:
  `api/ngrok/v1alpha1/agentendpoint_types.go` and its CRD, the drain entry,
  the legacy RBAC, the `.golangci.yml` exclusion and the tests tagged for
  deletion. The shared-type aliases in `api/ngrok/v1alpha1/common_types.go`
  go with the last `v1alpha1` endpoint kind.

## Per-shim catalog: CloudEndpoint CRD group move

### `ngrok.k8s.ngrok.com/v1alpha1 CloudEndpoint` → `ngrok.com/v1 CloudEndpoint`

- **Pattern:** Three-release CRD group move. The general plan, the twin rules,
  and the required stops are in
  [specs/crd-group-migration.md](../../specs/crd-group-migration.md). Tag:
  `LEGACY-cloudendpoint-kind`.
- **Why a pair reconciler:** a CloudEndpoint owns a remote ngrok endpoint
  (`ep_...`). Two independent controllers would give a re-stamped manifest a
  second, separately billed endpoint, and deleting the legacy object would
  delete the endpoint the v1 object serves through. So the two kinds are
  reconciled as a pair keyed by `namespace/name`, never by URL (pooling lets
  distinct objects share one), and the v1 object adopts the legacy object's ID.
- **R1 — migration release (0.25):**
  - Two CRDs ship. The v1 spec matches the legacy one except `spec.metadata`,
    which is a `map[string]string`. The legacy kind carries a
    `deprecatedversion` warning and a Go `Deprecated:` comment (`SA1019`
    excluded in `.golangci.yml`). The v1 CRD carries
    `helm.sh/resource-policy: keep`. Both use the plural `cloudendpoints` and
    the short name `clep`.
  - `internal/cloudendpoint`: the kind-agnostic `Resource` interface, the
    conditions helpers (`ReasonSupersededByV1`), the diff, and `Syncer`, which
    pushes one object to the ngrok API and only changes it in memory.
  - `internal/controller/ngrok/cloudendpoint_controller.go`: one reconciler
    with `For` the v1 kind and a tagged `Watches` on the legacy kind. Each pass
    loads both objects of a key and applies the twin rules:
    - v1 adopts a legacy ID when it has none, and persists it first
      (`CloudEndpointAdopted` event). The same applies when v1's own ID no
      longer exists in ngrok (`adoptOverDeadID`): a rollback can leave v1
      holding the ID of an endpoint 0.24 replaced, and adopting the legacy ID
      avoids creating a third endpoint.
    - While v1 is alive it is the only writer. The legacy twin is passive
      (`Ready=True`, reason `SupersededByV1`); a user-created one gets a
      `DeprecatedAPIGroup` warning event, an operator-generated one (controller
      label or Service owner) doesn't. If the legacy twin's ID no longer exists
      in ngrok, it follows v1's ID (or clears), so a rollback reuses v1's
      endpoint.
    - Twins holding different live IDs: v1 stays the only writer, neither
      endpoint is deleted, and a `CloudEndpointIDConflict` warning event is
      emitted on both.
    - A remote endpoint is deleted only when no surviving twin holds its ID.
      The twin is re-read through the `APIReader` first and the read fails
      closed (`cloudEndpointTwinDecision`), including waiting for a v1 twin with
      no ID that may still adopt it. Legacy finalizers stay in R1, and a legacy
      object whose v1 twin is alive releases its finalizer without an ngrok
      call.
    - Adopting a legacy ID applies v1's spec, so a different `spec.url` moves
      the endpoint.
  - Writers:
    - `pkg/managerdriver` (Ingress and Gateway API) creates and updates v1
      CloudEndpoints with the legacy objects' names. A still-desired legacy
      CloudEndpoint is left alone so a rollback finds it intact; one that is no
      longer desired is deleted, before its v1 twin.
    - The Service controller owns v1 CloudEndpoints. Their names come from
      `GenerateName`, so the first one it creates takes the name of one of the
      Service's legacy CloudEndpoints (`pickLegacyCloudEndpointTwin`: one with
      an ID first, then by name), and any other legacy one is deleted. Until the
      v1 object has a `domainRef`, the Service's load balancer status comes
      from its legacy twin.
    - Generated `spec.metadata` is converted with `MetadataToMap`; if any
      annotation value isn't a string, the generated object gets no metadata.
  - `internal/drain`: drains the legacy kind before v1.
  - RBAC: `ngrok.com` `cloudendpoints` rules in the api-manager role and the
    `cloudendpoint-{editor,viewer}` roles, next to the tagged legacy rules.
- **R2 (1.0):** the pair reconciler goes back to a single-kind reconcile on
  the v1 kind.
  - Delete the legacy `Watches` and indexes, `cloudEndpointPair`'s legacy half,
    `adopt`, `adoptOverDeadID`, `syncPassive`, `setPassive`, the twin check, and
    the legacy deletes in the managerdriver and the Service controller
    (including the name reuse and status fallback).
  - Add one-way late adoption: a v1 CloudEndpoint with no ID reads the
    same-named legacy object as `unstructured` and adopts `status.id`, so a late
    re-stamp keeps its endpoint. The kind-agnostic finalizer sweeper strips the
    legacy finalizers. Both are in the
    [R2 plan](../../specs/crd-group-migration.md#r2-10).
  - An unmigrated legacy CloudEndpoint keeps running unmanaged (orphaned) until
    re-stamped. An Ingress- or Gateway-generated legacy CloudEndpoint outlives
    its source once the managerdriver's deletes are gone. As for
    AgentEndpoint, R2 must decide who deletes legacy objects that carry a
    controller-name label: the sweeper only strips finalizers.
- **R3 (1.1):** the legacy CRD, its RBAC and late adoption are deleted.
- **Sweep:** `git grep 'LEGACY-cloudendpoint-kind'` and delete the rest:
  - [ ] `api/ngrok/v1alpha1/cloudendpoint_types.go` (with its accessors
    block) and its CRD (`make generate manifests`), and the keep annotation on
    the `cloudendpoints.ngrok.com` CRD.
  - [ ] `internal/controller/ngrok/cloudendpoint_controller.go`: the legacy
    `Watches` and RBAC markers, `adopt`, `adoptID`, `adoptOverDeadID`,
    `remoteGone`, `syncPassive`, `setPassive`, `isOperatorManagedCloudEndpoint`,
    `twinOf`, the twin decision, and the legacy halves of `cloudEndpointPair`,
    `writeStatus`, and `listCloudEndpoints`. `cloudendpoint_twin_test.go` and
    the tagged `Describe` blocks in the controller tests go too.
  - [ ] `internal/cloudendpoint`: the legacy assertion, `ReasonSupersededByV1`,
    and the legacy diff-test entry. The `Resource` interface stays.
  - [ ] `internal/controller/service/controller.go`: the legacy index, the
    legacy half of `serviceCloudEndpointReconciler`, and its test context.
  - [ ] `pkg/managerdriver`: `listLegacyCloudEndpointsForController` and the
    legacy block in `applyCloudEndpoints`.
  - [ ] `internal/drain`: the legacy handler entry and the twin test.
  - [ ] Helm: the tagged rule blocks, then `make helm-update-snapshots` and
    regenerate `manifest-bundle.yaml`.
  - [ ] `tests/chainsaw/cloudendpoint-migration/`.
  - [ ] `.golangci.yml`: the `SA1019 ... CloudEndpoint is deprecated`
    exclusion.

## Per-shim catalog: user-facing key compatibility (read-side only)

### User-facing annotations (read-side compatibility)

- **Pattern:** Two-release. These are user-written keys — the operator never
  writes them, so there is no write side and no delete-on-reconcile
  migration. The dual-read *is* the user contract, which places its removal
  at the 1.0 major-version boundary rather than the R3 read-side sweep:
  dropping it in a post-1.0 minor would be a user-visible breaking change.
- **R1 (0.24):** `internal/annotations/parser/parser.go` resolves each key
  via `annotationKeyFor` — canonical `ngrok.com/<suffix>` wins on presence,
  legacy `k8s.ngrok.com/<suffix>` is the fallback. All `Extract*` helpers in
  `internal/annotations/annotations.go` inherit this through the parser with
  no signature changes. The Ingress, Gateway, and Service controllers call
  `deprecation.ScanAnnotations` once per reconcile to emit `LegacyAnnotation`
  Warning events per legacy key present.
- **Cleanup (1.0, read-side):** delete the fallback in `annotationKeyFor`
  and the `LegacyAnnotationsPrefix` const, the entire `internal/deprecation`
  package, and the `ScanAnnotations` call sites.

### Gateway TLS option keys (read-side compatibility)

- **Pattern:** Two-release, read-side only (same rationale as user-facing
  annotations; removal at 1.0).
- **R1 (0.24):** `pkg/managerdriver/translate_gatewayapi.go` reads both
  `ngrok.com/terminate-tls.*` and `k8s.ngrok.com/terminate-tls.*`; when both
  prefixes define the same option suffix the canonical key wins,
  deterministically (canonical suffixes are collected before the merge loop
  so precedence never depends on map iteration order). The Gateway controller
  emits a single `LegacyAnnotation` Warning event per reconcile via
  `warnIfLegacyTLSOptions` when any listener uses legacy keys.
- **Cleanup (1.0, read-side):** delete `LegacyTLSOptionKeyPrefix`, the legacy
  case in the options loop, the legacy reserved-key entries, and
  `warnIfLegacyTLSOptions`.

### Service `app-protocols` annotation and `http2` appProtocol value (read-side compatibility)

- **Pattern:** Two-release, read-side only (removal at 1.0).
- **R1 (0.24):** `pkg/managerdriver/utils.go::getProtoForServicePort` reads
  `ngrok.com/app-protocols` (presence-based) and falls back to
  `k8s.ngrok.com/app-protocols`; `knownApplicationProtocols` accepts both
  `ngrok.com/http2` and `k8s.ngrok.com/http2` port `appProtocol` values,
  with a deprecation log on the legacy value in `getPortAppProtocol`. Both
  are read only from backend Services of Ingress/Gateway routes, in
  translator hot paths with no event recorder — legacy hits are log-only
  (`legacy annotation key in use` / `legacy appProtocol value in use`).
- **Cleanup (1.0, read-side):** delete `LegacyAppProtocolsAnnotation`, the
  fallback read, the legacy-value log, and the legacy `k8s.ngrok.com/http2`
  map entry.

### Bindings-forwarder pod identity prefix filter (read-side compatibility)

- **Pattern:** Two-release, read-side only (removal at 1.0).
- **R1 (0.24):** `internal/controller/bindings/forwarder_controller.go::podIdentityFromPod`
  forwards pod annotations under either prefix. Keys are forwarded verbatim,
  so upstream traffic-policy expressions that match on annotation key names
  migrate on the pod owner's schedule, not the operator's.
- **Cleanup (1.0, read-side):** drop the legacy prefix match.

## Per-shim catalog: CRD field renames (`LEGACY-FIELD-MIGRATION`)

CRD field renames are two-release cases (see "When two releases is enough"):
the shim touches no K8s object state beyond the CR itself, and the dual-read
lives in a `Get*` helper that collapses once every stored object has been
rewritten under the new field name. R1 adds the new field and keeps the
legacy field readable; the cleanup release drops the legacy field and the
fallback read. No write-side step is needed for **spec** fields — the
operator only reads spec, so there is nothing to dual-write.

### `Domain.spec.resolves_to` → `resolvesTo` (user-written spec field)

- **R1 — migration release (0.24):** `api/ingress/v1alpha1/domain_types.go`:
  - `ResolvesTo` carries the new `json:"resolvesTo"` tag.
  - `ResolvesToLegacy` (`json:"resolves_to"`) is added, marked
    `Deprecated`, and wrapped in a `LEGACY-FIELD-MIGRATION: BEGIN/END`
    block (separated from its doc comment by a blank line so the marker
    does not leak into the CRD description).
  - `DomainSpec.GetResolvesTo()` prefers `ResolvesTo`, falling back to
    `ResolvesToLegacy`; the fallback return carries a
    `LEGACY-FIELD-MIGRATION (read-side cleanup)` marker.
  - `internal/controller/ingress/domain_controller.go` reads via
    `domain.Spec.GetResolvesTo()` at both call sites, never the fields
    directly.
- **Cleanup release (0.25, #873):** deleted the `ResolvesToLegacy` field and
  the fallback in `GetResolvesTo` (collapsed to `return s.ResolvesTo`).
  `resolves_to` was brand-new in 0.24, so the break window is small; listed
  as a required pre-upgrade step in the 0.25 upgrade guide.

### Note: `BoundEndpoint.spec.endpointURI` → `endpointURL` (removed)

This earlier field rename (#779) predated the `LEGACY-FIELD-MIGRATION`
marker. It followed the same shape — a `Deprecated` `EndpointURI` field plus
a `GetEndpointURL()` dual-read helper — but was not marked with a sentinel.
The cleanup landed via K8SOP-276: `EndpointURI` is deleted, `GetEndpointURL`
is collapsed to direct `EndpointURL` reads, and `endpointURL` is now
required.

## Per-shim catalog: CRD `spec.metadata` type change (`LEGACY-metadata-format`)

This is a different animal from the field renames above. The other CRD
migrations parked the new shape on a **new** `json:` key and let the old key
age out. Here the shape we want (a `map[string]string`) has to live on the key
that is already occupied by string data in the wild (`metadata`). You cannot
passively change the type a live key accepts — existing stored objects hold a
string under `metadata`, and re-typing the key to an object would make them
unreadable by the typed operator and un-appliable. So instead of a rename, the
field becomes **schemaless** for the migration window: the API server accepts
either a JSON string or a JSON object under the same key, and the operator
normalizes both.

- **Pattern:** Two-release (deprecated form, same key). Tag: `LEGACY-metadata-format`.
- **Type:** the field is a bare `json.RawMessage` with
  `+kubebuilder:validation:Schemaless` and `+kubebuilder:pruning:PreserveUnknownFields`
  markers (the same shape as `CloudEndpoint.spec.trafficPolicy.inline`), so
  `encoding/json` and controller-gen handle (un)marshaling and deepcopy — no wrapper
  type. `common.MetadataAPIString` (in `api/common/v1alpha1/metadata_types.go`) turns
  a raw value into the string the ngrok API expects: a legacy string passes through
  verbatim; a flat string→string map is re-marshaled with sorted keys (no spurious
  API diffs); any other JSON (nested, null, or non-string values) is passed through
  unchanged.
- **Affected fields:** `Domain.spec.metadata`, `IPPolicy.spec.metadata` and
  `IPPolicy.spec.rules[].metadata`, `KubernetesOperator.spec.metadata`,
  `CloudEndpoint.spec.metadata`, `AgentEndpoint.spec.metadata`.
- **R1 (0.24):**
  - CRD: the field is schemaless, so both string and object shapes admit. The
    `+kubebuilder:default` stays a **JSON string** (`{"owned-by":"ngrok-operator"}`)
    so defaulted objects remain rollback-safe to a prior release (see below).
  - Controllers read via `common.MetadataAPIString(spec.Metadata)` at every ngrok
    API call site and drift comparison. There is deliberately **no** runtime deprecation event
    for the string form: the only reliable signal that would need it (an object
    that isn't operator-managed) requires ownership-suppression machinery not worth
    its weight, and the strict schema at cleanup rejects the string form at
    admission — a hard error that supersedes any transient event. The deprecation
    lives in the docs (this guide, the migration guide, and the CRD field
    description) only.
  - Operator-generated objects (`pkg/managerdriver/translator.go`) keep writing
    the **string** form via `commonv1alpha1.MetadataFromLegacyString` for
    rollback safety. (Operator-generated Domains are `ngrok.com/v1`, whose
    `spec.metadata` is already a map; see the Domain catalog entry.)
- **R-cleanup:** drop the legacy string branch in `MetadataAPIString` and delete
  `MetadataFromLegacyString`; change the fields from `json.RawMessage` to
  `map[string]string`; flip the CRD default to the object form; switch the
  operator-generated write paths to the map form; make the CRD schema a real
  `additionalProperties: {type: string}` object. Sweep with
  `git grep 'LEGACY-metadata-format'`.

### Why not a rename or a conversion webhook

- **Rename to a new key** (`metadataMap`, etc.) would force users through *two*
  migrations — first onto the interim key, then back onto `metadata` once the
  string field is removed — and leave an awkward field name in the API for the
  whole 0.2x line. Rejected.
- **A storage-version conversion webhook** cleanly retypes a live key, but the
  operator does not otherwise use a conversion webhook, and the planned
  `ngrok.com/v1` group move is itself expected to be a dual-read migration rather
  than a webhook. Not adopting one just for this field.

The cost of the schemaless approach is weaker server-side validation: the API
server no longer enforces string values on the map. The operator normalizes the
supported forms (legacy string, flat string map) and passes any other JSON
through to ngrok unchanged rather than rejecting it — plus the rollback caveat
for object-form adopters documented in the user-facing guide.

## Per-shim catalog: `KubernetesOperator.status.enabledFeatures` type change

Same family as the `spec.metadata` type change above (a live key can't
passively change the shape it accepts), but simpler: `status.enabledFeatures`
is entirely operator-written — no user ever sets it — so there's no
user-authored-legacy-object case to dual-read, and the operator fully
recomputes the field from the ngrok API on every reconcile rather than
merging into existing state, so it self-heals to the current wire format on
the object's next reconcile with no backfill needed.

Landed via #846 with only a read-side shim (`UnmarshalJSON` accepting either
shape), which covers upgrades but not rollback: the *old* operator binary
predates the shim entirely, so it can never be taught to read the array this
release would otherwise write. Caught testing the 0.24 RC: rolling the
operator back to the prior release while the array-shaped status was already
live crashed api-manager (`unable to create KubernetesOperator: json: cannot
unmarshal array into Go struct field ... of type string`) and spammed
agent-manager's reflector with the same decode failure on every `List`. Both
call sites — `controllerutil.CreateOrUpdate`'s `Get` in
`cmd/api-manager.go::createKubernetesOperator`, and the informer's `List` —
decode the *entire* stored object with the old binary's plain-`string`
`EnabledFeatures` field, so the crash is unconditional and has no
workaround short of `kubectl edit --subresource=status` on every existing
object before starting the old binary.

- **Pattern:** Two-release (deprecated form, same key), operator-written
  variant — no coexistence window is needed because there is exactly one
  writer. Tag: `LEGACY-enabledfeatures-format`.
- **Type:** `api/ngrok/v1alpha1/kubernetesoperator_types.go`'s
  `KubernetesOperatorStatus.EnabledFeatures` keeps its final-state type
  (`KubernetesOperatorEnabledFeatures`, an eventual `[]string`) and doc
  comment — only a `+kubebuilder:validation:Schemaless` /
  `+kubebuilder:pruning:PreserveUnknownFields` marker pair is added so the
  CRD accepts whichever shape is actually written this release
  (`+kubebuilder:validation:Type=string` was tried first and rejected by
  controller-gen: `conflicting types in allOf branches in schema: array vs
  string`, because the field's underlying Go type is a slice).
- **R1 (0.24):**
  - `api/ngrok/v1alpha1/kubernetesoperator_status_compat.go`:
    `UnmarshalJSON` (already landed in #846) keeps reading either shape.
    A new `MarshalJSON` writes the legacy comma-separated string — the
    write-side half #846 was missing — so a rollback to the prior release
    can decode status this release wrote.
  - CRD: `status.enabledFeatures` becomes schemaless (no `type:`,
    `x-kubernetes-preserve-unknown-fields: true`) instead of the strict
    `type: array` #846 generated, matching what's actually on the wire.
  - No controller change: `kubernetesoperator_controller.go:308`
    (`ko.Status.EnabledFeatures = ngrokKo.EnabledFeatures`) is unaware of
    the wire format; the shim type's `MarshalJSON`/`UnmarshalJSON` handle
    it transparently.
- **R-cleanup:** delete `MarshalJSON` (write-side cleanup) so the field
  marshals as a plain array again; drop the `Schemaless` /
  `PreserveUnknownFields` markers and regenerate the CRD back to strict
  `type: array`. Keep `UnmarshalJSON` one release longer — an object last
  reconciled under R1 still carries the legacy string until its next
  reconcile — then delete it too (read-side cleanup) along with the
  `KubernetesOperatorEnabledFeatures` type, switching the field to plain
  `[]string`. Sweep with `git grep 'LEGACY-enabledfeatures-format'`.

### Why not a rename or a conversion webhook

Same reasoning as `spec.metadata`: a new field name (e.g.
`enabledFeatureList`) would need its own eventual deprecation once
`enabledFeatures` was free to take the array shape, trading one migration
for two; a conversion webhook is a pattern this operator has deliberately
not adopted anywhere. Unlike `spec.metadata`, there's no user-authored form
to ever reconcile away — once every operator's next reconcile has run
against a release with `MarshalJSON` removed, no object anywhere is left
carrying the string form.
