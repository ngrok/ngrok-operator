# Private Endpoints Feature

## Overview

The private endpoints feature makes the ngrok account's private endpoints reachable from any pod in the cluster by their real URL, over HTTP, HTTPS, TLS and raw TCP. A pod runs `curl https://foo.ngrok.direct` or `redis-cli -h bar.ngrok.direct -p 6379` exactly as it would outside the cluster. No per-endpoint Kubernetes configuration, `service.namespace` URL convention or `kubernetes` binding is involved.

Only endpoints under `*.ngrok.direct` are mirrored.

Private endpoints is opt-in (`ngrok.features.privateEndpoints.enabled: false` by default).

## Configuration

| Helm Value                                                | Description                                                      | Default |
|-----------------------------------------------------------|------------------------------------------------------------------|---------|
| `ngrok.features.privateEndpoints.enabled`                 | Enable the private endpoints feature                             | `false` |
| `ngrok.features.privateEndpoints.privateDialProtocol`     | `auto` races QUIC against HTTP/2 and keeps the first to connect; `quic` or `h2` uses only that one | `auto` |
| `ngrok.features.privateEndpoints.privateDialQuicServer`   | Private dial server (host:port) for HTTP/3 (QUIC, UDP/443) | `quic.connect-endpoint.ngrok.com:443` |
| `ngrok.features.privateEndpoints.privateDialH2Server`     | Private dial server (host:port) for HTTP/2 (TLS, TCP/443) | `h2.connect-endpoint.ngrok.com:443` |
| `ngrok.credentials.privateEndpointForwarder.accessToken`  | Access token for the forwarder; falls back to `ngrok.credentials.accessToken` | `""` |

There are no selectors: every eligible private endpoint in the account is mirrored. The poll interval (10s) and the forwarder port range (20000–20999) are fixed.

## Components

| Component                    | Runs in          | Description                                                        |
|------------------------------|------------------|--------------------------------------------------------------------|
| PrivateEndpoint CRD          |                  | One per private endpoint URL, in the operator namespace            |
| PrivateEndpoint poller       | api-manager      | Mirrors the account's private endpoints into PrivateEndpoint CRs   |
| PrivateEndpoint controller   | api-manager      | Creates one Service per hostname and assigns each endpoint a forwarder port |
| Private Endpoint Forwarder   | own Deployment   | Listens on each forwarder port and dials the endpoint over private dial |

## Flow

1. Every 10s the poller lists the account's endpoints from the ngrok API and creates, restores or deletes `PrivateEndpoint` CRs in the operator namespace to match (see [Endpoint Selection](#endpoint-selection)).
2. The PrivateEndpoint controller gives each hostname one `ClusterIP` Service in the operator namespace, named after the hostname (`foo.ngrok.direct` → `foo-ngrok-direct`). The Service has one port per endpoint on that hostname, mapping the endpoint's port to a forwarder port unique within the cluster.
3. The controller writes the Service's ClusterIP and the endpoint's forwarder port to the CR's status and sets `Ready`.
4. Every forwarder replica opens a listener on each forwarder port in status.
5. Cluster DNS rewrites `foo.ngrok.direct` to `foo-ngrok-direct.<operator-namespace>.svc.cluster.local` (see [DNS](#dns)).

A pod reaching an endpoint:

```
pod ─DNS foo.ngrok.direct─▶ cluster DNS rewrite ─▶ foo-ngrok-direct.<ns>.svc ─▶ ClusterIP
pod ─TCP ClusterIP:443─▶ Service ─▶ forwarder :<forwarderPort> ─▶ private dial foo.ngrok.direct:443 ─▶ endpoint
```

The forwarder never inspects or terminates traffic. It reads no Host header or SNI, and does no TLS. Private dial matches `(hostname, port)` to the endpoint, so one IP per hostname plus the destination port is enough.

| Scheme  | Who terminates TLS                                     | Client sees                          |
|---------|--------------------------------------------------------|--------------------------------------|
| `http`  | No TLS on the client leg                               | Plain HTTP                           |
| `https` | ngrok, with its publicly trusted `*.ngrok.direct` cert | A certificate that verifies          |
| `tls`   | The endpoint's origin, end to end                      | The origin's own certificate         |
| `tcp`   | n/a                                                    | Raw bytes                            |

Within about one poll interval of an endpoint starting, its CR is `Ready` and the forwarder listens on its port. When an endpoint goes away, its CR and its port on the Service are removed on the next poll; when it was the hostname's last endpoint, the Service is deleted too.

## Endpoint Selection

The poller lists every endpoint in the account. Server-side filtering is not used: the ngrok API supports a `filter` parameter on the endpoints list, but the ngrok-api-go client the operator uses does not expose it. Selection is done client-side by the rules below.

An endpoint is mirrored when all of the following hold:

- It is not bound as `kubernetes`. Those endpoints belonged to the Kubernetes bindings feature, which was removed in 1.0.
- Its URL parses: scheme `http`, `https`, `tls` or `tcp`, a hostname, and a port. `http` defaults to 80, `https` and `tls` to 443; `tcp` must give one.
- Its hostname is under `.ngrok.direct`.

Pooled endpoints share one URL and are mirrored as a single CR. Endpoints that fail to parse are skipped and logged at debug level.

## DNS

The operator never edits cluster DNS, and the chart does not configure it. The cluster administrator must add a rule to cluster DNS that maps each single-label `<name>.ngrok.direct` to `<name>-ngrok-direct.<operator-namespace>.svc.<cluster-domain>`, answering with the queried name. For CoreDNS:

```
rewrite stop name regex ^([a-z][a-z0-9-]*)\.ngrok\.direct\.$ {1}-ngrok-direct.<ns>.svc.cluster.local. answer auto
```

- Only single-label names match, so other names keep resolving as before.
- The rule matches by syntax, not by known endpoints: an `*.ngrok.direct` name with no Service gets `NXDOMAIN`.

For development on kind, `make kind-private-endpoints-dns` (`scripts/kind-private-endpoints-dns.sh`) adds this rule to the main `.:53` server block of the kind cluster's CoreDNS and restarts it. Re-running it replaces the rule. It is not meant for other clusters.

## Uninstall

Nothing the feature creates carries a finalizer, and it creates nothing on the ngrok side, so uninstalling never waits on it and the [drain](draining.md) does not touch it under either policy. What remains depends on how the operator is removed:

| Removal | PrivateEndpoint CRs | Per-hostname Services |
|---------|---------------------|-----------------------|
| `helm uninstall` with `installCRDs: true` | Deleted with the CRD | Left in the release namespace |
| `helm uninstall` with CRDs installed separately | Left | Left |
| `ngrok.features.privateEndpoints.enabled: false` | Left; adopted again if re-enabled | Left; adopted again if re-enabled |
| Deleting the release namespace | Deleted | Deleted |

Leftover Services select no pods, so their names still resolve through the CoreDNS rewrite but connections to them fail. Remove them with `kubectl delete svc -n <namespace> -l ngrok.com/managed-by=private-endpoint-poller`, and remove the cluster's CoreDNS rewrite rule.

## Pod Identity

The forwarder sends the identity of the calling pod on each private dial: its UID, name, namespace, and its annotations under `ngrok.com/`. It finds the pod by the connection's source IP. Traffic Policy on the endpoint can match on these values. This is always on when the feature is enabled, and needs read access to Pods in every namespace (see [RBAC](../rbac/private-endpoint-forwarder.md)).

When no pod has the source IP, the forwarder sends an empty identity, and ngrok reports that no pod identity was given. See the [forwarder spec](../controllers/private-endpoint-forwarder.md#pod-identity) for the full rules.

ngrok uses the identity only when the forwarder's access token has the `gateway:pod-identity:assert` scope. Without the scope, ngrok ignores it, and `conn.k8s.pod.*` stays empty with no error code. Only an account admin can grant the scope, and a token loses it when its owner stops being an admin. Give the forwarder a token owned by an admin bot user, so the identity does not stop when a person's role changes. See [Credentials](../helm/private-endpoint-forwarder.md#credentials).

> **The identity is not verified.** ngrok takes it as the forwarder sends it. The scope limits who can send an identity to tokens an admin set up, but any token with the scope can send any identity. Keep that token secret, and treat the identity as a label set by the cluster's operator, not as authentication.

## Known Limitations

| Limitation | Detail |
|------------|--------|
| Account-wide exposure | Every mirrored private endpoint is reachable from every pod in the cluster. There are no selectors, and DNS configuration is not authorization. |
| Unverified pod identity | The pod identity on each dial is not verified by ngrok. Any token with the `gateway:pod-identity:assert` scope can send any identity. See [Pod Identity](#pod-identity). |
| Pod identity needs an admin-granted scope | Without `gateway:pod-identity:assert` on the forwarder's token, ngrok ignores the identity and `conn.k8s.pod.*` is empty. Nothing in the operator reports this. |
| Pod identity at startup | A pod that connects right after it starts can be dialed with an empty identity (`ERR_NGROK_28001`), because the forwarder sees a pod's IP only after the kubelet reports it to the API server. A policy that denies on a missing identity should expect such callers to retry. |
| Single-label hostnames | Only `<label>.ngrok.direct` is supported, where `<label>` is a DNS-1035 label of at most 50 characters. Other hostnames are mirrored but not wired (`UnsupportedHostname`). |
| TCP/443 egress | The forwarder needs outbound TCP/443 for HTTP/2. QUIC is used only when UDP/443 is open and the node allows large UDP buffers (7 MiB; otherwise privatedial skips QUIC), so most clusters run on HTTP/2. |
| Capacity | Forwarder ports come from 20000–20999, so a cluster serves at most 1000 endpoint-ports. Forwarder replicas add throughput, not capacity. |
| `Ready` means configured | `Ready=True` means the Service and forwarder port are in place, not that a forwarder has bound the port, that DNS is configured, or that the endpoint is reachable. |
| IPv4 | Forwarder listeners bind `0.0.0.0`, and each hostname's Service is single-stack, so a PrivateEndpoint's `status.clusterIP` holds one IPv4 address. |
| One install per cluster | The DNS rule sends `*.ngrok.direct` to one namespace, so only one installation per cluster can serve private endpoints. |
| No idle timeout | A connection stays open until one side closes it. |
| Trusted namespace | The controller and forwarder act on any PrivateEndpoint in the operator namespace. Write access to PrivateEndpoints or their status there amounts to routing control. |

## Related Specs

- [PrivateEndpoint CRD](../crds/privateendpoint.md)
- [PrivateEndpoint controller](../controllers/privateendpoint.md)
- [Private Endpoint Forwarder controller](../controllers/private-endpoint-forwarder.md)
- [Private Endpoint Forwarder Helm values](../helm/private-endpoint-forwarder.md)
- [Private Endpoint Forwarder RBAC](../rbac/private-endpoint-forwarder.md)

## When Disabled

When `ngrok.features.privateEndpoints.enabled: false`:
- The private-endpoint-forwarder Deployment, ServiceAccount and Roles are not created
- The api-manager does not run the poller or the PrivateEndpoint controller
- The `PrivateEndpoint` CRD is still installed with the other CRDs

Existing PrivateEndpoint CRs and Services are not cleaned up when the feature is turned off; see [Uninstall](#uninstall).
