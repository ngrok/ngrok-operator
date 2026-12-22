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
can delete ngrok resources behind objects you never migrated. If you are on
0.24, follow the [0.25 guide](upgrading-to-0.25.md) first.

## Checklist

| Step | Who it affects | What to do |
| --- | --- | --- |
| 1. [Migrate legacy objects](#before-you-upgrade-migrate-every-legacy-object-while-on-025) | Anyone who wrote `v1alpha1` manifests | Re-apply them as `ngrok.com/v1` on 0.25 |
| 2. [Fix traffic policy references](#fix-traffic-policy-references) | Ingresses and HTTPRoutes that name `NgrokTrafficPolicy` | Change them to `TrafficPolicy` in `ngrok.com` |
| 3. [Rename annotations](#rename-k8sngrokcom-annotations) | Anyone still using `k8s.ngrok.com/*` keys | Rename them to `ngrok.com/*` |
| 4. [Update Helm values](#update-your-helm-values) | Helm users with custom values | Remove unknown and bindings keys, check the cleanup hook image |
| 5. [Replace bindings](#replace-kubernetes-bindings) | Bindings users | Move to private endpoints |
| 6. [Upgrade](#upgrade) | Everyone | Upgrade every ngrok release in the cluster |
| 7. [Clean up](#after-you-upgrade) | Everyone | Check finalizers, delete bindings leftovers |

Do steps 1 to 5 while you are on 0.25, where the old and new forms both work.

## Notes for your setup

- **Ingress, Gateway API or LoadBalancer Services only.** The operator
  migrates the endpoints and domains it creates for you. Skip step 1 unless
  you also wrote ngrok CRDs yourself.
- **GitOps (Argo CD, Flux).** In step 1, commit the `ngrok.com/v1` manifests
  next to the legacy ones and sync. Remove the legacy manifests in a later
  commit, once the IDs match. Removing both in one commit lets pruning delete
  the legacy object first. Fix your Helm values in Git before step 6, because
  these tools render the chart with the same values check.
- **Separate `ngrok-crds` chart (`installCRDs=false`).** Upgrade it to 1.0
  before the operator, the same way as in the
  [0.25 guide](upgrading-to-0.25.md#upgrade-ngrok-crds-helm-chart-if-installed-separately).
- **Mirrored images.** Mirror the 1.0 `ngrok/ngrok-operator` image and
  `alpine/kubectl`, which the uninstall hook now uses (see
  [Cleanup hook image](#cleanup-hook-image)).
- **More than one operator release, or `watchNamespace`.** Upgrade every
  release to 1.0. A 1.0 release strips finalizers from legacy objects in the
  namespaces it watches, including ones a 0.25 release there still relies on.
  Objects no release watches keep theirs; step 7 covers them.

## Before you upgrade: migrate every legacy object while on 0.25

Re-apply each manifest you wrote yourself under its new kind. Keep the same
namespace and name.

| 0.25 kind | 1.0 kind |
| --- | --- |
| `ngrok.k8s.ngrok.com/v1alpha1` `NgrokTrafficPolicy` | `ngrok.com/v1` `TrafficPolicy` |
| `ngrok.k8s.ngrok.com/v1alpha1` `AgentEndpoint` | `ngrok.com/v1` `AgentEndpoint` |
| `ngrok.k8s.ngrok.com/v1alpha1` `CloudEndpoint` | `ngrok.com/v1` `CloudEndpoint` |
| `ngrok.k8s.ngrok.com/v1alpha1` `KubernetesOperator` | `ngrok.com/v1` `KubernetesOperator` (the operator creates it) |
| `ingress.k8s.ngrok.com/v1alpha1` `Domain` | `ngrok.com/v1` `Domain` |
| `ingress.k8s.ngrok.com/v1alpha1` `IPPolicy` | `ngrok.com/v1` `IPPolicy` |
| `bindings.k8s.ngrok.com/v1alpha1` `BoundEndpoint` | None, see [Replace Kubernetes bindings](#replace-kubernetes-bindings) |

Some fields change shape, for example `spec.metadata` must be a map of
strings. The [0.25 guide](upgrading-to-0.25.md#migrate-your-alpha-objects-to-their-v1-versions)
shows the changes for each kind.

For each object:

1. Apply the `ngrok.com/v1` object. On 0.25 it takes over the old object's
   ngrok resource ID (`status.id`), so nothing is re-created.
2. Wait until its `status.id` matches the old object's. AgentEndpoint and
   TrafficPolicy have no ID, so wait for `Ready` to be `True` instead.
   If the ID never matches and you see an `IPPolicyIDConflict` or
   `CloudEndpointIDConflict` event, the v1 object already had its own ngrok
   resource and keeps it. Neither resource is deleted.
   <!-- TODO(K8SOP-366): add the steps to resolve an ID conflict. -->
3. Then delete the old object, if you want to. **Never delete it first**: its
   ID goes with it, and the new object creates a new ngrok resource.

To check your work, list both sets. Every legacy row needs a v1 row with the
same namespace and name, and the same `ID` (or `READY` `True` for
AgentEndpoint and TrafficPolicy). Ignore kubectl's `Warning:` lines about
deprecated kinds, here and below.

```bash
kubectl get agentendpoints.ngrok.k8s.ngrok.com,cloudendpoints.ngrok.k8s.ngrok.com,ngroktrafficpolicies.ngrok.k8s.ngrok.com,domains.ingress.k8s.ngrok.com,ippolicies.ingress.k8s.ngrok.com \
  -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,ID:.status.id'

kubectl get agentendpoints.ngrok.com,cloudendpoints.ngrok.com,trafficpolicies.ngrok.com,domains.ngrok.com,ippolicies.ngrok.com \
  -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,ID:.status.id,READY:.status.conditions[?(@.type=="Ready")].status'
```

Expect some legacy Domains with no v1 row. The operator migrates only the
Domains it still uses. A legacy Domain whose hostname no Ingress, Gateway or
Service uses is left over from a deleted Ingress. It is harmless and needs no
action.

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

To find them, search your Ingress and HTTPRoute manifests for the old kind
and group. It prints nothing when you are done. It also finds your legacy
`NgrokTrafficPolicy` manifests, which step 1 covers. References by name only,
such as the `ngrok.com/traffic-policy` annotation, need no change.

```bash
grep -rniE 'NgrokTrafficPolicy|ngrok\.k8s\.ngrok\.com' <your-manifests-dir>
```

A directory search misses objects that a Helm chart renders and objects
someone applied by hand. To check the live cluster too, run these. Skip the
second one if you don't use the Gateway API. A match inside the
`last-applied-configuration` annotation can be out of date.

```bash
kubectl get ingress -A -o yaml | grep -niE 'NgrokTrafficPolicy|ngrok\.k8s\.ngrok\.com'
kubectl get httproutes.gateway.networking.k8s.io -A -o yaml | grep -niE 'NgrokTrafficPolicy|ngrok\.k8s\.ngrok\.com'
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

To find them, search your Service, Ingress and Gateway manifests for the
old prefix. It may also find unrelated `k8s.ngrok.com/*` keys of your own;
only the keys in the table matter.

```bash
grep -rnE '(^|[^.])k8s\.ngrok\.com/' <your-manifests-dir>
```

To check the live cluster too, run these. Skip the second one if you don't
use the Gateway API.

```bash
kubectl get ingress,service -A -o yaml | grep -nE '(^|[^.])k8s\.ngrok\.com/'
kubectl get gateways.gateway.networking.k8s.io -A -o yaml | grep -nE '(^|[^.])k8s\.ngrok\.com/'
```

The operator's own `k8s.ngrok.com/computed-url` annotation needs nothing:
0.25 already rewrote it.

## Update your Helm values

**The chart now rejects values keys it doesn't know**, so a typo fails the
render instead of being dropped silently. Before upgrading:

- Run `helm upgrade --dry-run` with your values and fix any
  `additional properties ... not allowed` error.
- Delete `ngrok.features.bindings` and `components.bindingsForwarder`, even
  if they are set to `enabled: false`.
- `ngrok.credentials.apiKey` and `ngrok.credentials.authtoken` are rejected.
  Use `ngrok.credentials.accessToken`, as in the
  [0.25 guide](upgrading-to-0.25.md#create-an-access-token).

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
working when 1.0 starts.

## Upgrade

Upgrade a separate `ngrok-crds` release first, then each operator release:

```bash
helm repo update ngrok
helm upgrade <release> ngrok/ngrok-operator -n <namespace> --version <1.0.x> --values <your-values.yaml> --wait
```

On start, 1.0 removes the operator's finalizers (`ngrok.com/finalizer` and
`k8s.ngrok.com/finalizer`) from every legacy object it watches, so that 1.1
can delete the legacy CRDs without objects getting stuck. This never calls
the ngrok API, and other finalizers are left alone.

## After you upgrade

### Check that no legacy object keeps an ngrok finalizer

Run this before upgrading to 1.1. No row should list `ngrok.com/finalizer` or
`k8s.ngrok.com/finalizer`.

```bash
kubectl get agentendpoints.ngrok.k8s.ngrok.com,cloudendpoints.ngrok.k8s.ngrok.com,kubernetesoperators.ngrok.k8s.ngrok.com,ngroktrafficpolicies.ngrok.k8s.ngrok.com,domains.ingress.k8s.ngrok.com,ippolicies.ingress.k8s.ngrok.com,boundendpoints.bindings.k8s.ngrok.com \
  -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,FINALIZERS:.metadata.finalizers'
```

If an object is still listed, for example because no 1.0 release watches its
namespace, run `kubectl edit <kind> <name> -n <namespace>` and delete those
two lines under `metadata.finalizers`. Leave other finalizers alone. This
makes no ngrok API call.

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

### Check your ngrok account for leftovers

1.1 deletes the legacy objects without calling the ngrok API. So an endpoint,
domain or IP policy behind a legacy object that you never migrated stays in
your ngrok account. List your endpoints, domains and IP policies in the
[ngrok dashboard](https://dashboard.ngrok.com) or with the ngrok API. For each
one that no `ngrok.com/v1` object manages, delete it, or manage it again as
in [What happens to an object you miss](#what-happens-to-an-object-you-miss).

## Roll back

`helm rollback` to 0.25 works. The legacy CRDs are still installed, and 0.25
serves the `ngrok.com/v1` objects as before. Roll back only to 0.25, not
further.

## Coming in 1.1

**1.1 removes the `v1alpha1` kinds completely.** Stop creating them now, and
remove them from your Helm charts, GitOps repos and manifests before you
upgrade to 1.1. After the CRDs are gone, an apply that still has those kinds
fails.

1.1 deletes the legacy CRDs from the chart. Kubernetes deletes every object
still stored under them. Because 1.0 removed their finalizers,
nothing gets stuck and no ngrok resource is touched. Before you upgrade to
1.1, the finalizer check above must list no ngrok finalizers.
