# AgentEndpoint Controller

## Summary

The AgentEndpoint controller reconciles `AgentEndpoint` resources by creating and managing ngrok agent endpoints. It ensures associated domains exist, resolves traffic policies, fetches client certificates, and keeps endpoint status up to date.

It reconciles only the `ngrok.com/v1` `AgentEndpoint`. The deprecated `ngrok.k8s.ngrok.com/v1alpha1` `AgentEndpoint` is no longer reconciled, so one without a v1 twin goes offline. The legacy finalizer sweeper (`internal/legacy`) strips its ngrok finalizers.

## Watches

| Resource              | Relation   | Predicate                                    |
|-----------------------|------------|----------------------------------------------|
| `AgentEndpoint` (`ngrok.com/v1`) | Primary    | AnnotationChanged or GenerationChanged       |
| `TrafficPolicy`  | Secondary  | Indexed by `spec.trafficPolicy.targetRef` |
| `Secret`              | Secondary  | Secrets referenced by client certs or TLS termination        |
| `Domain`              | Secondary  | Mapped by the endpoint's `status.domainRef` or its URL's hostname |

## Reconciliation Flow

1. Ensure the associated Domain exists via `DomainManager.EnsureDomainExists()`.
2. Fetch the traffic policy (by reference or inline).
3. Fetch client certificates from referenced Secrets.
4. Create or update the ngrok agent endpoint via `AgentDriver`.
5. Update status conditions and fields.
6. Call `ReconcileStatus()`.

Every agent replica binds every AgentEndpoint, but only the replica that removes the finalizer closes its tunnel on delete. A replica that reconciles an AgentEndpoint that is gone re-reads it without the cache and closes its own tunnel if it no longer exists.

## Created Resources

- ngrok agent endpoint (via AgentDriver API)
- `Domain` CR (via DomainManager)

A `Domain` whose reservation was skipped because a wildcard parent already
covers it satisfies `DomainReady` like any other ready Domain, and the
`CoveredByWildcardDomain` reason propagates onto the endpoint's condition. See
[domain.md](domain.md#wildcard-domain-coverage).

## TLS Termination (Zero-Knowledge TLS)

AgentEndpoints support agent-side TLS termination via `spec.tlsTermination`. When configured, the ngrok agent decrypts TLS traffic in-cluster before forwarding to the upstream service, so ngrok never sees the plaintext — hence "zero-knowledge" TLS.

`spec.url` must use the `tls://` scheme when `tlsTermination` is set (enforced by XValidation).

### `spec.tlsTermination`

| Field                  | Type           | Description |
|------------------------|----------------|-------------|
| `serverCertificateRef` | `K8sObjectRef` | Reference to a `kubernetes.io/tls` Secret containing the server certificate and key (`tls.crt`, `tls.key`). Must be in the same namespace as the AgentEndpoint. |
| `mutualTLS`            | object         | Optional. When set, enables mTLS — the agent requires or requests client certificates during the TLS handshake. |

### `spec.tlsTermination.mutualTLS`

| Field      | Type           | Description |
|------------|----------------|-------------|
| `clientCAsRef` | `K8sObjectRef` | Reference to a Secret whose `ca.crt` key holds a PEM-encoded CA bundle trusted to sign client certificates. Must be in the same namespace as the AgentEndpoint. |
| `mode`     | string         | `"require"` (client cert required) or `"request"` (client cert requested but optional). |

The controller watches the referenced Secrets and re-reconciles when they change, so certificate rotations are picked up automatically.

## Status

| Field                    | Description                              |
|--------------------------|------------------------------------------|
| `assignedURL`            | The URL assigned by ngrok for this endpoint. For `endpoints-verbose` mapping, this is a `.internal` URL; for `endpoints` mapping, it is the public URL. |
| `attachedTrafficPolicy`  | `"none"`, `"inline"`, or policy ref name |
| `domainRef`              | Reference to the associated Domain CR    |

## Conditions

| Type               | Description                                      |
|--------------------|--------------------------------------------------|
| `EndpointCreated`  | Whether the ngrok agent endpoint was created      |
| `TrafficPolicy`    | Whether the traffic policy was applied            |
| `DomainReady`      | Whether the associated Domain is ready            |
| `Ready`            | Aggregates all conditions and domain status       |

## Events

- `Creating` / `Created`
- `Updating` / `Updated`
- `Deleting` / `Deleted`
- Error variants for each operation

## Error Handling

| Error                          | Behavior               |
|--------------------------------|------------------------|
| `ErrInvalidTrafficPolicyConfig`| No requeue             |
| `ErrDomainNotReady`            | Requeue after 10s      |
| Default                        | Via `CtrlResultForErr` |
