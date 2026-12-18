# Helm Chart — Private Endpoint Forwarder Deployment

## Overview

The private endpoint forwarder runs as a separate deployment that forwards in-cluster connections to ngrok private endpoints over private dial. It is only deployed when `ngrok.features.privateEndpoints.enabled: true`, and is skipped when `ngrok.features.oneClickDemoMode.enabled: true`.

## Pod Settings

Any key from `components.common` (see [common.md](common.md)) can also be set here to override it for this component alone.

| Parameter | Description | Default |
|-----------|-------------|---------|
| `components.privateEndpointForwarder.replicaCount` | Number of replicas | `1` |
| `components.privateEndpointForwarder.resources` | Container resource requests/limits | `{}` |
| `components.privateEndpointForwarder.lifecycle` | Overrides `components.common.lifecycle` | (inherits) |
| `components.privateEndpointForwarder.extraVolumes` | Overrides `components.common.extraVolumes` | (inherits) |
| `components.privateEndpointForwarder.extraVolumeMounts` | Overrides `components.common.extraVolumeMounts` | (inherits) |
| `components.privateEndpointForwarder.serviceAccount.create` | Create a ServiceAccount | `true` |
| `components.privateEndpointForwarder.serviceAccount.name` | ServiceAccount name (auto-generated if empty) | `""` |
| `components.privateEndpointForwarder.serviceAccount.annotations` | ServiceAccount annotations | `{}` |

Pods carry `app.kubernetes.io/component: private-endpoint-forwarder`, which the per-hostname Services select. Probes: liveness `/healthz` and readiness `/readyz` on port 8081; metrics on port 8080.

## RBAC

The chart renders a namespaced Role for PrivateEndpoints and a ClusterRole for read access to Pods in every namespace, both bound to the forwarder's ServiceAccount. The ClusterRole lets the forwarder find the calling Pod and send its identity; it is rendered whatever `watchNamespace` is. See [RBAC](../rbac/private-endpoint-forwarder.md).

**Upgrade note:** the chart binds this ClusterRole to the forwarder's ServiceAccount even when `components.privateEndpointForwarder.serviceAccount.create: false`. If you manage the forwarder's RBAC yourself instead of applying the chart's, grant its ServiceAccount get, list and watch on `pods` in every namespace. Without it the forwarder's cache never syncs and the pod never becomes Ready.

## Credentials

The forwarder mounts the `PRIVATE_ENDPOINTS_ACCESS_TOKEN` key of the credentials Secret as `NGROK_ACCESS_TOKEN`.

| Parameter | Description | Default |
|-----------|-------------|---------|
| `ngrok.credentials.privateEndpointForwarder.accessToken` | Access token for the forwarder only; falls back to `ngrok.credentials.accessToken` | `""` |

The token needs `gateway:endpoints:connect` to dial. For ngrok to use the [pod identity](../features/private-endpoints.md#pod-identity) the forwarder sends, it also needs `gateway:pod-identity:assert`. Only an account admin can grant that scope, and the token loses it when its owner stops being an admin, so use a token owned by an admin bot user. Without the scope, connections still work, but `conn.k8s.pod.*` is empty.

With the chart-generated Secret, the key is written only when the feature is enabled, and rendering fails if neither token is set. A Secret named by `ngrok.credentials.secret.name` cannot be checked at render time; it must hold a `PRIVATE_ENDPOINTS_ACCESS_TOKEN` key, or the forwarder does not start.

## Operator Configuration

`components.privateEndpointForwarder.log` overrides `ngrok.log` for the private-endpoint-forwarder alone.

## Network

The cluster must allow outbound TCP/443 from the forwarder pods for private dial over HTTP/2. Outbound UDP/443 is optional: with `privateDialProtocol: auto`, QUIC is used when it is open and the node allows large UDP buffers. Set `privateDialProtocol: quic` to require it, or `h2` to never try it.
