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
- **Deleting a legacy object no longer deletes its ngrok resource.** If the
  legacy object has no `ngrok.com/v1` twin, its ngrok resource is left in
  place when you delete it. Re-create the object as `ngrok.com/v1` before 1.1
  to keep managing it.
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

Before upgrading to 1.1, check that this prints nothing:

```bash
for res in \
  agentendpoints.ngrok.k8s.ngrok.com \
  cloudendpoints.ngrok.k8s.ngrok.com \
  kubernetesoperators.ngrok.k8s.ngrok.com \
  ngroktrafficpolicies.ngrok.k8s.ngrok.com \
  domains.ingress.k8s.ngrok.com \
  ippolicies.ingress.k8s.ngrok.com
do
  kubectl get "$res" -A -o json 2>/dev/null | jq -r --arg res "$res" '
    .items[]
    | select(any(.metadata.finalizers[]?; . == "ngrok.com/finalizer" or . == "k8s.ngrok.com/finalizer"))
    | "\($res) \(.metadata.namespace)/\(.metadata.name)"'
done
```

### Manual fallback

If an object is still listed, for example because it is outside every 1.0
release's `watchNamespace`, remove the ngrok finalizers by hand. This removes
only the two ngrok keys, keeps every other finalizer, and makes no ngrok API
call. The `resourceVersion` in the patch makes it fail instead of overwriting
a concurrent change; run it again if it does.

```bash
for res in \
  agentendpoints.ngrok.k8s.ngrok.com \
  cloudendpoints.ngrok.k8s.ngrok.com \
  kubernetesoperators.ngrok.k8s.ngrok.com \
  ngroktrafficpolicies.ngrok.k8s.ngrok.com \
  domains.ingress.k8s.ngrok.com \
  ippolicies.ingress.k8s.ngrok.com
do
  kubectl get "$res" -A -o json 2>/dev/null | jq -r '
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
