# Passivity shims and migration strategy

This document is for ngrok-operator maintainers. It describes how we stage
backwards-incompatible changes across multiple releases using **passivity
shims** — small pieces of read-side and/or write-side compatibility code
that let an older operator coexist with a newer one during rolling
upgrades and (where possible) survive a `helm rollback`. User-facing
instructions belong in release-specific upgrade guides under `docs/`, such as
[`docs/upgrading-to-1.0.md`](../upgrading-to-1.0.md). A PR that ships any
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

Rollback from R1 to the prior release works because the legacy key is
still on every object the operator wrote. Rollback from R2 to R1 works
because R1 reads both prefixes *and* dual-writes, so any R2-stamped
object gets re-stamped with the legacy key on next reconcile. Rollback
from R3 to R2 works because R2 still reads both prefixes.

The `k8s.ngrok.com/` → `ngrok.com/` rename used it for operator-written
labels and annotations, with R1 in 0.24, R2 in 0.25 and R3 in 1.0.

## When two releases is enough

R3 exists to migrate legacy-only objects safely. You can skip it —
collapsing R2 and R3 into a single cleanup release — when *either* of the
following conditions holds:

- **The migration touches no K8s object state.** Function signatures,
  in-memory data, internal RPCs, CRD storage-version conversions with a
  webhook. No reconcile churn, no external watchers reading the legacy
  shape. The `endpointURI` → `endpointURL` rename in #779 is close to
  this: the dual-read lived in `BoundEndpoint.Spec.GetEndpointURL()`, so
  once every stored object has been migrated through the API, the helper
  can collapse without a separate read-side release.

- **An operator-driven backfill guarantees 100% coverage before R2
  ships.** An init job or startup pass that lists every affected object
  and rewrites it under the new prefix. We don't have this pattern in
  the repo today; adopting it trades "one more release in the pipeline"
  for "a backfill that has to be defensive against every shape of
  legacy state, including objects that appear during the backfill."

Unless one of these holds, stick with the three-release default.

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

The `k8s.ngrok.com/finalizer` → `ngrok.com/finalizer` rename used it, with R3
in 1.0.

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
line marker on each piece instead, and have each marker name what it covers. One
marker whose text describes lines further down is the failure mode to avoid:
the sweep deletes what sits under the marker and silently leaves the rest.

Markers say what *kind* of cleanup they are: a `(write-side cleanup)`
marker stops dual-writing the legacy key, a `(read-side cleanup)` marker
stops reading it. That distinction is the load-bearing part — write-side
cleanup must ship a release before read-side cleanup, or a rollback to the
previous release can no longer find legacy-stamped objects. Prefer the
cleanup-kind label over a release number in the marker text, since the
target version may still change. The sentinel exists so each cleanup release is a single, auditable sweep rather than
archaeology.

Give each migration its own tag, so migrations that ship on different
release cadences have independent cleanup sweeps.

One CRD-specific gotcha: the doc comment immediately above a struct field
becomes that field's description in the generated CRD (`kubectl explain`).
A marker placed there would leak implementation detail into user-facing API
docs, so separate the marker from the field's doc comment with a blank
line — controller-gen only reads the contiguous comment block directly
above the field.

No migration is in flight, so the code carries no `LEGACY-*` markers.
`git grep 'LEGACY-'` should find only this guide. Pick a new tag for the next
migration.

## Past migrations

1.1 finished every migration that began in 0.24: the `k8s.ngrok.com/` →
`ngrok.com/` prefix rename, the CRD field renames, the move of every CRD to
`ngrok.com/v1` (including `NgrokTrafficPolicy` → `TrafficPolicy`), and the
`spec.metadata` and `status.enabledFeatures` type changes. 1.1 also deleted
the `v1alpha1` CRDs and the 1.0 finalizer sweeper.

For each shim's release-by-release design, read this guide
[as of 1.0.0](https://github.com/ngrok/ngrok-operator/blob/ngrok-operator-1.0.0/docs/developer-guide/passivity-shims.md),
together with
[`specs/crd-group-migration.md`](https://github.com/ngrok/ngrok-operator/blob/ngrok-operator-1.0.0/specs/crd-group-migration.md)
at the same tag. The user-facing steps are in the upgrade guides under
`docs/`.
