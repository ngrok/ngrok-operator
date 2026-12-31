# RBAC

## Overview

The ngrok-operator uses Kubernetes Role-Based Access Control (RBAC) to authorize its components to interact with the Kubernetes API. Three separate components each have their own ServiceAccount and RBAC configuration:

| Component              | Scope               | Purpose                                            |
|------------------------|---------------------|----------------------------------------------------|
| Operator (api-manager) | Cluster + Namespace | Main controller managing all CRDs and resources    |
| Agent                  | Cluster             | Agent tunnel management                            |
| Private Endpoint Forwarder | Cluster + Namespace | Private endpoint forwarding                    |

## Architecture

| Deployment          | ServiceAccount                          | Controllers                                                                                                                                                            | Conditional?          |
|---------------------|-----------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------|
| api-manager         | `ngrok-operator`                        | Ingress, Domain, IPPolicy, CloudEndpoint, TrafficPolicy, KubernetesOperator, Gateway, HTTPRoute, TCPRoute, TLSRoute, GatewayClass, Namespace, ReferenceGrant, Service, PrivateEndpoint (when enabled) + Drain + legacy finalizer sweeper | No |
| agent-manager       | `ngrok-operator-agent`                  | AgentEndpoint                                                                                                                                                          | Yes (`ngrok.features.ingress.enabled`) |
| private-endpoint-forwarder | `ngrok-operator-private-endpoint-forwarder` | Private Endpoint Forwarder                                                                                                                                  | Yes (`ngrok.features.privateEndpoints.enabled`) |

### Management approach

All RBAC is hand-managed in Helm templates. `controller-gen` is used only for CRDs and webhooks, not for RBAC generation. This follows the pattern used by cert-manager, Kyverno, ArgoCD, and other multi-deployment operators.

### Namespace-scoping

The api-manager's permissions split into two categories based on where the underlying resources actually live, not just on `watchNamespace`:

- **User workloads** (Ingress, Gateway routes, AgentEndpoint, CloudEndpoint, Domain, IPPolicy, TrafficPolicy, Service, etc.) — follow `watchNamespace`. Role in the watched namespace, or ClusterRole when watchNamespace is unset.
- **Operator state** (KubernetesOperator CR, leftover BoundEndpoints for the finalizer sweeper) — always in the release namespace. The KubernetesOperator CR is a singleton owned by the operator, so it never lives in a user-chosen `watchNamespace`. BoundEndpoints were only ever created in the release namespace.

Cluster-scoped K8s resources (namespaces, ingressclasses, gatewayclasses) always require a ClusterRole regardless.

| Component | Default mode | watchNamespace mode |
|---|---|---|
| api-manager: user workloads | ClusterRole + ClusterRoleBinding | Role + RoleBinding (in watchNamespace) **plus** ClusterRole + ClusterRoleBinding (cluster-scoped K8s resources only) |
| api-manager: operator state | Role + RoleBinding (always release ns) | No change |
| agent-manager: user workloads | ClusterRole + ClusterRoleBinding | Role + RoleBinding (in watchNamespace) |
| agent-manager: operator state (KubernetesOperator drain reads) | Role + RoleBinding (always release ns) | No change |
| api-manager: private endpoints (PrivateEndpoint + per-hostname Services) | Role + RoleBinding (always release ns, only when enabled) | No change |
| private-endpoint-forwarder | Role + RoleBinding (always release ns) **plus** ClusterRole + ClusterRoleBinding (pods only) | No change — callers can be in any namespace |
| leader-election | Role + RoleBinding (always release ns) | No change |

> **KubernetesOperator cache scope**: the `KubernetesOperator` CR is a singleton owned by the operator and always lives in the release namespace, regardless of `watchNamespace`. Both `cmd/api-manager.go` and `cmd/agent-manager.go` use a per-resource cache scope (`cache.Options.ByObject`) to pin this resource to the release namespace, so the cache list/watch matches the release-namespace-only RBAC grant. The api-manager pins leftover BoundEndpoints to the release namespace the same way, for the finalizer sweeper.

### Helm template organization

RBAC lives in per-component directories under `helm/ngrok-operator/templates/`:

```
api-manager/        role.yaml (watchNamespace-following Role/ClusterRole)
                    rolebinding.yaml
                    leader-election-role.yaml (always release ns — controller-runtime infra)
                    release-namespace-role.yaml (always release ns — KubernetesOperator CR + legacy BoundEndpoint sweep)
agent/              role.yaml (watchNamespace-following Role/ClusterRole)
                    rolebinding.yaml
                    release-namespace-role.yaml (always release ns — KubernetesOperator drain reads)
api-manager/        private-endpoints-role.yaml (always release ns — PrivateEndpoints + per-hostname Services; only when features.privateEndpoints.enabled)
private-endpoints/  rbac.yaml (forwarder ServiceAccount, Role, and Pods ClusterRole; only when features.privateEndpoints.enabled)
rbac/crd-access/    editor/viewer ClusterRoles for end-users
```

## Design Principles

- **Least privilege**: Each component only has the permissions it needs.
- **Cluster-scoped for CRDs**: CRDs and cross-namespace resources require ClusterRoles.
- **Namespace-scoped for internal state**: Leader election and operator state use namespaced Roles.
- **Conditional permissions**: Some permissions (e.g., private endpoints) are only granted when the corresponding feature is enabled.

## Component permissions

Each component's full permission tables — with per-rule `Used by` attribution — live in its own file, matching the one-ServiceAccount-per-component split above. No role is shared between components; each ServiceAccount is bound only to its own component's roles.

- **api-manager** — [operator.md](operator.md): the broadest set. A watchNamespace-following Role/ClusterRole, an always-cluster-scoped ClusterRole, plus release-namespace leader-election and operator-state Roles.
- **agent-manager** — [agent.md](agent.md): AgentEndpoint controller. A watchNamespace-following Role/ClusterRole plus a release-namespace operator-state Role.
- **private-endpoint-forwarder** — [private-endpoint-forwarder.md](private-endpoint-forwarder.md): Private Endpoint Forwarder controller. A release-namespace Role reading PrivateEndpoints plus a cluster-wide Pods ClusterRole.

## Cleanup hook

Helm pre-delete hook that cleans up KubernetesOperator resources. Uses a dedicated ServiceAccount with a Role scoped to the release namespace.

| Resource | API Group | Verbs | Used by |
|---|---|---|---|
| kubernetesoperators | ngrok.com | delete, get, list, watch | Pre-delete cleanup job |

## CRD access roles

End-user ClusterRoles for granting read/write access to operator CRDs via RBAC aggregation. These are not bound to any operator ServiceAccount. Users bind them to their own subjects.

Each CRD gets an editor role (full CRUD + status read) and a viewer role (read-only + status read). See [aggregation.md](aggregation.md) for the full role definitions.

| CRD | API Group | Editor | Viewer |
|---|---|---|---|
| AgentEndpoint | ngrok.com | Yes | Yes |
| CloudEndpoint | ngrok.com | Yes | Yes |
| KubernetesOperator | ngrok.com | Yes | Yes |
| TrafficPolicy | ngrok.com | Yes | Yes |
| Domain | ngrok.com | Yes | Yes |
| IPPolicy | ngrok.com | Yes | Yes |
| BoundEndpoint (inert, deleted in 1.1) | bindings.k8s.ngrok.com | Yes | Yes |

`crdAccessRoles.annotations` in values.yaml adds annotations to these roles. The roles do not aggregate into the built-in `admin`, `edit` and `view` roles, because Kubernetes aggregates by label. See [aggregation.md](aggregation.md).

## Verification

The Helm templates are the single source of truth for RBAC. Three layers of verification exist:

1. **Helm unit tests** — 134 tests with snapshot assertions covering every Role, ClusterRole, RoleBinding, and ClusterRoleBinding across both default and namespace-scoped modes. Run with `make helm-test`.
2. **Manifest bundle** — `manifest-bundle.yaml` is regenerated by `make manifest-bundle` and diffed in CI. Any RBAC change shows up as a diff.
3. **Go tests** — controller integration tests verify that controllers can perform the operations they need.

After RBAC changes, run:
```bash
make build && make test && make helm-update-snapshots && make manifest-bundle
```

For live cluster verification:
```bash
kubectl auth can-i --list \
  --as=system:serviceaccount:<ns>:<sa-name> \
  -n <ns>
```
