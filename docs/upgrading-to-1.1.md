# Upgrading from Helm chart 1.0 to 1.1

<!--
Maintainers: every PR that changes user-visible behavior for 1.1 adds to this
guide in the same PR.
-->

This guide covers upgrading an existing ngrok Kubernetes Operator installation
from Helm chart `1.0.x` to `1.1.x`.

| Component | Before | After |
| --- | --- | --- |
| `ngrok/ngrok-operator` Helm chart | `1.0.x` | `1.1.x` |
| Operator image | `1.0.x` | `1.1.x` |
| `ngrok/ngrok-crds` subchart | `1.0.x` | `1.1.x` |

**Upgrade from 1.0 only.** Do not upgrade directly from 0.25 or earlier. 1.0
removes the operator's finalizers from the `v1alpha1` objects, and 1.1 relies
on that. On a 0.25 → 1.1 upgrade, the old pods can delete the ngrok resources
behind objects you never migrated, and the legacy CRDs get stuck
`Terminating`. Nothing in the chart stops this upgrade, so check your version
first. A 0.25 installation must first follow the
[1.0 upgrade guide](upgrading-to-1.0.md).

1.1 finishes the move to `ngrok.com/v1` that 0.25 started. If you finished the
1.0 guide, this one is mostly a check. This release has 2 breaking changes:

- The [`v1alpha1` CRDs are deleted](#remove-the-v1alpha1-kinds-from-your-manifests), and Kubernetes deletes every object still stored under them. Applying a `v1alpha1` kind fails.
- The [`boundendpoint` and `ngroktrafficpolicy` editor and viewer ClusterRoles are removed](#update-bindings-to-the-removed-clusterroles).

## TL;DR checklist

1. [Prerequisite requirements met](#prerequisite-requirements)
2. [Remove the `v1alpha1` kinds from your manifests](#remove-the-v1alpha1-kinds-from-your-manifests)
3. [Update bindings to the removed ClusterRoles](#update-bindings-to-the-removed-clusterroles)
4. [Helm upgrade, verify health](#helm-upgrade-verify-health)
5. [Upgrade `ngrok-crds` Helm Chart if installed separately](#upgrade-ngrok-crds-helm-chart-if-installed-separately)

## Prerequisite Requirements

### Confirm you are on 1.0

```bash
kubectl get deployments -A -l app.kubernetes.io/name=ngrok-operator -L helm.sh/chart
```

The `CHART` column should show `ngrok-operator-1.0.x` for every release. If
it does not, follow the [1.0 upgrade guide](upgrading-to-1.0.md) first.

### Confirm no legacy object keeps an ngrok finalizer

Run the check in the 1.0 guide's
[Follow ups](upgrading-to-1.0.md#confirm-no-legacy-object-keeps-an-ngrok-finalizer).
It prints nothing when you are ready.

### Back up your 1.0 helm release

```bash
RELEASE=ngrok-operator
NAMESPACE=ngrok-operator

helm get values "$RELEASE" --namespace "$NAMESPACE" \
> ngrok-operator-1.0-values.yaml
```

The file contains your current credentials, so store it somewhere only you can read.

## Remove the `v1alpha1` kinds from your manifests

1.1 deletes these CRDs:

- `agentendpoints`, `cloudendpoints`, `kubernetesoperators` and `ngroktrafficpolicies` in `ngrok.k8s.ngrok.com`
- `domains` and `ippolicies` in `ingress.k8s.ngrok.com`
- `boundendpoints` in `bindings.k8s.ngrok.com`

Remove these kinds from your Helm charts, GitOps repos, Kustomize overlays and
scripts. After the upgrade, applying one fails with `no matches for kind`.
Gut check. Run it in each repo. It prints nothing when you are done.

```bash
grep -rnE 'ngrok\.k8s\.ngrok\.com|ingress\.k8s\.ngrok\.com|bindings\.k8s\.ngrok\.com' .
```

Kubernetes deletes the objects still stored under these CRDs. They have been
inert since 1.0, so nothing serves from them, and their ngrok resources are
left alone. If you want to keep a copy, save them before you upgrade:

```bash
kubectl get agentendpoints.ngrok.k8s.ngrok.com,cloudendpoints.ngrok.k8s.ngrok.com,ngroktrafficpolicies.ngrok.k8s.ngrok.com,domains.ingress.k8s.ngrok.com,ippolicies.ingress.k8s.ngrok.com -A -o yaml \
> ngrok-v1alpha1-objects.yaml
```

## Update bindings to the removed ClusterRoles

Skip this if you set `crdAccessRoles.create: false`.

1.1 deletes four ClusterRoles: `<release>-boundendpoint-editor-role`,
`<release>-boundendpoint-viewer-role`, `<release>-ngroktrafficpolicy-editor-role`
and `<release>-ngroktrafficpolicy-viewer-role`. The other access roles keep
their names and lose only their `v1alpha1` rules. List the bindings that use
the removed roles:

```bash
kubectl get clusterrolebindings,rolebindings -A -o wide | grep -E 'boundendpoint|ngroktrafficpolicy'
```

Point `ngroktrafficpolicy` bindings at `<release>-trafficpolicy-editor-role`
or `<release>-trafficpolicy-viewer-role`. Delete `boundendpoint` bindings. A
binding left behind grants nothing.

## Helm upgrade, verify health

### Helm Upgrade to 1.1

```bash
TARGET_VERSION=1.1.0

helm repo update ngrok

helm upgrade "$RELEASE" ngrok/ngrok-operator \
  --namespace "$NAMESPACE" \
  --version "$TARGET_VERSION" \
  --values ngrok-operator-1.0-values.yaml \
  --wait
```

If you run more than one operator release, or use `watchNamespace`, upgrade
every release.

If Argo CD or Flux manages the chart, update the version in Git. Argo CD
deletes the old CRDs only when pruning is on. Otherwise, delete them yourself
after the upgrade:

```bash
kubectl delete crd agentendpoints.ngrok.k8s.ngrok.com cloudendpoints.ngrok.k8s.ngrok.com kubernetesoperators.ngrok.k8s.ngrok.com ngroktrafficpolicies.ngrok.k8s.ngrok.com domains.ingress.k8s.ngrok.com ippolicies.ingress.k8s.ngrok.com boundendpoints.bindings.k8s.ngrok.com
```

Use the same command if you manage the CRDs yourself.

### Verify Health

```bash
kubectl get deployments,pods --namespace "$NAMESPACE"
kubectl get kubernetesoperators.ngrok.com -A
kubectl get crds | grep k8s.ngrok.com
```

The last command prints nothing once the legacy CRDs are gone.

### What changes on its own

Helm deletes the legacy CRDs, and Kubernetes deletes their objects. 1.0
removed the operator's finalizers, so nothing gets stuck and no ngrok API call
is made. Plain plurals such as `kubectl get domains` now always mean
`ngrok.com`. If one fails with `could not find the requested resource`,
kubectl's cache is stale. Run `kubectl api-resources` to refresh it.

### If a legacy CRD is stuck `Terminating`

An object with a finalizer holds its CRD. This happens when no 1.0 release
watched that namespace. Find the objects that are left, and clear their
finalizers. This makes no ngrok API call.

```bash
kubectl get <plural>.<group> -A
kubectl patch <plural>.<group> <name> -n <namespace> --type merge -p '{"metadata":{"finalizers":null}}'
```

### Rolling back

Rolling back to 1.0 is safe via a `helm rollback` command. The legacy CRDs
come back empty. The deleted `v1alpha1` objects do not come back, and 1.0 does
not need them. The four removed ClusterRoles come back too.

## Upgrade `ngrok-crds` Helm Chart if installed separately

Upgrade the operator first, so that no 1.0 pod watches the legacy kinds when
their CRDs are deleted. Then follow the same steps as in the
[0.25 guide](upgrading-to-0.25.md#upgrade-ngrok-crds-helm-chart-if-installed-separately)
with `TARGET_VERSION=1.1.0`. This upgrade deletes the legacy CRDs and their
objects.

To roll back, roll back the operator only. 1.0 starts without the legacy CRDs.

## Feedback and support

We tried to cover all of our bases in these instructions, but if you have any remaining questions or run into issues, either reach out to your ngrok customer rep, or file an issue on the [github issues page](https://github.com/ngrok/ngrok-operator/issues)
