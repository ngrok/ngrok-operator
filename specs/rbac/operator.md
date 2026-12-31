# Operator (api-manager) RBAC

Runs most controllers plus drain logic and needs the broadest access. Permissions
are bound to the `ngrok-operator` ServiceAccount across several roles, split by
where the underlying resources live and how they must be scoped. See
[README.md](README.md#namespace-scoping) for the cross-component scoping strategy
and the cache/RBAC caveats.

Roles bound to this ServiceAccount:

- a watchNamespace-following Role/ClusterRole (user workloads)
- an always-cluster-scoped ClusterRole (cluster-scoped K8s resources)
- a release-namespace leader-election Role
- a release-namespace operator-state Role
- a release-namespace private endpoints Role (only when `ngrok.features.privateEndpoints.enabled: true`)

## Cluster-scoped resources (always ClusterRole)

### Core API (`""`)

| Resource | Verbs | Used by |
|---|---|---|
| `namespaces` | get, list, watch | HTTPRoute (cross-ns refs), Namespace controller |

### Networking (`networking.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `ingressclasses` | get, list, watch | Ingress controller (class filtering) |

### Gateway API (`gateway.networking.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `gatewayclasses` | get, list, patch, update, watch | GatewayClass controller |
| `gatewayclasses/status` | get, list, patch, update, watch | GatewayClass controller |
| `gatewayclasses/finalizers` | patch, update | GatewayClass controller |

## Namespace-scoped resources (Role when watchNamespace set, else ClusterRole)

### Core API (`""`)

| Resource | Verbs | Used by |
|---|---|---|
| `configmaps` | get, list, watch | Gateway `frontendValidation` CA-bundle reads; driver resource store |
| `events` | create, patch | Event recording across all controllers |
| `secrets` | get, list, watch | Ingress/Gateway (TLS reads). The api-manager never writes Secrets. |
| `services` | get, list, patch, update, watch | Service controller (status/annotations), Ingress/Gateway backend resolution. |
| `services/finalizers` | patch, update | Service controller |
| `services/status` | get, list, patch, update, watch | Service controller |

### Events (`events.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `events` | create, patch, update | Event recording across all controllers |

### Networking (`networking.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `ingresses` | get, list, patch, update, watch | Ingress controller |
| `ingresses/finalizers` | patch, update | Ingress controller |
| `ingresses/status` | get, list, update, watch | Ingress controller |

### Gateway API (`gateway.networking.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `gateways` | get, list, patch, update, watch | Gateway controller |
| `gateways/finalizers` | patch, update | Gateway controller |
| `gateways/status` | get, list, update, watch | Gateway controller |
| `httproutes` | get, list, patch, update, watch | HTTPRoute controller |
| `httproutes/finalizers` | patch, update | HTTPRoute controller |
| `httproutes/status` | get, list, update, watch | HTTPRoute controller |
| `tcproutes` | get, list, patch, update, watch | TCPRoute controller |
| `tcproutes/finalizers` | patch, update | TCPRoute controller |
| `tcproutes/status` | get, list, update, watch | TCPRoute controller |
| `tlsroutes` | get, list, patch, update, watch | TLSRoute controller |
| `tlsroutes/finalizers` | patch, update | TLSRoute controller |
| `tlsroutes/status` | get, list, update, watch | TLSRoute controller |
| `referencegrants` | get, list, watch | ReferenceGrant controller |

### ngrok API (`ngrok.com`)

| Resource | Verbs | Used by |
|---|---|---|
| `domains` | create, delete, get, list, patch, update, watch | Domain controller, Drain |
| `domains/finalizers` | patch, update | Domain controller |
| `domains/status` | get, patch, update | Domain controller |
| `ippolicies` | delete, get, list, patch, update, watch | IPPolicy controller, Drain. No `create` — the operator never creates the k8s IPPolicy CR (cloud-API only). |
| `ippolicies/finalizers` | patch, update | IPPolicy controller |
| `ippolicies/status` | get, patch, update | IPPolicy controller |
| `agentendpoints` | create, delete, get, list, patch, update, watch | Drain (cleanup), driver (creates from ingress/gateway) |
| `agentendpoints/finalizers` | patch, update | AgentEndpoint lifecycle |
| `agentendpoints/status` | get, patch, update | AgentEndpoint lifecycle |
| `cloudendpoints` | create, delete, get, list, patch, update, watch | CloudEndpoint controller, Drain |
| `cloudendpoints/finalizers` | patch, update | CloudEndpoint controller |
| `cloudendpoints/status` | get, patch, update | CloudEndpoint controller |
| `trafficpolicies` | get, list, watch | TrafficPolicy controller — no spec writes or finalizer (resolves policy refs) |
| `trafficpolicies/status` | get, patch, update | TrafficPolicy controller — writes `Ready`/`Valid` validation conditions |

## Leader election (always Role in release namespace)

### Core API (`""`)

| Resource | Verbs | Used by |
|---|---|---|
| `configmaps` | create, delete, get, list, patch, update, watch | controller-runtime leader election |
| `events` | create, patch | Leader election event recording |

### Coordination (`coordination.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `leases` | create, delete, get, list, patch, update, watch | controller-runtime leader election |

## Operator state (always Role in release namespace)

These resources live in the release namespace regardless of `watchNamespace` because they are owned by the operator itself, not by the user.

### ngrok API (`ngrok.com`)

| Resource | Verbs | Used by |
|---|---|---|
| `kubernetesoperators` | create, get, list, patch, update, watch | KubernetesOperator controller — singleton CR for the operator's own state. No `delete` (the cleanup hook owns deletion, via its own role). |
| `kubernetesoperators/finalizers` | patch, update | KubernetesOperator controller |
| `kubernetesoperators/status` | get, patch, update | KubernetesOperator controller |

### Bindings (`bindings.k8s.ngrok.com`)

| Resource | Verbs | Used by |
|---|---|---|
| `boundendpoints` | get, list, patch, watch | Legacy finalizer sweeper strips finalizers from leftover BoundEndpoints. Dropped in 1.1 with the CRD. |

## Private endpoints (Role in release namespace, conditional)

The PrivateEndpoint poller and controller act only in the release namespace: the CRs and the per-hostname Services both live there, regardless of `watchNamespace`. The Role (`<fullname>-private-endpoints-manager`, in `templates/api-manager/private-endpoints-role.yaml`) is rendered only when `ngrok.features.privateEndpoints.enabled: true`, because nothing else reads PrivateEndpoints.

### ngrok API (`ngrok.com`)

| Resource | Verbs | Used by |
|---|---|---|
| `privateendpoints` | create, delete, get, list, update, watch | Poller (create, delete stale CRs, restore drifted spec and labels); controller reads, uncached for port allocation |
| `privateendpoints/status` | get, patch, update | PrivateEndpoint controller (`clusterIP`, `forwarderPort`, `Ready`) |

### Core API (`""`)

| Resource | Verbs | Used by |
|---|---|---|
| `services` | create, delete, get, list, patch, update, watch | PrivateEndpoint controller creates, updates and deletes the per-hostname Services |

### Events (`events.k8s.io`)

| Resource | Verbs | Used by |
|---|---|---|
| `events` | create, patch | Poller records a `NotAdopted` Event on a hand-made PrivateEndpoint. The api-manager's main events rule follows `watchNamespace`, which may not include the release namespace. |
