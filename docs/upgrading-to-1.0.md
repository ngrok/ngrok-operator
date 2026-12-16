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
  `backendRefs`, is dropped, and **the route keeps serving without that
  policy**. If the policy enforces authentication or IP restrictions, the
  route is open until you fix the reference.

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

## `k8s.ngrok.com/*` annotations are ignored

1.0 reads ngrok annotations only under the `ngrok.com/` prefix. A
`k8s.ngrok.com/` key that 0.25 still read now has no effect, and the operator
no longer emits `LegacyAnnotation` warning events for it. Rename these keys
while you are on 0.25, as described in the
[0.24 guide](upgrading-to-0.24.md#rename-user-set-annotations):

| Ignored in 1.0 | Use instead | Applies to |
| --- | --- | --- |
| `k8s.ngrok.com/url` | `ngrok.com/url` | LoadBalancer Service |
| `k8s.ngrok.com/mapping-strategy` | `ngrok.com/mapping-strategy` | Service, Ingress, Gateway |
| `k8s.ngrok.com/traffic-policy` | `ngrok.com/traffic-policy` | Service, Ingress, Gateway |
| `k8s.ngrok.com/pooling-enabled` | `ngrok.com/pooling-enabled` | Service, Ingress, Gateway |
| `k8s.ngrok.com/bindings` | `ngrok.com/bindings` | Service, Ingress, Gateway |
| `k8s.ngrok.com/metadata` | `ngrok.com/metadata` | Ingress, Gateway |
| `k8s.ngrok.com/description` | `ngrok.com/description` | Ingress, Gateway |
| `k8s.ngrok.com/app-protocols` | `ngrok.com/app-protocols` | Service backing an Ingress or Gateway route |
| `k8s.ngrok.com/terminate-tls.<option>` | `ngrok.com/terminate-tls.<option>` | Gateway listener TLS options |
| Service port `appProtocol: k8s.ngrok.com/http2` | `appProtocol: ngrok.com/http2` | Service backing an Ingress or Gateway route |

A missed key falls back to the default, so the change can be easy to miss.
For example, a forgotten `k8s.ngrok.com/traffic-policy` serves the route
without its policy, and a LoadBalancer Service whose forgotten
`k8s.ngrok.com/url` set a `tls://` or `https://` URL becomes a TCP endpoint on
a newly reserved address.

The operator's own `k8s.ngrok.com/computed-url` annotation is no longer read
either. 0.25 already rewrote it as `ngrok.com/computed-url` on every Service it
reconciled, so there is nothing to do.

These commands list the objects that still use a legacy key. They print
nothing once you are done. The first one also lists unrelated
`k8s.ngrok.com/*` annotations of your own; only the keys in the table matter.

```bash
for kind in ingress gateway service; do
  kubectl get "$kind" -A -o json | jq -r --arg kind "$kind" '
    .items[]
    | select((.metadata.annotations // {}) | keys | any(startswith("k8s.ngrok.com/")))
    | "\($kind) \(.metadata.namespace)/\(.metadata.name)"'
done

kubectl get gateway -A -o json | jq -r '
  .items[]
  | select([.spec.listeners[]?.tls.options // {} | keys[]] | any(startswith("k8s.ngrok.com/")))
  | "gateway \(.metadata.namespace)/\(.metadata.name)"'

kubectl get service -A -o json | jq -r '
  .items[]
  | select(any(.spec.ports[]?; .appProtocol == "k8s.ngrok.com/http2"))
  | "service \(.metadata.namespace)/\(.metadata.name)"'
```

## Kubernetes bindings is removed

1.0 removes Kubernetes bindings. That covers the `BoundEndpoint` controller
and poller, the bindings-forwarder Deployment, and the `kubernetes` binding
support in the operator's ngrok registration. Endpoints started with `--binding kubernetes`
are no longer projected into the cluster. Use
[private endpoints](../specs/features/private-endpoints.md)
(`ngrok.features.privateEndpoints.enabled`) instead. The endpoint owner
starts a private endpoint on a `*.ngrok.direct` URL instead of
`--binding kubernetes`. Pods then call `https://my-svc.ngrok.direct` instead
of `http://my-svc.my-ns`.

### Remove the bindings Helm values

The chart rejects values it does not know, so it fails to render while
`ngrok.features.bindings` or `components.bindingsForwarder` is set, even to
`enabled: false`. Delete both from your values before upgrading.

The KubernetesOperator's `spec.binding` and `status.bindingsIngressEndpoint`
fields and the `bindings` value of `spec.enabledFeatures` are gone from
`ngrok.com/v1`. The operator writes its own KubernetesOperator, so there is
nothing to change by hand.

### Clean up what bindings left behind

Upgrading deletes no Services. Each `BoundEndpoint` had two of them. One has
the endpoint's name and lives in the target namespace. The other lives in the
operator namespace.
Both stop working when the bindings-forwarder is removed. Once nothing calls
the old `my-svc.my-ns` names, delete them. Each one carries the operator
namespace in a label, so these commands delete only this install's Services.
Another install in the same cluster that still uses bindings keeps its own.

```bash
kubectl delete service -A -l ngrok.com/endpoint-binding-namespace=<operator-namespace>
kubectl delete service -A -l bindings.k8s.ngrok.com/endpoint-binding-namespace=<operator-namespace>
```

The second command covers Services last written before 0.24 and may find
nothing.

Also delete the bindings TLS Secret in the operator namespace:

```bash
kubectl delete secret -n <operator-namespace> ngrok-operator-default-tls --ignore-not-found
```

`BoundEndpoint` objects stay until 1.1 removes their CRD. 1.0 strips their
finalizers (see below), so you can also delete them now:

```bash
kubectl delete boundendpoints.bindings.k8s.ngrok.com -n <operator-namespace> --all
```

## Legacy objects lose their ngrok finalizers

1.0 no longer reconciles the deprecated `v1alpha1` kinds:

| Group | Kinds |
| --- | --- |
| `ngrok.k8s.ngrok.com/v1alpha1` | AgentEndpoint, CloudEndpoint, KubernetesOperator, NgrokTrafficPolicy |
| `ingress.k8s.ngrok.com/v1alpha1` | Domain, IPPolicy |
| `bindings.k8s.ngrok.com/v1alpha1` | BoundEndpoint |

When 1.0 starts, the api-manager removes the operator's finalizers
(`ngrok.com/finalizer` and the older `k8s.ngrok.com/finalizer`) from every
object of these kinds that it watches, and it keeps removing them for as long
as it runs. It watches BoundEndpoints in the operator namespace, where the
bindings poller created them. This is what lets 1.1 delete the legacy CRDs without objects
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

Before upgrading to 1.1, check that this prints nothing. It prints `ERROR`
lines if it cannot read a kind.

```bash
for res in \
  agentendpoints.ngrok.k8s.ngrok.com \
  cloudendpoints.ngrok.k8s.ngrok.com \
  kubernetesoperators.ngrok.k8s.ngrok.com \
  ngroktrafficpolicies.ngrok.k8s.ngrok.com \
  domains.ingress.k8s.ngrok.com \
  ippolicies.ingress.k8s.ngrok.com \
  boundendpoints.bindings.k8s.ngrok.com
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
  ippolicies.ingress.k8s.ngrok.com \
  boundendpoints.bindings.k8s.ngrok.com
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

## The uninstall hook uses a new kubectl image

The pre-delete hook that drains the operator on `helm uninstall` no longer
runs `bitnami/kubectl:latest`, which Bitnami no longer updates. It runs
`alpine/kubectl:latest`. The hook pod also runs as UID 1001 with no
capabilities.

Nothing to do if you never set `components.cleanupHook.image`, your cluster
pulls from Docker Hub, and you don't upgrade with `--reuse-values`.
Otherwise, before upgrading:

- If you upgrade with `--reuse-values`, Helm keeps the old chart's defaults,
  so the hook keeps `bitnami/kubectl`. Upgrade with
  `--reset-then-reuse-values` instead, or set
  `components.cleanupHook.image.repository` to `alpine/kubectl`.
- If you set `components.cleanupHook.image.repository` to `bitnami/kubectl`,
  change it to `alpine/kubectl`. If you mirror images, mirror
  `alpine/kubectl` and point the repository at your mirror.
- If you set `components.cleanupHook.image.tag` to a Bitnami tag, such as
  `1.33.4-debian-12-r0`, remove it or use a tag that `alpine/kubectl`
  publishes, such as `1.37.4`.

If the hook can't pull its image, `helm uninstall` fails before it drains the
operator.

To pin the image, set `components.cleanupHook.image.digest`, which takes
precedence over `tag`:

```yaml
components:
  cleanupHook:
    image:
      repository: registry.example.com/alpine/kubectl
      digest: sha256:<digest>
```
