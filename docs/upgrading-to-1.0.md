# Upgrading from Helm chart 0.25 to 1.0

<!--
Maintainers: every PR that changes user-visible behavior for 1.0 adds to this
guide in the same PR. The design behind the legacy CRD changes is in
specs/crd-group-migration.md (section "R2 (1.0)").
-->

This guide covers upgrading an existing ngrok Kubernetes Operator installation
from Helm chart `0.25.x` to `1.0.x`.

The project publishes the Helm chart, operator image, and CRDs with independent
version numbers:

| Component | Before | After |
| --- | --- | --- |
| `ngrok/ngrok-operator` Helm chart | `0.25.x` | `1.0.x` |
| Operator image | `0.23.x` | `1.0.x` |
| `ngrok/ngrok-crds` subchart | `0.5.x` | `1.0.x` |

In the rest of this guide, "1.0" means the `ngrok/ngrok-operator` Helm chart
release.

**Upgrade from 0.25 only.** Do not upgrade directly from 0.24 or earlier. 0.25
creates the `v1` versions of your objects and moves their ngrok IDs over. 1.0
stops reading the `v1alpha1` objects, so jumping straight to 1.0 can take
endpoints offline. A 0.24 installation must first follow the
[0.25 upgrade guide](upgrading-to-0.25.md).

Most of 1.0 removes things that 0.24 and 0.25 deprecated. If you finished the
0.25 guide, this one is mostly a check. This release has 4 breaking changes:

- The operator [ignores the `v1alpha1` kinds](#confirm-your-v1alpha1-objects-are-migrated). Anything you did not move to `ngrok.com/v1` on 0.25 is no longer managed.
- Deprecated annotations, traffic policy references and credentials [have been removed](#remove-deprecated-items-dropped-by-10).
- [Kubernetes bindings have been removed](#replace-kubernetes-bindings) in favor of private endpoints.
- The [Helm values schema rejects unknown keys](#check-your-helm-values).

## TL;DR checklist

1. [Prerequisite requirements met](#prerequisite-requirements)
2. [Confirm your `v1alpha1` objects are migrated](#confirm-your-v1alpha1-objects-are-migrated)
3. [Remove deprecated items dropped by 1.0](#remove-deprecated-items-dropped-by-10)
4. [Replace Kubernetes bindings](#replace-kubernetes-bindings)
5. [Check your Helm values](#check-your-helm-values)
6. [Upgrade `ngrok-crds` Helm Chart if installed separately](#upgrade-ngrok-crds-helm-chart-if-installed-separately)
7. [Helm upgrade, verify health](#helm-upgrade-verify-health)
8. [Follow ups](#follow-ups)

## Prerequisite Requirements

### Confirm you are on 0.25

If you are not, follow the [0.25 upgrade guide](upgrading-to-0.25.md) first.

### Back up your 0.25 helm release

```bash
RELEASE=ngrok-operator
NAMESPACE=ngrok-operator

helm get values "$RELEASE" --namespace "$NAMESPACE" \
> ngrok-operator-0.25-values.yaml
helm get manifest "$RELEASE" --namespace "$NAMESPACE" \
> ngrok-operator-0.25-manifest.yaml
```

Both files contain your current credentials, so store them somewhere only you can read.

## Confirm your `v1alpha1` objects are migrated

1.0 does not read `v1alpha1` objects. Every one you created yourself needs its
`ngrok.com/v1` version, created on 0.25 as described in
[Migrate your alpha objects to their v1 versions](upgrading-to-0.25.md#migrate-your-alpha-objects-to-their-v1-versions).
The operator already migrated the objects it created for you.

Gut check. List the legacy objects, then the v1 objects. Ignore kubectl's
deprecation warnings.

```bash
kubectl get agentendpoints.ngrok.k8s.ngrok.com,cloudendpoints.ngrok.k8s.ngrok.com,ngroktrafficpolicies.ngrok.k8s.ngrok.com,domains.ingress.k8s.ngrok.com,ippolicies.ingress.k8s.ngrok.com -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,ID:.status.id,REASON:.status.conditions[?(@.type=="Ready")].reason'
kubectl get agentendpoints.ngrok.com,cloudendpoints.ngrok.com,trafficpolicies.ngrok.com,domains.ngrok.com,ippolicies.ngrok.com -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,ID:.status.id,READY:.status.conditions[?(@.type=="Ready")].status'
```

Every legacy object should show `SupersededByV1`, which means its v1 version
took over. Two exceptions. A Domain the operator created may not, as long as
its ID appears in the second list. An `NgrokTrafficPolicy` never does, so check
for a `TrafficPolicy` with the same name and namespace instead. Every v1 object
should be `Ready`.

> [!WARNING]
> Migrate on 0.25, not after. An `AgentEndpoint` you missed goes offline when
> 1.0 starts. Other missed objects keep working in ngrok but are no longer
> managed, and a v1 object first created on 1.0 gets a new ngrok resource
> instead of taking over the old one. If you find a miss after upgrading, roll
> back to 0.25 and migrate them there.

## Remove deprecated items dropped by 1.0

Items deprecated in 0.24 and 0.25 are now removed in 1.0. If you completed
those guides, these are already done. If any of these still exist, follow the
linked section to update them:

- [`k8s.ngrok.com/*` annotations, Gateway TLS options and the `k8s.ngrok.com/http2` `appProtocol` -> `ngrok.com/*`](upgrading-to-0.24.md#rename-user-set-annotations). 1.0 ignores the old keys, so a forgotten `k8s.ngrok.com/traffic-policy` serves the route without its policy.
- [Ingress backends and HTTPRoute `ExtensionRef` filters that name `NgrokTrafficPolicy` -> `kind: TrafficPolicy` in group `ngrok.com`](upgrading-to-0.25.md#trafficpolicy). 1.0 rejects the old kind. A rejected route filter is dropped and the route keeps serving without that policy.
- [`ngrok.credentials.apiKey` and `ngrok.credentials.authtoken` -> `ngrok.credentials.accessToken`](upgrading-to-0.25.md#create-an-access-token). The old keys now fail the render.
- [Tooling that reads the `k8s.ngrok.com/controller-name` or `k8s.ngrok.com/controller-namespace` labels or the `k8s.ngrok.com/finalizer` finalizer -> the same keys under `ngrok.com/`](upgrading-to-0.25.md#remove-deprecated-fields-dropped-by-025).

Gut check. Both commands print nothing when you are done. Drop the Gateway API
kinds if you don't use them. The first one can also match `k8s.ngrok.com/*`
keys of your own that the operator never read.

```bash
kubectl get ingress,service,gateways.gateway.networking.k8s.io -A -o yaml | grep -nE '(^|[^.])k8s\.ngrok\.com/'
kubectl get ingress,httproutes.gateway.networking.k8s.io -A -o yaml | grep -niE 'NgrokTrafficPolicy|ngrok\.k8s\.ngrok\.com'
```

## Replace Kubernetes bindings

1.0 removes Kubernetes bindings. Endpoints started with `--binding kubernetes`
are no longer projected into the cluster, and the bindings-forwarder
Deployment is gone. Use [private endpoints](../specs/features/private-endpoints.md)
(`ngrok.features.privateEndpoints.enabled`) instead. The endpoint owner starts
a private endpoint on a `*.ngrok.direct` URL, and pods call
`https://my-svc.ngrok.direct` instead of `http://my-svc.my-ns`.

Switch callers before upgrading. The old `my-svc.my-ns` names stop working
when 1.0 starts. The leftover bindings Services are cleaned up in
[Follow ups](#delete-bindings-leftovers).

## Check your Helm values

The 1.0 chart rejects values keys it does not know, so a typo fails the render
instead of being dropped. Run `helm upgrade --dry-run` with your values and
fix any `additional properties ... not allowed` error. Delete
`ngrok.features.bindings` and `components.bindingsForwarder`, even if they are
set to `enabled: false`. If you use Argo CD or Flux, fix your values in Git
first, since they render the chart with the same check.

### Cleanup hook image

The hook that drains the operator on `helm uninstall` now runs
`alpine/kubectl` instead of `bitnami/kubectl`, which Bitnami no longer
updates. Nothing to do unless one of these applies:

- **You upgrade with `--reuse-values`.** Helm keeps the old image. Use `--reset-then-reuse-values` instead, or set `components.cleanupHook.image.repository` to `alpine/kubectl`.
- **You set `components.cleanupHook.image` or mirror images.** Point it at `alpine/kubectl` or your mirror of it, and drop any Bitnami tag. To pin it, set `digest`.

## Upgrade `ngrok-crds` Helm Chart if installed separately

Follow the same steps as in the
[0.25 guide](upgrading-to-0.25.md#upgrade-ngrok-crds-helm-chart-if-installed-separately)
with `TARGET_VERSION=1.0.0`, before you upgrade the operator. The 1.0 CRDs
change no objects while the operator is still on 0.25.

## Helm upgrade, verify health

### Helm Upgrade to 1.0

```bash
TARGET_VERSION=1.0.0

helm repo update ngrok

helm upgrade "$RELEASE" ngrok/ngrok-operator \
  --namespace "$NAMESPACE" \
  --version "$TARGET_VERSION" \
  --values ngrok-operator-0.25-values.yaml \
  --wait
```

If you run more than one operator release, or use `watchNamespace`, upgrade
every release.

### Verify Health

```bash
kubectl get deployments,pods --namespace "$NAMESPACE"
kubectl get kubernetesoperators.ngrok.com -A
```

### What changes on its own

On start, 1.0 removes the operator's finalizers from every `v1alpha1` object
it watches, so that 1.1 can delete the legacy CRDs without objects getting
stuck. This never calls the ngrok API, and it leaves your `ngrok.com/v1`
objects and other finalizers alone.

### Rolling back

Rolling back to 0.25 is safe via a `helm rollback` command. The legacy CRDs
are still installed, and 0.25 serves the `ngrok.com/v1` objects as before.

## Follow ups

### Confirm no legacy object keeps an ngrok finalizer

Gut check before upgrading to 1.1. It prints nothing when you are done.

```bash
kubectl get agentendpoints.ngrok.k8s.ngrok.com,cloudendpoints.ngrok.k8s.ngrok.com,kubernetesoperators.ngrok.k8s.ngrok.com,ngroktrafficpolicies.ngrok.k8s.ngrok.com,domains.ingress.k8s.ngrok.com,ippolicies.ingress.k8s.ngrok.com,boundendpoints.bindings.k8s.ngrok.com -A -o custom-columns='KIND:.kind,NAMESPACE:.metadata.namespace,NAME:.metadata.name,FINALIZERS:.metadata.finalizers' | grep 'ngrok.com/finalizer'
```

A row usually means no 1.0 release watches that namespace. Remove
`ngrok.com/finalizer` and `k8s.ngrok.com/finalizer` from it with
`kubectl edit`. This makes no ngrok API call.

### Delete bindings leftovers

Upgrading deletes no Services. Once nothing calls the old `my-svc.my-ns`
names, delete the Services bindings left behind, the bindings TLS Secret and
the `BoundEndpoint` objects:

```bash
kubectl delete service -A -l ngrok.com/endpoint-binding-namespace="$NAMESPACE"
kubectl delete secret -n "$NAMESPACE" ngrok-operator-default-tls --ignore-not-found
kubectl delete boundendpoints.bindings.k8s.ngrok.com -n "$NAMESPACE" --all
```

## What's next: 1.1

`1.1` removes the `v1alpha1` CRDs from the chart, and Kubernetes deletes every
object still stored under them. Because 1.0 removed their finalizers, nothing
gets stuck and no ngrok resource is touched. Remove the `v1alpha1` kinds from
your Helm charts, GitOps repos and manifests before upgrading to 1.1, or those
applies will fail.
See the [1.1 upgrade guide](upgrading-to-1.1.md).

## Feedback and support

We tried to cover all of our bases in these instructions, but if you have any remaining questions or run into issues, either reach out to your ngrok customer rep, or file an issue on the [github issues page](https://github.com/ngrok/ngrok-operator/issues)
