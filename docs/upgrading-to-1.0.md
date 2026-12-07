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
[AgentEndpoint](upgrading-to-0.25.md#migrate-agentendpoint-to-ngrokcomv1) and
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
- **Migrate a missed object the same way as on 0.25:** apply the v1 twin,
  wait for it to hold the legacy ID, then delete the legacy object. If you
  already deleted the legacy object, re-creating it as `ngrok.com/v1` works for
  a Domain, which finds its reservation by hostname. For a CloudEndpoint or an
  IPPolicy it creates a new ngrok resource; delete the old one in the ngrok
  dashboard or with the ngrok API, and update anything that referenced its ID.
- **Other finalizers are left alone.** Only the two ngrok keys are removed.
- **`BoundEndpoint` and `BindingConfiguration` are not affected.** They have no
  `ngrok.com/v1` version and stay until bindings is removed.

A legacy object that is being deleted while its `ngrok.com/v1` twin has not
yet taken over the ngrok resource ID keeps its finalizer until the twin holds
the ID. The api-manager logs this each time it checks.

### Upgrade every release in the cluster

If you run more than one ngrok operator release in a cluster, upgrade all of
them to 1.0. A 1.0 release strips finalizers from legacy objects in the
namespaces it watches, including objects a 0.25 release in the same
namespaces still relies on to clean up ngrok resources.

### Check that no legacy object keeps an ngrok finalizer

Before upgrading to 1.1, check that this prints nothing. It prints `ERROR`
lines if it cannot read a kind.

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

### Manual fallback

If an object is still listed, for example because it is outside every 1.0
release's `watchNamespace`, remove the ngrok finalizers by hand. This removes
only the two ngrok keys, keeps every other finalizer, and makes no ngrok API
call.

Like the api-manager, it skips an object that is being deleted while its v1
twin exists but does not hold the object's ID yet, and prints a `waiting`
line for it. Releasing that object would lose the ID before the twin adopts
it. Wait for the twin to show the ID (check its status and the api-manager
logs), then run the command again.

The `resourceVersion` in the patch makes it fail instead of overwriting a
change made since the object was listed; run it again if it does.

```bash
while read -r res v1; do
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
        (if .metadata.deletionTimestamp and (.status.id // "") != "" then .status.id else "-" end),
        ([.metadata.finalizers[] | select(. != "ngrok.com/finalizer" and . != "k8s.ngrok.com/finalizer")] | tojson)
      ] | @tsv' |
  while IFS=$'\t' read -r ns name rv id keep; do
    if [ "$id" != "-" ]; then  # deleting, with a remote ID
      twin=$(kubectl get "$v1" "$name" -n "$ns" --ignore-not-found -o json) \
        || { echo "ERROR: cannot read $v1 $ns/$name"; continue; }
      if [ -n "$twin" ] && [ "$(printf '%s' "$twin" | jq -r '.status.id // ""')" = "" ]; then
        echo "waiting: $res $ns/$name; its $v1 twin has not adopted $id yet"
        continue
      fi
    fi
    kubectl patch "$res" "$name" -n "$ns" --type=merge \
      -p "{\"metadata\":{\"resourceVersion\":\"$rv\",\"finalizers\":$keep}}"
  done
done <<'EOF'
agentendpoints.ngrok.k8s.ngrok.com agentendpoints.ngrok.com
cloudendpoints.ngrok.k8s.ngrok.com cloudendpoints.ngrok.com
kubernetesoperators.ngrok.k8s.ngrok.com kubernetesoperators.ngrok.com
ngroktrafficpolicies.ngrok.k8s.ngrok.com trafficpolicies.ngrok.com
domains.ingress.k8s.ngrok.com domains.ngrok.com
ippolicies.ingress.k8s.ngrok.com ippolicies.ngrok.com
EOF
```
