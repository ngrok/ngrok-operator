# Upgrade from Helm chart 0.25 to 1.0

<!--
Maintainers: every PR that changes user-visible behavior for 1.0 adds to this
guide in the same PR. The design behind the legacy CRD changes is in
specs/crd-group-migration.md (section "R2 (1.0)").
-->

This guide covers upgrading an existing ngrok Kubernetes Operator installation
from Helm chart `0.25.x` to `1.0.x`.

**Upgrade from 0.25 only, and run 1.0 before 1.1.** Both are required stops.
See [Release plan](../specs/crd-group-migration.md#required-stops).

## Before you upgrade: migrate every legacy object while on 0.25

0.25 reconciles each deprecated `v1alpha1` object together with its
`ngrok.com/v1` **twin**: the `ngrok.com/v1` object of the matching kind with
the same namespace and name. The matching kind is the same kind, except that
an `NgrokTrafficPolicy`'s twin is a `TrafficPolicy`. While you are on 0.25,
re-apply every legacy manifest as `ngrok.com/v1` without changing the
namespace or name. The twin takes over the ngrok resource ID (`status.id`) of
the legacy object, so nothing is re-created.

Some fields change shape in `ngrok.com/v1`, for example `spec.metadata` must
be a map of strings, so a legacy manifest may need edits before it applies.
The 0.25 guide has the steps for each kind:
[NgrokTrafficPolicy](upgrading-to-0.25.md#migrate-ngroktrafficpolicy-to-trafficpolicy),
[Domain](upgrading-to-0.25.md#domain-moves-to-ngrokcomv1),
[IPPolicy](upgrading-to-0.25.md#migrate-ippolicy-to-ngrokcomv1),
[AgentEndpoint](upgrading-to-0.25.md#agent-endpoints) and
[CloudEndpoint](upgrading-to-0.25.md#migrate-cloudendpoint-to-ngrokcomv1).

Migrate in this order for each object:

1. Apply the `ngrok.com/v1` object with the same namespace and name.
2. Wait until its `status.id` equals the legacy object's `status.id`.
   AgentEndpoint and NgrokTrafficPolicy have no ID; wait until the v1 object's
   `Ready` condition is `True`.
   If the v1 object already holds a different ID, it keeps that ID, this wait
   never ends, and both objects get an `IPPolicyIDConflict` or
   `CloudEndpointIDConflict` warning event. Resolve it first, as described in
   the 0.25 guide's
   [IPPolicy](upgrading-to-0.25.md#migrate-ippolicy-to-ngrokcomv1) and
   [CloudEndpoint](upgrading-to-0.25.md#migrate-cloudendpoint-to-ngrokcomv1)
   steps.
3. Only then delete the legacy object, if you want to.

Don't delete the legacy object first. Once it is gone, so is its ID. A v1
CloudEndpoint or IPPolicy then creates a new ngrok resource instead of
adopting the old one. (A v1 Domain still finds its reservation by hostname.)

The rest of this guide assumes every legacy object has a v1 twin that holds
its ID, or is ready for kinds without an ID. This command lists the ones that
don't. Run it before upgrading to
1.0, and again before upgrading to 1.1. It prints nothing when you are done,
and prints `ERROR` lines if it cannot read a kind. Ignore kubectl's `Warning:`
lines about deprecated kinds, here and in the commands below.

```bash
tmp=$(mktemp -d)
while read -r legacy v1; do
  crd=$(kubectl get crd "$legacy" --ignore-not-found -o name) \
    || { echo "ERROR: cannot read CRD $legacy"; continue; }
  [ -n "$crd" ] || continue  # legacy CRD not installed
  kubectl get "$legacy" -A -o json > "$tmp/legacy.json" \
    || { echo "ERROR: cannot list $legacy"; continue; }
  kubectl get "$v1" -A -o json > "$tmp/v1.json" \
    || { echo "ERROR: cannot list $v1"; continue; }
  jq -rn --arg res "$legacy" \
    --slurpfile l "$tmp/legacy.json" --slurpfile v "$tmp/v1.json" '
    ($v[0].items | map({key: "\(.metadata.namespace)/\(.metadata.name)",
                        value: {id: (.status.id // ""),
                                ready: (.metadata.generation as $g
                                        | any(.status.conditions[]?; .type == "Ready" and .status == "True"
                                                                     and .observedGeneration == $g))}})
                 | from_entries) as $twins
    | $l[0].items[]
    | "\(.metadata.namespace)/\(.metadata.name)" as $key
    | (.status.id // "") as $id
    | if ($twins | has($key) | not) then "\($res) \($key): no ngrok.com/v1 twin"
      elif $id != "" and $twins[$key].id != $id then "\($res) \($key): v1 twin does not hold ID \($id)"
      elif ($res | test("^(agentendpoints|ngroktrafficpolicies)\\.")) and ($twins[$key].ready | not)
        then "\($res) \($key): v1 twin is not Ready"
      else empty end'
done <<'EOF'
agentendpoints.ngrok.k8s.ngrok.com agentendpoints.ngrok.com
cloudendpoints.ngrok.k8s.ngrok.com cloudendpoints.ngrok.com
kubernetesoperators.ngrok.k8s.ngrok.com kubernetesoperators.ngrok.com
ngroktrafficpolicies.ngrok.k8s.ngrok.com trafficpolicies.ngrok.com
domains.ingress.k8s.ngrok.com domains.ngrok.com
ippolicies.ingress.k8s.ngrok.com ippolicies.ngrok.com
EOF
rm -rf "$tmp"
```

**Migrate AgentEndpoints before you upgrade to 1.0.** An AgentEndpoint's
tunnel runs in the operator's agent, and 1.0 no longer runs tunnels for legacy
AgentEndpoints. A legacy AgentEndpoint with no v1 twin goes offline as soon as
1.0 starts. The other kinds keep serving, unmanaged, until 1.1.

The operator creates its own KubernetesOperator and the endpoints it
generates from Services, Ingresses and Gateways; 0.25 migrates those for you.

## References must name `TrafficPolicy` in `ngrok.com`

Ingress backends and Gateway API routes can point at a traffic policy by kind
and group. 1.0 accepts only `kind: TrafficPolicy` in group `ngrok.com` there,
and rejects `kind: NgrokTrafficPolicy` and group `ngrok.k8s.ngrok.com` instead
of resolving them to the migrated policy, and logs an error for each one.

- A rejected Ingress path is not served.
- A rejected Ingress default backend skips the whole Ingress.
- A rejected `ExtensionRef` filter, on a route rule or on one of its
  `backendRefs`, produces **HTTP 500 instead of forwarding without the
  policy**. A rule-level failure rejects every request matching that rule;
  a backend-level failure rejects requests selected for that backend without
  redistributing its weight. Missing policies and other unresolved
  `ExtensionRef` filters fail closed the same way. Fix the reference to
  restore service; the operator does not alias legacy kind/group names.

Update these references while you are on 0.25, where both forms still work.
These commands list the ones that still use the old names.

```bash
kubectl get ingress -A -o json | jq -r '
  .items[] | . as $i
  | [.spec.defaultBackend, (.spec.rules[]?.http.paths[]?.backend)][]
  | .resource | select(. != null)
  | select((.kind | ascii_downcase) == "ngroktrafficpolicy" or ((.apiGroup // "") | ascii_downcase) == "ngrok.k8s.ngrok.com")
  | "ingress \($i.metadata.namespace)/\($i.metadata.name)"' | sort -u

kubectl get httproutes -A -o json | jq -r '
  .items[] | . as $r
  | .spec.rules[]? | (.filters[]?, .backendRefs[]?.filters[]?)
  | select(.type == "ExtensionRef") | .extensionRef
  | select((.kind | ascii_downcase) == "ngroktrafficpolicy" or ((.group // "") | ascii_downcase) == "ngrok.k8s.ngrok.com")
  | "httproute \($r.metadata.namespace)/\($r.metadata.name)"' | sort -u
```

Both commands print nothing once every reference names `TrafficPolicy` in
`ngrok.com`. References by name alone, such as the `ngrok.com/traffic-policy`
annotation and endpoint `trafficPolicy.targetRef`, need no change.

## Legacy objects lose their ngrok finalizers

1.0 no longer reconciles the deprecated `v1alpha1` kinds:

| Group | Kinds |
| --- | --- |
| `ngrok.k8s.ngrok.com/v1alpha1` | AgentEndpoint, CloudEndpoint, KubernetesOperator, NgrokTrafficPolicy |
| `ingress.k8s.ngrok.com/v1alpha1` | Domain, IPPolicy |

When 1.0 starts, the api-manager removes the operator's finalizers
(`ngrok.com/finalizer` and the older `k8s.ngrok.com/finalizer`) from every
object of these kinds that it watches, and it keeps removing them for as long
as it runs. This is what lets 1.1 delete the legacy CRDs without objects
getting stuck in `Terminating`.

What this means for you:

- **No ngrok resources are changed or deleted.** Removing a finalizer never
  calls the ngrok API. Your reserved domains, IP policies, cloud endpoints and
  the operator registration stay as they are.
- **Deleting a legacy object never deletes its ngrok resource.** With a v1
  twin, the twin keeps managing it. Without one, the ngrok resource is left in
  your account, unmanaged.
- **A missed object can't be migrated on 1.0.** 1.0 never reads a legacy
  object's ID, so a v1 object created on 1.0 gets a new ngrok resource. That
  works for a Domain, which finds its reservation by hostname. For a
  CloudEndpoint or an IPPolicy, delete the old resource in the ngrok
  dashboard or with the ngrok API, and update anything that referenced its ID.
  To keep the ID, roll back to 0.25 and migrate there. An AgentEndpoint has
  no ID, so re-creating it on 1.0 brings it back (see
  [AgentEndpoint](#agentendpoint)).
- **Other finalizers are left alone.** Only the two ngrok keys are removed.
- **`BoundEndpoint` and `BindingConfiguration` are not affected.** They have no
  `ngrok.com/v1` version and stay until bindings is removed.

1.0 relies on every legacy object having been migrated first (see
[Before you upgrade](#before-you-upgrade-migrate-every-legacy-object-while-on-025)).
It removes the finalizers from a legacy object that is being deleted straight
away, without checking its twin. If that object was never migrated, its ID is
gone once it is deleted, as described above.

### Upgrade every release in the cluster

If you run more than one ngrok operator release in a cluster, upgrade all of
them to 1.0. A 1.0 release strips finalizers from legacy objects in the
namespaces it watches, including objects a 0.25 release in the same
namespaces still relies on to clean up ngrok resources.

### Check that no legacy object keeps an ngrok finalizer

Before removing legacy CRDs or upgrading to 1.1, check that this prints
nothing. It prints `ERROR` lines if it cannot read a kind.

```bash
for res in \
  agentendpoints.ngrok.k8s.ngrok.com \
  cloudendpoints.ngrok.k8s.ngrok.com \
  kubernetesoperators.ngrok.k8s.ngrok.com \
  ngroktrafficpolicies.ngrok.k8s.ngrok.com \
  domains.ingress.k8s.ngrok.com \
  ippolicies.ingress.k8s.ngrok.com
do
  crd=$(kubectl get crd "$res" --ignore-not-found -o name) \
    || { echo "ERROR: cannot read CRD $res"; continue; }
  [ -n "$crd" ] || continue  # legacy CRD not installed
  json=$(kubectl get "$res" -A -o json) \
    || { echo "ERROR: cannot list $res"; continue; }
  printf '%s' "$json" | jq -r --arg res "$res" '
    .items[]
    | select(any(.metadata.finalizers[]?; . == "ngrok.com/finalizer" or . == "k8s.ngrok.com/finalizer"))
    | "\($res) \(.metadata.namespace)/\(.metadata.name)"'
done
```

### Remove legacy CRDs only after the operator upgrade completes

Keep `ngrok-crds.legacy.install=true` (the default) during the upgrade from
0.25. Wait for **every** operator and agent rollout to finish, then check the
finalizers above. Removing the CRDs in the same upgrade can make old 0.25 pods
delete remote resources while they still reconcile legacy objects.

Afterward, perform a second Helm upgrade with your normal values and
`--set ngrok-crds.legacy.install=false`. This deletes the six legacy CRDs and
all objects stored under them. It leaves `ngrok.com/v1` and bindings CRDs
installed. The api-manager can restart without the legacy CRDs.

The chart refuses removal while a legacy object still carries an ngrok
finalizer. This check uses live Kubernetes lookups; offline `helm template`
does not run it. GitOps tools that render offline must enforce the staged
rollout and finalizer check themselves. The check does not verify v1 twins,
detect an old operator that could re-add finalizers, or preserve objects held
by unrelated finalizers. Never use it as a substitute for migrating on 0.25
and waiting for all old pods to exit.

For a separately installed `ngrok-crds` chart, set `legacy.install=false` on
that release instead. With `installCRDs=false`, delete the legacy CRDs through
your CRD management process only after the same checks. Once you remove the
CRDs, do not roll back to 0.25 without first restoring them.

### Manual fallback

If an object is still listed, for example because it is outside every 1.0
release's `watchNamespace`, remove the ngrok finalizers by hand. This removes
only the two ngrok keys, keeps every other finalizer, and makes no ngrok API
call.

Like the api-manager, it assumes the object was migrated, so it does not check
for a v1 twin. If the object is being deleted and was never migrated, its ID
is lost.

The `resourceVersion` in the patch makes it fail instead of overwriting a
change made since the object was listed; run it again if it does.

```bash
for res in \
  agentendpoints.ngrok.k8s.ngrok.com \
  cloudendpoints.ngrok.k8s.ngrok.com \
  kubernetesoperators.ngrok.k8s.ngrok.com \
  ngroktrafficpolicies.ngrok.k8s.ngrok.com \
  domains.ingress.k8s.ngrok.com \
  ippolicies.ingress.k8s.ngrok.com
do
  crd=$(kubectl get crd "$res" --ignore-not-found -o name) \
    || { echo "ERROR: cannot read CRD $res"; continue; }
  [ -n "$crd" ] || continue  # legacy CRD not installed
  json=$(kubectl get "$res" -A -o json) \
    || { echo "ERROR: cannot list $res"; continue; }
  printf '%s' "$json" | jq -r '
    .items[]
    | select(any(.metadata.finalizers[]?; . == "ngrok.com/finalizer" or . == "k8s.ngrok.com/finalizer"))
    | [ .metadata.namespace,
        .metadata.name,
        .metadata.resourceVersion,
        ([.metadata.finalizers[] | select(. != "ngrok.com/finalizer" and . != "k8s.ngrok.com/finalizer")] | tojson)
      ] | @tsv' |
  while IFS=$'\t' read -r ns name rv keep; do
    kubectl patch "$res" "$name" -n "$ns" --type=merge \
      -p "{\"metadata\":{\"resourceVersion\":\"$rv\",\"finalizers\":$keep}}"
  done
done
```

## KubernetesOperator

1.0 reconciles only the `ngrok.com/v1` KubernetesOperator, which api-manager
creates for its release. A leftover `ngrok.k8s.ngrok.com/v1alpha1`
KubernetesOperator is ignored apart from losing its finalizer, and the
uninstall hook no longer deletes it before draining. Nothing to do if you
upgraded through 0.25 (see [Upgrading to 0.25](upgrading-to-0.25.md)).

## AgentEndpoint

1.0 reconciles only `ngrok.com/v1` AgentEndpoints. A
`ngrok.k8s.ngrok.com/v1alpha1` AgentEndpoint without a `ngrok.com/v1` twin
stays in the cluster, but its endpoint goes offline as soon as the 1.0 agent
starts. Migrate each one on 0.25 first, as described in the
[0.25 guide](upgrading-to-0.25.md#agent-endpoints).

An AgentEndpoint has no ngrok ID, so unlike the other kinds a missed one can
still be re-created as `ngrok.com/v1` on 1.0, and its endpoint comes back
online.

## CloudEndpoint

1.0 reconciles only `ngrok.com/v1` CloudEndpoints. A
`ngrok.k8s.ngrok.com/v1alpha1` CloudEndpoint stays in the cluster but no
longer updates or deletes its ngrok endpoint. Migrate each one on 0.25 first,
as described in the
[0.25 guide](upgrading-to-0.25.md#cloud-endpoints).

A v1 CloudEndpoint created on 1.0 for a legacy one gets a new endpoint, not
the legacy endpoint's ID. The old endpoint keeps its URL until you delete it in
the ngrok dashboard or with the ngrok API, so the new one can't take that URL
unless both enable pooling.

## IPPolicy

1.0 reconciles only the `ngrok.com/v1` IPPolicy. A leftover
`ingress.k8s.ngrok.com/v1alpha1` IPPolicy is ignored apart from losing its
finalizer: 1.0 neither updates nor deletes its ngrok IP policy. Nothing to do
if you migrated on 0.25 (see [Upgrading to 0.25](upgrading-to-0.25.md)). A v1
IPPolicy first created on 1.0 gets a new IP policy ID, so update any
`restrict-ips` traffic policy that names the old `ipp_...` ID.
