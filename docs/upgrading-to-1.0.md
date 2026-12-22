# Upgrade from Helm chart 0.25 to 1.0

<!--
Maintainers: every PR that changes user-visible behavior for 1.0 adds to this
guide in the same PR. The design behind the legacy CRD changes is in
specs/crd-group-migration.md (section "R2 (1.0)").
-->

1.0 stops reading the deprecated `v1alpha1` kinds, the `k8s.ngrok.com/*`
annotations and Kubernetes bindings. Do the steps below in order.

**Upgrade from 0.25 only, and run 1.0 before 1.1.** The chart does not check
this for you. Skipping 0.25 creates duplicate ngrok resources. Skipping 1.0
can delete ngrok resources behind objects you never migrated.

## Checklist

| Step | Who it affects | What to do |
| --- | --- | --- |
| 1. [Migrate legacy objects](#before-you-upgrade-migrate-every-legacy-object-while-on-025) | Anyone who wrote `v1alpha1` manifests | Re-apply them as `ngrok.com/v1` on 0.25 |
| 2. [Fix traffic policy references](#fix-traffic-policy-references) | Ingresses and HTTPRoutes that name `NgrokTrafficPolicy` | Change them to `TrafficPolicy` in `ngrok.com` |
| 3. [Rename annotations](#rename-k8sngrokcom-annotations) | Anyone still using `k8s.ngrok.com/*` keys | Rename them to `ngrok.com/*` |
| 4. [Update Helm values](#update-your-helm-values) | Anyone with custom values | Remove unknown and bindings keys, check the cleanup hook image |
| 5. [Replace bindings](#replace-kubernetes-bindings) | Bindings users | Move to private endpoints |
| 6. [Upgrade](#upgrade) | Everyone | Upgrade a separate `ngrok-crds` release first, then every operator release |
| 7. [Clean up](#after-you-upgrade) | Everyone | Check finalizers, delete bindings leftovers |

Steps 1 to 3 have commands that list what you still need to change. Run them
while you are on 0.25, where the old and new forms both work.

## Before you upgrade: migrate every legacy object while on 0.25

Re-apply each manifest you wrote yourself (GitOps, Helm, kustomize) under its
new kind. Keep the same namespace and name.

| 0.25 kind | 1.0 kind |
| --- | --- |
| `ngrok.k8s.ngrok.com/v1alpha1` `NgrokTrafficPolicy` | `ngrok.com/v1` `TrafficPolicy` |
| `ngrok.k8s.ngrok.com/v1alpha1` `AgentEndpoint` | `ngrok.com/v1` `AgentEndpoint` |
| `ngrok.k8s.ngrok.com/v1alpha1` `CloudEndpoint` | `ngrok.com/v1` `CloudEndpoint` |
| `ngrok.k8s.ngrok.com/v1alpha1` `KubernetesOperator` | `ngrok.com/v1` `KubernetesOperator` (the operator creates it) |
| `ingress.k8s.ngrok.com/v1alpha1` `Domain` | `ngrok.com/v1` `Domain` |
| `ingress.k8s.ngrok.com/v1alpha1` `IPPolicy` | `ngrok.com/v1` `IPPolicy` |
| `bindings.k8s.ngrok.com/v1alpha1` `BoundEndpoint` | None, see [Replace Kubernetes bindings](#replace-kubernetes-bindings) |

On 0.25 the new object takes over the old one's ngrok resource ID
(`status.id`), so nothing is re-created. Some fields change shape, for
example `spec.metadata` must be a map of strings. The 0.25 guide has the
steps for
[NgrokTrafficPolicy](upgrading-to-0.25.md#trafficpolicy),
[Domain](upgrading-to-0.25.md#domain),
[IPPolicy](upgrading-to-0.25.md#ippolicy),
[AgentEndpoint](upgrading-to-0.25.md#agent-endpoints) and
[CloudEndpoint](upgrading-to-0.25.md#cloud-endpoints).

For each object:

1. Apply the `ngrok.com/v1` object.
2. Wait until its `status.id` matches the old object's. AgentEndpoint and
   NgrokTrafficPolicy have no ID, so wait for `Ready` to be `True` instead.
   If the ID never matches and you see an `IPPolicyIDConflict` or
   `CloudEndpointIDConflict` event, the v1 object already had its own ngrok
   resource and keeps it. Neither resource is deleted.
   <!-- TODO(K8SOP-366): add the steps to resolve an ID conflict. -->
3. Then delete the old object, if you want to. **Never delete it first**: its
   ID goes with it, and the new object creates a new ngrok resource.

The operator migrates the objects it creates itself, such as its
KubernetesOperator and the endpoints it builds from Services, Ingresses and
Gateways.

This command lists legacy objects that are not migrated yet. It prints
nothing when you are done, and `ERROR` lines if it cannot read a kind. Ignore
kubectl's `Warning:` lines about deprecated kinds, here and below.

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

### What happens to an object you miss

1.0 ignores legacy objects. Their ngrok resources are never changed or
deleted, but nothing manages them anymore.

| Kind | On 1.0 | To fix it on 1.0 |
| --- | --- | --- |
| AgentEndpoint | **Goes offline as soon as 1.0 starts** | Apply it as `ngrok.com/v1`. It comes back online. |
| CloudEndpoint | Keeps serving, unmanaged | Delete the old endpoint in ngrok, then apply it as `ngrok.com/v1`. The new endpoint can't take the URL while the old one holds it, unless both enable pooling. |
| IPPolicy | Keeps working, unmanaged | Apply it as `ngrok.com/v1`. It gets a new `ipp_...` ID, so update any `restrict-ips` policy that names the old one, and delete the old policy in ngrok. |
| Domain | Reservation stays | Apply it as `ngrok.com/v1`. It finds the reservation by hostname. |

To keep a CloudEndpoint's or IPPolicy's ID, roll back to 0.25 and migrate
there.

## Fix traffic policy references

Ingress backends and HTTPRoute `ExtensionRef` filters must name
`kind: TrafficPolicy` in group `ngrok.com`. 1.0 rejects
`kind: NgrokTrafficPolicy` and group `ngrok.k8s.ngrok.com` and logs an error:

- A rejected Ingress path is not served.
- A rejected Ingress default backend skips the whole Ingress.
- A rejected route filter is dropped, and **the route keeps serving without
  that policy**. If the policy does authentication or IP restriction, the
  route is open until you fix it.

These commands list the references to fix. They print nothing when you are
done. References by name only, such as the `ngrok.com/traffic-policy`
annotation and endpoint `trafficPolicy.targetRef`, need no change.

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

## Rename `k8s.ngrok.com/*` annotations

1.0 reads ngrok annotations only under `ngrok.com/`. A forgotten key silently
falls back to the default. For example, a forgotten
`k8s.ngrok.com/traffic-policy` serves the route without its policy.

| Ignored in 1.0 | Use instead | Set on |
| --- | --- | --- |
| `k8s.ngrok.com/url` | `ngrok.com/url` | LoadBalancer Service |
| `k8s.ngrok.com/mapping-strategy` | `ngrok.com/mapping-strategy` | Service, Ingress, Gateway |
| `k8s.ngrok.com/traffic-policy` | `ngrok.com/traffic-policy` | Service, Ingress, Gateway |
| `k8s.ngrok.com/pooling-enabled` | `ngrok.com/pooling-enabled` | Service, Ingress, Gateway |
| `k8s.ngrok.com/bindings` | `ngrok.com/bindings` | Service, Ingress, Gateway |
| `k8s.ngrok.com/metadata` | `ngrok.com/metadata` | Ingress, Gateway |
| `k8s.ngrok.com/description` | `ngrok.com/description` | Ingress, Gateway |
| `k8s.ngrok.com/app-protocols` | `ngrok.com/app-protocols` | Service behind an Ingress or route |
| `k8s.ngrok.com/terminate-tls.<option>` | `ngrok.com/terminate-tls.<option>` | Gateway listener TLS options |
| port `appProtocol: k8s.ngrok.com/http2` | `appProtocol: ngrok.com/http2` | Service behind an Ingress or route |

These commands list objects that still use a legacy key. The first one also
lists unrelated `k8s.ngrok.com/*` annotations of your own; only the keys in
the table matter.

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

The operator's own `k8s.ngrok.com/computed-url` annotation needs nothing:
0.25 already rewrote it.

## Update your Helm values

**The chart now rejects values keys it doesn't know**, so a typo fails the
render instead of being dropped silently. Before upgrading:

- Run `helm template` or `helm upgrade --dry-run` with your values and fix
  any `additional properties ... not allowed` error.
- Delete `ngrok.features.bindings` and `components.bindingsForwarder`, even
  if they are set to `enabled: false`.
- `ngrok.credentials.apiKey` and `ngrok.credentials.authtoken` are rejected.
  Use `ngrok.credentials.accessToken`. 0.25 already required this.

### Cleanup hook image

The hook that drains the operator on `helm uninstall` now runs
`alpine/kubectl:latest` instead of `bitnami/kubectl:latest`, which Bitnami no
longer updates. If the hook can't pull its image, `helm uninstall` fails
before it drains.

Nothing to do unless one of these applies:

- **You upgrade with `--reuse-values`.** Helm keeps the old default, so the
  hook keeps `bitnami/kubectl`. Use `--reset-then-reuse-values`, or set
  `components.cleanupHook.image.repository` to `alpine/kubectl`.
- **You set `components.cleanupHook.image`.** Change `bitnami/kubectl` to
  `alpine/kubectl`, and remove any Bitnami tag such as `1.33.4-debian-12-r0`
  or replace it with an `alpine/kubectl` tag such as `1.37.4`.
- **You mirror images.** Mirror `alpine/kubectl` and point the repository at
  your mirror. To pin it, set `digest`, which wins over `tag`:

```yaml
components:
  cleanupHook:
    image:
      repository: registry.example.com/alpine/kubectl
      digest: sha256:<digest>
```

## Replace Kubernetes bindings

1.0 removes Kubernetes bindings. Endpoints started with
`--binding kubernetes` are no longer projected into the cluster, and the
bindings-forwarder Deployment is gone. Use
[private endpoints](../specs/features/private-endpoints.md)
(`ngrok.features.privateEndpoints.enabled`) instead: the endpoint owner
starts a private endpoint on a `*.ngrok.direct` URL, and pods call
`https://my-svc.ngrok.direct` instead of `http://my-svc.my-ns`.

Switch callers before upgrading if you can. The old `my-svc.my-ns` names stop
working when 1.0 starts. The KubernetesOperator's binding fields are gone
too, but the operator writes that object itself.

## Upgrade

If you install the `ngrok-crds` chart separately (`installCRDs=false`),
upgrade it to 1.0 first, the same way as in the
[0.25 guide](upgrading-to-0.25.md#upgrade-ngrok-crds-helm-chart-if-installed-separately).
**The `ngrok.com/v1` CRDs no longer carry `helm.sh/resource-policy: keep`**,
so uninstalling the `ngrok-crds` release now deletes every `ngrok.com` object
in the cluster.

If you run more than one ngrok operator release in a cluster, upgrade all of
them to 1.0. A 1.0 release strips finalizers from legacy objects in the
namespaces it watches, including ones a 0.25 release there still relies on.

If you use private endpoints, the forwarder now reads Pods in every namespace
so it can send the calling Pod's identity. The chart grants this. If you
manage RBAC yourself, give the forwarder's service account `get`, `list` and
`watch` on `pods` cluster-wide, or it stays unready.

On start, 1.0 removes the operator's finalizers (`ngrok.com/finalizer` and
`k8s.ngrok.com/finalizer`) from every legacy object it watches, so that 1.1
can delete the legacy CRDs without objects getting stuck. This never calls
the ngrok API, and other finalizers are left alone.

## After you upgrade

### Check that no legacy object keeps an ngrok finalizer

Run this before upgrading to 1.1. It prints nothing when you are done, and
`ERROR` lines if it cannot read a kind.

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

If an object is still listed, for example because it is outside every 1.0
release's `watchNamespace`, this removes the two ngrok finalizers by hand. It
keeps other finalizers and makes no ngrok API call. If the patch fails
because the object changed, run it again.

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

### Delete bindings leftovers

Upgrading deletes no Services. Each `BoundEndpoint` left two Services that no
longer work. Once nothing calls the old `my-svc.my-ns` names, delete them,
the bindings TLS Secret and the `BoundEndpoint` objects. The label selectors
match only this install's Services. The second Service command may find
nothing; it covers Services last written before 0.24.

```bash
kubectl delete service -A -l ngrok.com/endpoint-binding-namespace=<operator-namespace>
kubectl delete service -A -l bindings.k8s.ngrok.com/endpoint-binding-namespace=<operator-namespace>
kubectl delete secret -n <operator-namespace> ngrok-operator-default-tls --ignore-not-found
kubectl delete boundendpoints.bindings.k8s.ngrok.com -n <operator-namespace> --all
```

## Roll back

`helm rollback` to 0.25 works. The legacy CRDs are still installed, and 0.25
serves the `ngrok.com/v1` objects as before. Roll back only to 0.25, not
further.

## Coming in 1.1

1.1 deletes the legacy `v1alpha1` CRDs from the chart. Kubernetes deletes
every object still stored under them. Because 1.0 removed their finalizers,
nothing gets stuck and no ngrok resource is touched. Before you upgrade to
1.1, the two check commands above must print nothing.
