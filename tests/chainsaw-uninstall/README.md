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

Each invocation is one worker: it builds the image once, creates its own kind
cluster and kubeconfig, and runs its scenarios in order. Scenarios can't share a
cluster concurrently because they install and remove cluster-scoped CRDs, and
the multi-operator tests must prove that B survives A's uninstall. CI runs the
scenarios as three shards, one worker per runner (see the `e2e-uninstall-tests`
matrix in [ci.yaml](../../.github/workflows/ci.yaml)).

Each worker generates a `ci-<16 hex digits>` identity (`E2E_RUN_ID`) and renders a
private copy of these fixtures with [e2e-render.sh](../../scripts/e2e-render.sh),
which puts the identity in every URL, hostname, namespace and shell assertion.
Endpoint assertions and deletes only see endpoints carrying that identity, and
API errors fail the test rather than count as absence. `go test ./scripts`
fails if a rendered fixture contains an `*.internal`, `*.ngrok.app` or
`kubernetes://` name without the identity, so a new fixture can't reuse a name
another run holds.

On exit the worker records the remote IDs in its cluster, runs `helm uninstall`,
stops any surviving operator, deletes the recorded IDs, and then sweeps
everything else named for its identity (`ngrok-api-helper.sh sweep`). It deletes
its cluster only when cleanup succeeds; the work directory under `$RUNNER_TEMP`
(or `$TMPDIR`) keeps the reports and `remote-paths.txt`.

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
# List only this worker's endpoints (use its E2E_RUN_ID from E2E_WORKER)
E2E_RUN_ID=ci-0123456789abcdef ./tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh endpoint list

# Set KUBECONFIG to the worker's printed private kubeconfig path first.
# Check what the operator created in that cluster
kubectl get cloudendpoints.ngrok.com,agentendpoints.ngrok.com -A

# Verify finalizers
kubectl get ingress,cloudendpoints.ngrok.com,agentendpoints.ngrok.com -A \
  -o jsonpath='{range .items[*]}{.kind}/{.metadata.name}: {.metadata.finalizers}{"\n"}{end}'
```
