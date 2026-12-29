# Namespace Watching

## Overview

The operator can be scoped to watch specific namespaces instead of the entire cluster. This is useful for multi-tenant clusters or installations where the operator should only manage resources in certain namespaces.

## Configuration

| Component     | Flag                                  | Helm Value                         | Default |
|---------------|---------------------------------------|------------------------------------|---------|
| api-manager   | `--features-ingress-watch-namespace`  | `ngrok.features.ingress.watchNamespace`  | `""`    |
| agent-manager | `--features-ingress-watch-namespace`  | `ngrok.features.ingress.watchNamespace`  | `""`    |

An empty value means "watch all namespaces" (cluster-wide).

The agent-manager's `--watch-namespace` may be repeated to watch the union of
several namespaces. An empty value widens the scope, so it takes precedence: if
any occurrence is empty, the agent watches all namespaces regardless of the
other values. The chart uses this so that Compute remote access, which needs the
dedicated replica namespace, can run alongside Ingress support without either
feature losing visibility — see
[compute-remote-kubernetes-api.md](compute-remote-kubernetes-api.md).

## Behavior

When a watch namespace is set:

- The controller-runtime cache is restricted to the specified namespace via `cache.Options.DefaultNamespaces`.
- Only resources in that namespace are visible to the controllers.
- Resources in other namespaces are not watched or reconciled.

## Affected Controllers

| Controller                | Respects Watch Namespace |
|---------------------------|--------------------------|
| Ingress                   | Yes                      |
| Gateway API (all)         | Yes                      |
| Service LoadBalancer       | Yes                      |
| AgentEndpoint (agent)     | Yes                      |
| KubernetesOperator        | No (always watches only its own CR) |

## Caveats

`ngrok.features.ingress.watchNamespace` may differ from the operator's release namespace. The api-manager and agent-manager pin the KubernetesOperator CR to the release namespace in their caches (`cache.Options.ByObject`), and its RBAC is a release-namespace Role. See [rbac/README.md](../rbac/README.md). The multi-namespace e2e tests only cover `watchNamespace` equal to the release namespace.
