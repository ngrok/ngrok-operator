# CRD Group Migration

Internal plan for moving every operator CRD from the `v1alpha1` groups
(`ngrok.k8s.ngrok.com`, `ingress.k8s.ngrok.com`) to `ngrok.com/v1` without
downtime and without manual pre-upgrade steps. The user-facing upgrade guide
is [migration-v1.md](migration-v1.md).

## Why this needs a plan

- **No conversion webhook.** A webhook converts versions within one CRD. It
  cannot cross groups, so a legacy object and its `ngrok.com/v1` replacement
  are two objects with separate storage.
- **User manifests live in user repos.** Nothing the operator does removes the
  need for users to re-stamp `apiVersion` once. The plan keeps that the only
  required user action, done on the user's schedule.
- **Legacy finalizers block CRD removal.** Every legacy finalizer must be gone
  before the chart drops a legacy CRD.
- **Kinds own remote state.** Deleting a legacy object must not delete an ngrok
  resource that its v1 replacement now serves.

## Release plan

All kinds move together in each release, TrafficPolicy included.

| Release | Version | Behavior |
|---------|---------|----------|
| R1 | 0.25 | Serve both kinds. v1 adopts the legacy object's ID and wins. Legacy finalizers stay. New v1 CRDs carry `helm.sh/resource-policy: keep`. |
| R2 | 1.0 | Legacy kinds are unsupported. The only legacy work left is stripping ngrok finalizers from every legacy object. Legacy CRDs and their Go types stay installed (opt-in removal). The keep annotation is removed. |
| R3 | 1.1 | Legacy CRDs, their Go types, the opt-in value and the finalizer sweeper are deleted. |

### Required stops

**0.25 and 1.0 are both required stops.** Skipping either breaks things:

| Skip | Result |
|------|--------|
| 0.24 → 1.0 | No adoption pass ran while both kinds were served. Second KubernetesOperator registration, new IPPolicy IDs (breaking traffic policies that reference the old ones), duplicate endpoints. |
| 0.25 → 1.1 | The same race the three-release plan avoids: 0.25 pods still running process the CRD-driven deletes and remove the ngrok resources behind unmigrated objects. Finalizers on everything else hold the legacy CRDs `Terminating`. |

The chart enforces both stops with a `fail` when the installed version is
outside the allowed range. The template reads the installed chart version with
`lookup` on the existing api-manager Deployment's `helm.sh/chart` label.
`lookup` returns nothing during `helm template` and dry runs, so the guard is
skipped there. The exact mechanism is up to the implementing PR. Release notes
for 1.0 and 1.1 also name the required stop.

### Why three releases and not two

Merging R2 and R3 (1.0 drops the legacy CRDs) is possible, but during the
rollout the old 0.25 pods also see the CRD-driven deletes. For a legacy object
the user never migrated, 0.25 runs its normal delete and removes the ngrok
resource. With three releases the same object ends up orphaned and still
serving. R3 is a chart-only change, so the extra release costs almost nothing.

Merging R1 and R2 is not possible: zero downtime with no manual step needs one
release that serves both kinds while users re-stamp manifests.

## Kinds in scope

| Kind | Legacy group | Created by | Remote state | Notes |
|------|--------------|------------|--------------|-------|
| TrafficPolicy (was NgrokTrafficPolicy) | `ngrok.k8s.ngrok.com` | User | None | Done (#875). Controllers are v1-only in 1.0 (K8SOP-362). Different plural, so no twin key collision. |
| KubernetesOperator | `ngrok.k8s.ngrok.com` | Operator | KO registration | Operator-only. No user action. |
| IPPolicy | `ingress.k8s.ngrok.com` | User | IP policy + rules | Traffic policies reference the `ipp_...` ID directly. The ID must survive through 1.0; never auto-create a replacement. |
| Domain | `ingress.k8s.ngrok.com` | User and operator (`ensureDomains`) | Reserved domain | Re-reserving finds the existing domain, so duplicates are harmless. |
| CloudEndpoint | `ngrok.k8s.ngrok.com` | User and operator (Ingress, Gateway, Service) | Cloud endpoint | Pooling allows several objects on one URL. Each object is billed. |
| AgentEndpoint | `ngrok.k8s.ngrok.com` | User and operator | Agent tunnel | Same pooling and billing concern. |

**Out of scope:** BoundEndpoint and BindingConfiguration. The Kubernetes
bindings feature was removed in 1.0, so they are dropped rather than moved.
The BoundEndpoint CRD stays inert in 1.0, where the finalizer sweeper covers
it. 1.1 deletes it with the other legacy CRDs.

## Twin rules (R1)

A legacy object and a v1 object of the same kind with the same namespace/name
are **twins**. Every kind's R1 controller follows these rules. Divergence
between kinds must be listed under [Exceptions](#exceptions).

1. **Twin key is namespace/name.** Never the URL: pooling lets distinct objects
   share a URL legitimately, and each of those must keep its own endpoint.
2. **One reconciler per kind** watches both kinds and enqueues the same
   namespace/name key. A single workqueue key means controller-runtime never
   reconciles both halves of a pair concurrently. Two controllers would each
   read the twin from their own cache and race on irreversible steps.
3. **v1 adopts the legacy ID first.** If v1 has no ID and legacy has one, v1
   takes it and persists status before any other step.
4. **One writer per pair.** When both exist, only v1 calls the ngrok API or
   the agent driver. Legacy is passive: no API calls, a `SupersededByV1`
   reason, and a `DeprecatedAPIGroup` warning event.
5. **Delete remote state only when no live twin holds it, and fail closed.**
   Before an irreversible delete, re-read the twin through the uncached
   `APIReader`. The two kinds use separate informers, so the cache can be
   stale. Interpret the read strictly:
   - NotFound, or the twin's kind is not served (NoMatch): no twin. Proceed.
   - Forbidden: treat the twin as present. Skip the delete. On rollback, RBAC
     reverts before the CRDs do, so this happens in practice.
   - Any other error: requeue.
6. **Deleting v1 hands control back to legacy.** Legacy becomes the writer
   again on the next pass.
7. **R1 never deletes a legacy object because a v1 twin exists**, including
   operator-created ones. After `helm rollback` to 0.24, the old operator needs
   the legacy object with its ID intact. Without it, 0.24 creates a second
   endpoint: a duplicate in the pool and on the bill. A generator deletes a
   legacy object together with its v1 twin once its source wants neither.
8. **Legacy finalizers stay in R1.** R2 strips them all. This keeps R1 simpler:
   no re-stamp logic when v1 is deleted.
9. **Deleting a twinned legacy object releases its finalizer without an ngrok
   call.** The user migration path is "apply v1, then delete legacy". When a
   live v1 twin holds the ID (rule 5), the R1 controller removes the legacy
   finalizer and leaves the remote resource alone. Otherwise the delete hangs.
10. **Drain deletes legacy before v1.** For a pair that shares an ID, the
    legacy delete skips the remote resource (rules 5 and 9) and the v1 delete
    removes it once.

### Exceptions

- **KubernetesOperator, rule 4.** No `DeprecatedAPIGroup` warning event on
  the legacy object. Users never write it, so there is nothing to act on.
- **KubernetesOperator, rule 6.** The operator creates its KubernetesOperator
  only at startup, so nothing recreates or hands control back mid-run.
  Deleting the v1 object while a legacy twin exists skips the drain and the
  ngrok delete, releases the v1 finalizer, and emits `LegacyTwinSkippedDrain`.
- **CloudEndpoint, rule 3 extension.** v1 also adopts a live legacy ID when
  its own ID no longer exists in ngrok, instead of recreating. A rollback
  creates this state: 0.24 gives a legacy object a new endpoint, and the
  roll-forward finds v1 holding the ID of one that was since replaced. The
  mirror case: when legacy's ID no longer exists, legacy follows v1's ID (or
  clears), so the dead ID is never adopted again and a rollback reuses v1's
  endpoint. Twins holding different live IDs get a `CloudEndpointIDConflict`
  event and neither endpoint is deleted.
- **CloudEndpoint, rule 5 wait.** A deleted legacy object whose v1 twin has no
  ID yet requeues for a second before deciding, since v1 may still adopt the
  ID. Drain never waits.
- **CloudEndpoint, Service twin selection.** A Service's endpoints are named by
  `GenerateName`, so its first v1 object takes the name of one of its legacy
  objects (one with an ID preferred, then the lowest name); other legacy
  objects it owns are deleted.
- **KubernetesOperator, rule 10.** Deleting the KubernetesOperator is what
  starts the drain, so the general drain ordering does not apply to it.
- **Domain, rule 3.** A reservation belongs to one hostname, so v1 adopts the
  legacy ID only when both name the same hostname. A v1 Domain for another
  hostname creates or finds its own reservation instead.
- **Domain, rule 5.** A twin also holds the reservation when it names the same
  hostname but has no ID yet: it is about to find that same reservation by
  hostname. This only skips more deletes than the rule requires.
- **AgentEndpoint and CloudEndpoint, rule 4 event.** No `DeprecatedAPIGroup`
  event on a legacy object the operator generated (one with a controller-name
  label or a Service owner). The operator migrates those itself, so the user
  has nothing to act on.
- **AgentEndpoint and CloudEndpoint, rule 4 status.** The legacy twin is
  marked `SupersededByV1` even when the v1 sync failed (for CloudEndpoint,
  unless v1's status write failed). v1 is the writer
  either way, and the v1 object reports the failure. IPPolicy and Domain mark
  legacy passive only after a successful v1 sync.

### Per-kind application

- **IPPolicy:** Jack's stack (#913-#919) implements the rules. It keeps
  registering legacy finalizers on passive objects, consistent with rule 8.
  Check rule 5 handles Forbidden as "twin present".
- **Domain:** `ensureDomains` creates a v1 Domain only when no legacy Domain
  with that name exists, or when the existing legacy Domain is controlled by
  the operator (it carries the operator's controller labels; the v1 Domain is
  then a copy of its spec). Operators before 0.25 also stamped those labels on
  a user's Domain that an endpoint used, so such a Domain is copied too, with
  its spec intact. A user-created legacy Domain may carry custom fields
  (description, `resolvesTo`), so the user re-stamps it. If the user deletes
  the legacy Domain without creating a v1 one, or if R2 leaves it inert,
  `ensureDomains` then creates the default v1 Domain.
- **CloudEndpoint:** Implemented by
  `internal/controller/ngrok/cloudendpoint_controller.go` and
  `internal/cloudendpoint`; the kind-agnostic `Resource` interface lets both
  kinds share one `Syncer`. Behaviors beyond the twin rules are under
  [Exceptions](#exceptions). The v1 CRD carries the keep annotation
  and both CRDs use the plural `cloudendpoints` and the short name `clep`.
- **CloudEndpoint / AgentEndpoint, operator-generated:** The generator writes
  v1 objects with the same name. Rules 3-4 hand ownership over. The legacy
  object stays (rule 7) until R2 makes it inert, unless its source no longer
  wants it: then the generator deletes both halves, legacy first. Otherwise
  rule 6 would hand the tunnel back to the stale legacy object once the v1
  twin is deleted. A Service's legacy AgentEndpoint that isn't its v1
  object's twin, which a rollback creates, is deleted too. Users do nothing.
  Service-owned endpoints are named by `GenerateName`, so the Service
  controller gives the first v1 object the name of the Service's legacy object;
  without that no twin forms.
- **AgentEndpoint handoff:** The agent driver keys tunnels by `namespace/name`
  (`statusID`, `internal/controller/agent/agent_endpoint_controller.go`).
  `CreateAgentEndpoint` is a no-op when the stored config equals the new one
  (`pkg/agent/driver.go`). A twin with an identical spec therefore reuses the
  live tunnel. A differing spec rebinds make-before-break (pooled bind first,
  then close). Rule 4 must hold, or two objects with different specs flap the
  same slot. Rule 5 must hold, or deleting legacy closes the tunnel v1 serves
  through. The v1 spec must reach the driver as the type the driver takes.
  Implemented by `internal/controller/agent/agent_endpoint_controller.go`; the
  driver takes `agent.EndpointSpec`, which both kinds convert to, so equal
  specs compare equal and the take-over doesn't rebind.
- **KubernetesOperator:** Branch
  `alex/k8sop-318-move-kubernetesoperator-from-v1alpha-to-v1-and-migrate-api`.
  The v1 object adopts the legacy twin's `status.id` (rule 3) and falls back
  to `findExisting` matching only when the twin has none. The uninstall hook
  deletes both kinds by fully qualified name, and fails before the v1 delete
  if the legacy object is still there, since that delete would skip the
  drain. Per rule 8 the branch keeps the legacy
  finalizer and drops the `ngrok.com/superseded-by` annotation. See
  [Exceptions](#exceptions) for rules 6 and 10.

## R2 (1.0)

- **Pair reconcilers are deleted.** v1 controllers go back to plain
  single-kind controllers on `BaseController`.
- **No late ID adoption.** Users migrate every legacy object on 0.25 before
  upgrading, so 1.0 never reads a legacy object's ID. A v1 object created on
  1.0 gets a new ngrok resource (a Domain finds its reservation by hostname).
  The drainer drops its legacy entries for the same reason.
- **Legacy kind names in references are rejected.** Ingress backend
  `resource` refs and HTTPRoute `ExtensionRef` filters that name kind
  `NgrokTrafficPolicy` or group `ngrok.k8s.ngrok.com` fail with an error that
  names kind `TrafficPolicy` in group `ngrok.com`. They are not aliased to the
  v1 kind, because nothing outside the sweeper reads the legacy groups in 1.0.
  The 0.25 and 1.0 upgrade guides tell users to update these references
  before upgrading.
- **Legacy finalizer sweeper** (`internal/legacy`, K8SOP-365). One
  kind-agnostic controller per legacy GVK in api-manager:
  - Watches each legacy GVK as `PartialObjectMetadata` (metadata only), so no
    legacy Go types or scheme registration is needed. The `v1alpha1` API
    packages stay until 1.1 anyway, with the CRDs they generate.
  - Removes ngrok finalizers under both prefixes. Leaves other finalizers
    alone. Patches with an optimistic lock, so a finalizer another controller
    adds at the same moment is never lost.
  - Releases live and deleting objects alike, without reading the v1 twin.
    This relies on the 1.0 upgrade requirement that every legacy object was
    migrated on 0.25, so its v1 twin already holds the remote ID. An object
    deleted without being migrated loses its ID and leaves its remote
    resource in place.
  - Skips a GVK that is not installed (NoMatch) instead of failing.
  - Also covers BoundEndpoint, which has no v1 kind. Its cache is pinned to
    the release namespace, where the bindings poller created them.
  - RBAC: get, list, watch and patch on the legacy groups.
  - The 0.25 pair reconcilers stop adding the finalizer to legacy objects in
    the same change, so the two never fight over it. Until the pair
    reconcilers are deleted, deleting a legacy object with no v1 twin leaves
    its remote resource in place, as R2 intends.
  - Runs in the binary rather than as a Helm hook. During the rollout, 0.25
    pods can re-add finalizers, and a watch catches that where a one-shot job
    would not. It also covers `installCRDs=false` installs.
- **Unmigrated objects.** A legacy object with no v1 twin becomes inert. Its
  ngrok resource keeps running unmanaged (orphaned). A re-stamp on 1.0
  creates a new ID; to keep the ID, roll back to 0.25 and migrate there. The
  1.0 upgrade guide says so and includes a command that lists legacy objects
  with no v1 twin.
  AgentEndpoint is the exception: its tunnel lives in the agent process, so
  an unmigrated legacy AgentEndpoint goes offline when 1.0 starts. The guide
  says that instead.
- **Opt-in legacy CRD removal.** The `ngrok-crds` subchart gets a value,
  set from the operator chart as `ngrok-crds.legacy.install` (default
  `true`). Once 1.0 is running and no legacy object carries an ngrok
  finalizer, users can set it to `false` and upgrade. Helm then deletes the
  legacy CRDs and they stay deleted. A manual `kubectl delete crd` is not
  durable for Helm-managed CRDs, so the guide points chart users at the value.
  `installCRDs=false` users delete the CRDs directly.

### Idea, not committed: unmigrated-object guard

A pre-upgrade check that refuses to upgrade to 1.1 while stateful legacy
objects (IPPolicy, user Domain, user endpoints) have no v1 twin. Loud failure
instead of losing the ID. Documenting it is the current plan.

## R3 (1.1)

- Delete the legacy CRD templates, the legacy Go types, the `legacy.install`
  value, the finalizer sweeper, and the legacy RBAC.
- Any legacy object still stored is removed with its CRD. Because R2 stripped
  the finalizers, deletion completes and no ngrok API call is made.
- The chart refuses upgrades from versions older than 1.0 (see
  [Required stops](#required-stops)).

## kubectl plural ambiguity

Both CRDs of a moved kind share a plural (`domains`, `ippolicies`, ...).
`kubectl get <plural>` resolves to one group by discovery order. Verified on a
1.35 kind cluster with kubectl 1.37, using throwaway CRDs in the real groups:

| Groups defining the plural | `kubectl get <plural>` resolves to |
|----------------------------|------------------------------------|
| `ngrok.com` and `ngrok.k8s.ngrok.com` | `ngrok.com` (v1) |
| `ngrok.com` and `ingress.k8s.ngrok.com` | `ingress.k8s.ngrok.com` (legacy) |

So **Domain and IPPolicy resolve to legacy** while both CRDs exist.
KubernetesOperator, CloudEndpoint and AgentEndpoint resolve to v1.

- Docs, examples, hooks and support runbooks use fully qualified names
  (`domains.ngrok.com`, `ippolicies.ngrok.com`) from R1 until R3.
- In 1.0 the legacy list is inert but still shown by `kubectl get domains`.
  The opt-in CRD removal fixes this early for users who care.
- Older releases are affected too: the 0.24.2 cleanup hook runs
  `kubectl delete kubernetesoperator <release>` with the bare name, which
  resolves to `ngrok.com` once the v1 CRD exists. See
  [Helm rollback](#helm-rollback).

## Helm rollback

Accepted as rare. The plan does not add code for these cases, but the upgrade
guide documents them.

- **R1 → 0.24:** The v1 CRDs carry the keep annotation, so they and their
  objects survive. 0.24 serves the legacy objects, which still hold their IDs
  (rule 7).
- **v1-only objects after R1 → 0.24.** Objects created after the upgrade have
  no legacy twin, and 0.24 ignores them:
  - Their AgentEndpoint tunnels go down. Their CloudEndpoints keep running
    unmanaged.
  - Deleting one while on 0.24 hangs on its finalizer.
  - An Ingress, Gateway or Service created after the upgrade only had a v1
    CloudEndpoint. 0.24 regenerates a legacy one with no ID, which creates a
    second endpoint next to the unmanaged v1 one: a duplicate in the pool and
    on the bill.
- **Rollback, then uninstall.** Worse than one stuck object:
  - The 0.24.2 hook deletes `kubernetesoperator <release>` by bare name, which
    resolves to `ngrok.com`. The 0.24 hook role cannot touch that group, gets
    Forbidden, and nothing drains.
  - Drain is what removes finalizers from managed objects. Without it, every
    legacy object that still has a finalizer is stuck `Terminating` when Helm
    deletes the legacy CRDs. The v1 CRDs and objects stay (keep annotation).
  - With the default `drainPolicy: Retain`, ngrok resources are kept anyway.
    With `Delete`, they are orphaned.
  - **Avoid it:** before uninstalling a rolled-back release, run
    `kubectl delete kubernetesoperators.ngrok.k8s.ngrok.com <release> -n <ns>`.
    0.24 then drains normally.
  - **Clean up after it:** patch `metadata.finalizers` to `null` on every
    stuck legacy object. Then do the same for every v1 object and delete the
    leftover v1 CRDs, which uninstall leaves behind because of the keep
    annotation.
- **Uninstall in R1.** `helm uninstall` leaves the kept `ngrok.com` CRDs
  behind, whether they come from the operator chart or a separate
  `ngrok-crds` release. After a drain with `drainPolicy: Delete` they hold
  no operator-managed objects. `Retain` only strips finalizers, so they keep
  the v1 objects. A reinstall into the same release name and namespace adopts
  them. Delete them by hand to
  remove them.
- **R2 → R1:** Legacy CRDs are still installed. R1 resumes dual-read, and v1
  objects win.

## Accepted R1 gaps

Behavior found in review and live testing that R1 does not fix. Each was
judged rare, self-inflicted, or cheaper to document than to handle. Don't
reopen these without a new reason; the ones that need later work have a
ticket.

- **Going back to legacy after changing v1.** Deleting a generated v1 object
  by hand hands control to its legacy twin, which still has the spec from
  the upgrade, until the next event on its Ingress, route or Service
  recreates the v1 object. On 0.24 the same delete was an outage. Likewise,
  a rollback to 0.24 only knows the legacy objects: anything created or
  changed through `ngrok.com/v1` after the upgrade (new sources, references
  to an `ngrok.com/v1` TrafficPolicy) breaks or briefly drops while rolled
  back. Undo the v1 changes before rolling back.
- **Uninstalling after a rollback** leaves the `ngrok.com` objects created
  after the upgrade, with finalizers, in the kept CRDs. The guide covers the
  KubernetesOperator and Domain cleanup only.
- **Deleting CRDs by hand.** Deleting a kept `ngrok.com` CRD deletes every
  object of that kind for every release sharing it. Deleting a legacy CRD
  before R3 works until the operator restarts, then the operator crash-loops
  because it watches the legacy kind. 1.0 should start without the legacy
  CRDs.
- **Forbidden twin read.** Rule 5 keeps the remote resource and logs at Info
  only; nothing reconciles it once RBAC is restored.
- **Non-string metadata.** A non-string value in the `ngrok.com/metadata`
  annotation drops all of a generated endpoint's metadata. The v1 CRDs
  reject non-string values on objects users write; annotations can't be
  validated.
- **Foreign finalizers with several agents.** A Terminating AgentEndpoint
  that another finalizer holds stays bound on the agent replicas that
  didn't remove ours, until that finalizer clears.
- **No warning on legacy-only user objects.** `DeprecatedAPIGroup` fires
  only once a legacy object has a v1 twin; `kubectl apply` warnings are the
  only signal before that.
- **Generator `AlreadyExists`.** The managerdriver skips a create that
  returns `AlreadyExists`, usually cache lag, and the next sync applies it.
- **Re-stamp recipe.** The documented `jq` filters stop on
  `spec.metadata: ""`; set it by hand.
- **CloudEndpoint IDs a user or another tool damaged.** A legacy `status.id`
  that isn't a valid ID (ngrok answers 400, not 404) is never repaired, and
  deleting that object hangs on its finalizer. A legacy ID that was cleared
  doesn't follow v1's again, so a rollback creates a second endpoint.
- **`SupersededByV1` during an ID conflict.** The guide's listing calls
  `SupersededByV1` objects safe to delete. During a `CloudEndpointIDConflict`
  the legacy object is `SupersededByV1` but holds its own live endpoint, which
  deleting it deletes.
- **Legacy free-form metadata with large numbers.** `MetadataEqual` decodes
  numbers as `float64`, so a change between two large integers isn't pushed.
- **Changing a CloudEndpoint's URL.** ngrok doesn't reliably route a cloud
  endpoint after its URL is updated (an ngrok platform issue), which also
  affects handing an endpoint back to a legacy twin with a different URL.
- **Agent rollout at scale** (K8SOP-333, from before R1). A new agent pod is
  Ready before it rebinds its endpoints, so with one agent replica a large
  install has a gap of up to about 30s on upgrade or rollback. Run two agent
  replicas for the upgrade.
- **Kept CRDs and later installs.** After an uninstall, the kept CRDs still
  carry the old release's Helm ownership, so switching to a separate
  `ngrok-crds` release fails until they're deleted or re-annotated. A 0.24
  release installed on a cluster that once ran 0.25 can't drain on
  uninstall: its bare `kubernetesoperator` name resolves to the kept
  `ngrok.com` kind.

## Verification per kind PR

- Envtest coverage for each twin state: legacy only, v1 only, both
  with the same ID, both with different IDs, and deletes of each half.
- Rule 5 coverage: a twin read that returns Forbidden skips the delete; any
  other error requeues. Envtest cannot produce these errors, so table-test
  the pure function that classifies them.
- Live upgrade in kind: 0.24 → R1 with real ngrok resources. Confirm remote
  IDs are unchanged, requests continuously succeed through migration (apply
  v1, delete legacy), and no duplicate endpoint appears in the ngrok API.
- Leader election ID is identical in 0.24 and R1 (`<fullname>-leader` today),
  so the two api-managers never both write during the rolling update.
- Rollback R1 → 0.24: legacy objects serve with the same IDs, and no duplicate
  remote resources appear.
- Uninstall drain removes every remote resource exactly once.
