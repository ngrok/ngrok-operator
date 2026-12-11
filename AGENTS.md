# AGENTS.md - ngrok Kubernetes Operator

The ngrok-operator is a Kubernetes Operator that reconciles:

- Service resources of `Type=LoadBalancer`
- Ingress resources
- Gateway API resources
- ngrok CRDs

## Quick Facts

- **Module**: `github.com/ngrok/ngrok-operator`
- **Type**: Kubernetes Operator (kubebuilder v4, multigroup)
- **Domain**: `k8s.ngrok.com`
- **Language**: Go

## Entry Points & Modes

- **[main.go](main.go)** → `cmd.Execute()`
- **[cmd/](cmd/)** contains three operational modes:
  - `api-manager.go` - Manages ngrok resources via ngrok API (CRDs → ngrok API)
  - `agent-manager.go` - Runs ngrok agents in-cluster for tunneling
  - `private-endpoint-forwarder-manager.go` - Forwards in-cluster traffic to ngrok private endpoints over private dial

## Directory Map

```
api/<group>/v1alpha1/        # CRD definitions (ingress, ngrok, bindings)
internal/controller/<group>/ # Reconcilers organized by API group
internal/controller/base_controller.go  # Common CRUD/finalizers/status helpers
internal/ngrokapi/           # ngrok API client wrappers
internal/ir/                 # Intermediate representation (K8s → ngrok API)
internal/store/              # State management and caching
pkg/managerdriver/           # Manager driver implementations
pkg/bindingsdriver/          # Port listener driver used by the private-endpoint forwarder
cmd/                         # CLI and manager entry points
config/                      # Kustomize manifests (CRDs, RBAC, etc.)
helm/ngrok-operator/         # Helm chart
```

## Resource → Controller Map

| API Group | Resources | Controller Location |
|-----------|-----------|---------------------|
| **ingress.k8s.ngrok.com/v1alpha1** | IPPolicy (deprecated; reconciled with its `ngrok.com/v1` twin), Domain (deprecated; not reconciled since 1.0; CRD removed in 1.1) | [internal/controller/ngrok/](internal/controller/ngrok/) |
| **ingress.k8s.ngrok.com/v1alpha1** | Ingress (networking.k8s.io/v1) | [internal/controller/ingress/](internal/controller/ingress/) |
| **ngrok.k8s.ngrok.com/v1alpha1** | KubernetesOperator | [internal/controller/ngrok/](internal/controller/ngrok/) |
| **ngrok.com/v1** | TrafficPolicy, Domain, IPPolicy, KubernetesOperator, CloudEndpoint (CloudEndpoint with its deprecated `ngrok.k8s.ngrok.com/v1alpha1` twin) | [internal/controller/ngrok/](internal/controller/ngrok/) |
| **ngrok.com/v1** | AgentEndpoint (with its deprecated `ngrok.k8s.ngrok.com/v1alpha1` twin) | [internal/controller/agent/](internal/controller/agent/) |
| **ngrok.com/v1** | PrivateEndpoint | [internal/controller/privateendpoints/](internal/controller/privateendpoints/) |
| **bindings.k8s.ngrok.com/v1alpha1** | BoundEndpoint (inert since 1.0, CRD deleted in 1.1, touched only by the finalizer sweeper) | [internal/legacy/](internal/legacy/) |
| **gateway.networking.k8s.io/v1** | Gateway, GatewayClass, HTTPRoute, TLSRoute, TCPRoute | [internal/controller/gateway/](internal/controller/gateway/) |
| **core/v1** | Service | [internal/controller/service/](internal/controller/service/) |

## Core Patterns

- **BaseController** ([internal/controller/base_controller.go](internal/controller/base_controller.go)) - Common CRUD operations, finalizer management, status updates
- **IR** ([internal/ir/](internal/ir/)) - Translates Kubernetes resources to ngrok API concepts
- **Store** ([internal/store/](internal/store/)) - State and caching across reconcilers
- **Drivers** ([pkg/managerdriver/](pkg/managerdriver/), [pkg/bindingsdriver/](pkg/bindingsdriver/)) - Abstracts operational modes

## Development Environment

Use the Nix devShell for a consistent development environment:

```bash
nix develop                 # Enter devShell with all tools (recommended)
```

Users with [direnv](https://direnv.net/) configured will automatically enter the devShell via `.envrc`.

Run `make preflight` to verify your environment is configured correctly.

## Development Workflow

```bash
make help                   # List all available targets
make preflight              # Verify environment (Go version, controller-gen)
make generate               # Generate DeepCopy methods
make manifests              # Generate CRDs, RBAC, webhooks
make build                  # Build binaries
make test                   # Run unit and envtest tests
make e2e-tests              # Run E2E tests
make run                    # Run locally (uses kubeconfig)
make deploy                 # Deploy to cluster
make undeploy               # Remove from cluster
```

## Configuration

- **Credentials**: `helm install` requires `ngrok.credentials.accessToken` (a single ngrok access token)
- **Feature Flags**: `ngrok.features.gateway.enabled=true` enables Gateway API support

## Rules

- Always register new APIs with `AddToScheme` in manager setup
- Do NOT add RBAC markers (`// +kubebuilder:rbac:...`). RBAC permissions for each running component and service account are managed in helm RBAC files (templates/<component>/role.yaml)
- Use status subresource (`r.Status().Update()`) for status-only updates
- Manage finalizers on resource deletion to clean up external resources
- Requeue on transient ngrok API errors (return `ctrl.Result{Requeue: true}`)
- Prefer `BaseController` helpers over raw client operations
- Pick the test layer deliberately:
  - **envtest** (the Ginkgo suites in `internal/controller/*/`) for controller
    behavior. This is the default.
  - **chainsaw** (`tests/chainsaw*`) only when the test needs the real ngrok
    API or a real cluster.
  - **Plain unit tests** only for libraries and pure functions with real
    branching.

  Don't call `Reconcile` or other reconciler methods against a fake client:
  that rebuilds envtest by hand. If envtest can't reach a branch (a Forbidden
  or NoMatch error, say), move that decision into a pure function and
  table-test it.
- App config settings are defined once in `internal/flags` (flag, env var,
  default, help), named after their values path (`ngrok.features.gateway.enabled` is
  `NGROK_OPERATOR__FEATURES__GATEWAY__ENABLED` and `--features-gateway-enabled`).
  Commands bind them with `flags.X(fs, &opts.x)`. A new setting also
  needs an empty key in the chart's `values.yaml` and a line in
  `helm/ngrok-operator/files/operator-env.yaml`; tests fail if they disagree.
  See [specs/configuration.md](specs/configuration.md).
- The Go version lives only in `flake.nix`. The `Dockerfile` has no builder
  stage: binaries are cross-compiled on the host by `scripts/build.sh` into
  `bin/ngrok-operator-<os>-<arch>` and `COPY`d into distroless. Don't reintroduce
  a `golang:` base image — that is what created the version drift this replaced.
