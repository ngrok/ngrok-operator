# Uninstall E2E Tests

End-to-end tests for `helm uninstall` drain behavior.

See [CI and the merge queue](../../docs/developer-guide/ci.md) for how CI runs
these scenarios and keeps concurrent runs apart.

## Key Concept: Endpoint Types

| Type | Persists in ngrok API? | Notes |
|------|------------------------|-------|
| **CloudEndpoint** | ✅ Yes | Retained with `Retain` policy |
| **AgentEndpoint** | ❌ No | Session-based; dies when agent stops |

This distinction drives all test assertions.

### Mapping Strategy: endpoints-verbose

All Ingress and Gateway fixtures use the `ngrok.com/mapping-strategy: "endpoints-verbose"` annotation.
This ensures **both** a CloudEndpoint (public URL) and an internal AgentEndpoint are created:

- **CloudEndpoint**: e.g., `https://uninstall-test-ingress.internal` - respects Retain/Delete policy
- **Internal AgentEndpoint**: e.g., `https://abc12-svc-ns-80.internal` - always ephemeral

This provides consistent, predictable test behavior regardless of route complexity.

## Running Tests

```bash
# Run one scenario, or several in order
make e2e-uninstall SCENARIO=delete-policy-bundled-crds
make e2e-uninstall SCENARIO="multi-ns-delete-policy delete-policy-bundled-crds"

# Run with debug mode
make e2e-uninstall SCENARIO=delete-policy-bundled-crds DEBUG=1

# Run every scenario in order
make e2e-uninstall-all
```

[e2e-uninstall.sh](../../scripts/e2e-uninstall.sh) builds the image once, creates
a new kind cluster, and runs the scenarios in order. Scenarios can't share a
cluster concurrently because they install and remove cluster-scoped CRDs, and
the multi-operator tests must prove that B survives A's uninstall. On exit it
deletes the cluster and sweeps the run's ngrok resources. CI runs the scenarios
as three shards, one per runner (see the `e2e-uninstall-tests` matrix in
[ci.yaml](../../.github/workflows/ci.yaml)).

Every URL and hostname in these fixtures includes the run ID (`E2E_RUN_ID`,
bound as `$run`), so concurrent runs never share a name in the ngrok account.
Write new ones the same way, such as
`url: (join('', ['https://', $run, '.uninstall-test-my-ep.internal']))`;
`go test ./scripts` fails on a hostname written as a plain string. Endpoint
assertions only see endpoints carrying the run ID, so a pattern such as
`uninstall-test-cloud-ep.internal` never matches another run's endpoint.

## Test Scenarios

### Single Operator

| Scenario | Policy | CRDs | ngrok API After Uninstall |
|----------|--------|------|---------------------------|
| `delete-policy-bundled-crds` | Delete | Bundled | Empty |
| `retain-policy-bundled-crds` | Retain | Bundled | CloudEndpoints only |
| `delete-policy-separate-crds` | Delete | Separate | Empty |
| `retain-policy-separate-crds` | Retain | Separate | CloudEndpoints only |

### Multi-Operator

All use separate CRDs and namespace scoping (`watchNamespace`).

| Scenario | Policy | Description |
|----------|--------|-------------|
| `multi-ns-delete-policy` | Delete | Operator-a uninstalled; operator-b unaffected |
| `multi-ns-retain-policy` | Retain | Same |
| `multi-ingressclass-delete-policy` | Delete | Same + different ingress classes |
| `multi-ingressclass-retain-policy` | Retain | Same |

### Upgrade

| Scenario | What it checks |
|----------|----------------|
| `upgrade-legacy-finalizers` | Upgrading the published 0.25.0 chart to this build removes the ngrok finalizers from every legacy `v1alpha1` object, keeps their remote IDs, and lets the legacy CRDs be deleted without deleting any ngrok resource (K8SOP-365). Reserves two domains under `CHAINSAW_NGROK_DOMAIN_SUFFIX`. Delete it with `internal/legacy` in 1.1. |

## Directory Structure

```
tests/chainsaw-uninstall/
├── _fixtures/                        # Shared test resources
│   ├── cloudendpoint.yaml            # → CloudEndpoint (retained)
│   ├── agentendpoint.yaml            # → AgentEndpoint (never retained)
│   ├── ingress.yaml                  # → CloudEndpoint + internal AgentEndpoint (endpoints-verbose)
│   ├── gateway.yaml + httproute.yaml # → CloudEndpoint + internal AgentEndpoint (endpoints-verbose)
│   ├── ngrok-api-helper.sh           # API assertions
│   └── cleanup-cluster.sh            # Pre-test cleanup
│
├── delete-policy-bundled-crds/
├── retain-policy-bundled-crds/
├── ...
```

## Prerequisites

- `NGROK_ACCESS_TOKEN` environment variable
- An account that can reserve the generated `*.ngrok.app` domains
- Docker available; the runner creates its own kind clusters
- The repository's Nix development tools

## Debugging

```bash
# Pause at a failure, with the cluster still up
make e2e-uninstall SCENARIO=delete-policy-bundled-crds DEBUG=1

# List a run's endpoints (its ID is in every endpoint URL)
E2E_RUN_ID=ci-0123456789abcdef ./tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh endpoint list

# Check what the operator created in the cluster
kubectl get cloudendpoints.ngrok.com,agentendpoints.ngrok.com -A

# Verify finalizers
kubectl get ingress,cloudendpoints.ngrok.com,agentendpoints.ngrok.com -A \
  -o jsonpath='{range .items[*]}{.kind}/{.metadata.name}: {.metadata.finalizers}{"\n"}{end}'
```
