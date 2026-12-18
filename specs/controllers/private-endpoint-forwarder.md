# Private Endpoint Forwarder Controller

## Summary

The Private Endpoint Forwarder controller keeps one TCP listener open per forwarder port in `PrivateEndpoint` status and forwards each accepted connection to that endpoint's `hostname:port` over private dial. It copies bytes only: it reads no Host header or SNI and does no TLS.

## Watches

| Resource          | Relation | Predicate |
|-------------------|----------|-----------|
| `PrivateEndpoint` | Primary  | None; every change triggers a full sync |
| `Pod`             | Read only, indexed by `status.podIP` (see Pod Identity) | Not a trigger; read when a connection is accepted |

PrivateEndpoints are cached from the forwarder's own namespace only. Pods are cached from every namespace, because a caller can run in any of them. Each cached Pod keeps only the fields the lookup reads (name, namespace, UID, ngrok annotations, `spec.hostNetwork`, `status.podIP`, `status.phase`), so the cache stays small in large clusters. The Pod informer starts with the manager, so the first sync waits for it.

## Reconciliation Flow

Every reconcile runs the same full sync, whatever the request. Duplicate detection and closing a listener depend on every endpoint that claims a port, not just the one that changed, so each sync recomputes from the cached list (no API call) instead of applying a single change. Deletes need no finalizer: listeners are in-process state.

1. List all PrivateEndpoints in the namespace.
2. Build the routing table from those with both `status.clusterIP` and `status.forwarderPort` set: `forwarderPort → hostname:port`.
3. Swap the table in atomically.
4. Open a listener on `0.0.0.0:<forwarderPort>` for each port in the table that has none.
5. Close the listener of each port no longer in the table.
6. Return any bind failures, so controller-runtime retries them with backoff.

A first sync runs once the cache has synced, so the table is marked synced even when there are no PrivateEndpoints.

## Routing Table

| Rule | Behavior |
|------|----------|
| Accept-time lookup | The target is looked up when a connection is accepted, not when the listener opens. A port reassigned to another endpoint routes to the new one without reopening the listener. |
| Unknown port | The connection is closed. |
| Ambiguous port | A port claimed by more than one PrivateEndpoint resolves to nothing, so its connections are closed rather than sent to a guessed target. An error naming the ports is logged when the set of ambiguous ports changes. |

## Connection Handling

Each accepted connection is dialed to the endpoint as `hostname:port`, with the caller's [pod identity](#pod-identity), and joined with the client:

| Event | Behavior |
|-------|----------|
| Pod lookup fails | The error is logged and the endpoint is dialed with an empty pod identity. The identity is best effort and never fails a connection. |
| Dial fails | The client is reset, rather than given a clean EOF that looks like an empty response. Dial time is bounded by private dial (5s per dial). |
| One direction reaches EOF | Its destination is half-closed (`CloseWrite`, or `Close` when unsupported). |
| Client half-closes first | No timer starts; the endpoint may take as long as it needs to respond. |
| Endpoint finishes first | The client gets a 5s drain to finish sending, then both sides are closed. A client that never closes cannot pin the stream. |
| Copy error (not EOF) | Both sides are aborted and the error is logged, so a truncated stream is never reported as an orderly close. A TCP client is reset; the private dial stream is cancelled. |

There is no idle timeout: a silent but live peer can hold a connection open.

## Pod Identity

Before it dials, the forwarder finds the Pod whose `status.podIP` is the connection's source IP, and sends that Pod's identity in the dial metadata (`privatedial.WithMetadata`). The lookup is in `internal/podidentity`.

ngrok reserves metadata keys that start with `ngrok.`. The forwarder always sends all four pod identity keys, and ngrok maps them to the `conn.k8s.pod.*` Traffic Policy variables:

| Key | Value |
|-----|-------|
| `ngrok.k8s.pod.uid` | Pod UID |
| `ngrok.k8s.pod.name` | Pod name |
| `ngrok.k8s.pod.namespace` | Pod namespace |
| `ngrok.k8s.pod.annotations` | JSON object of the kept annotations |

The index leaves out Pods whose IP does not name one caller:

- Host-network Pods. They share the node's IP with the node and every other host-network Pod on it.
- Pods in phase `Succeeded` or `Failed`. They keep `status.podIP` after a new Pod reuses the IP.

| Pods with the source IP | Identity sent |
|-------------------------|---------------|
| One | That Pod's UID, name, namespace, and its annotations with the `ngrok.com/` prefix. Other annotations, including the pre-1.0 `k8s.ngrok.com/` prefix, are dropped. |
| None | Empty values, and a log line. ngrok then reports that no pod identity was given. |
| More than one | Empty values, and a log line. A wrong identity could pass a policy that no identity fails. |

A caller in a host-network Pod gets an empty identity. A policy that does not read `conn.k8s.pod.*` is not affected.

The source IP is the caller's Pod IP only when nothing between the caller and the forwarder rewrites it. A CNI or kube-proxy mode that SNATs Service traffic gives the node's IP instead, so the caller gets an empty identity, or a wrong one if a Pod has the node's IP.

ngrok uses the identity only when the forwarder's token has the `gateway:pod-identity:assert` scope, and ignores it otherwise. ngrok does not verify the identity. See [Pod Identity](../features/private-endpoints.md#pod-identity) in the feature spec.

## Private Dial Session

One private dial client per process, connecting to the private dial server with the access token from `NGROK_ACCESS_TOKEN`. The transport is `ngrok.features.privateEndpoints.privateDialProtocol`: `auto` (default) races HTTP/3 over QUIC (`privateDialQuicServer`, default `quic.connect-endpoint.ngrok.com:443`) against HTTP/2 (`privateDialH2Server`, default `h2.connect-endpoint.ngrok.com:443`) and keeps the first to connect for the life of the process; `quic` or `h2` skips the race. privatedial skips QUIC when the node cannot give a UDP socket 7 MiB buffers. The chosen protocol is logged on connect.

HTTP/2 requires `golang.org/x/net` ≥ v0.57: older versions panic on Go 1.27 in `http2.Transport.NewClientConn`, killing the process. `TestPrivateDialHTTP2Connects` guards this.

| Phase | Behavior |
|-------|----------|
| Startup | Connects with a 30s timeout per attempt. Failures, including a rejected token, are retried with backoff from 1s up to 30s; the pod stays running but not Ready. |
| Connected | Transient outages are absorbed by the client without affecting readiness. |
| Permanently done | When the session ends for good (for example, a token revoked and rejected on reconnect), the process exits non-zero so the kubelet restarts the container and re-reads the token. |

## Health Checks

| Endpoint   | Check          | Passes when |
|------------|----------------|-------------|
| `/readyz`  | `routing-table` | The table has synced at least once and the last sync bound every listener it wanted |
| `/readyz`  | `private-dial`  | The private dial session has connected and has not failed |
| `/healthz` | `healthz`       | Always; liveness never depends on ngrok being reachable |

A listener that fails to bind holds readiness and is retried; it does not stop the process.

## Shutdown

On SIGTERM the manager stops and every listener is closed. Connections in flight are dropped; there is no connection draining or preStop hook.

## Created Resources

- TCP listeners (in-process, not Kubernetes resources)

## Notes

- This controller runs in the private-endpoint-forwarder Deployment, not the api-manager.
- Leader election is disabled: every replica serves every port, and the Service spreads connections across them.
- The forwarder opens a listener for any forwarder port in status, without checking it against 20000–20999.
- See [features/private-endpoints.md](../features/private-endpoints.md) for the full feature overview.
