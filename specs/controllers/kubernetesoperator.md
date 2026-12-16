# KubernetesOperator Controller

## Summary

The KubernetesOperator controller manages the operator's registration with the ngrok API. It reconciles a single `KubernetesOperator` CR per operator deployment, handling feature configuration and the drain workflow on deletion.

## Watches

| Resource              | Relation   | Predicate                                    |
|-----------------------|------------|----------------------------------------------|
| `KubernetesOperator`  | Primary    | Name+namespace predicate (only its own CR) + AnnotationChanged or GenerationChanged |

The controller only reconciles the specific KubernetesOperator CR matching the operator's Helm release name and namespace.

## Reconciliation Flow

1. Find or create the KubernetesOperator remote resource in the ngrok API.
2. Update the remote resource with feature configuration (`enabledFeatures`, `deployment`).
3. Call `ReconcileStatus()`.

## Delete Flow

Deletion of the KubernetesOperator CR triggers the drain orchestration workflow:

1. Set the `Draining` condition to `True` (reason `DrainInProgress`) and `Ready` to `False` (reason `Draining`).
2. Set in-memory drain flag for fast propagation.
3. Run `Drainer.DrainAll()` to process all managed resources.
4. Update `status.drain` with progress and errors; on completion set `Draining` to `False` (reason `DrainCompleted`).
5. Remove finalizer on completion.

See [features/draining.md](../features/draining.md) for full details.

## Created Resources

- KubernetesOperator remote resource (via ngrok API)

## Status

| Field                      | Description                                         |
|----------------------------|-----------------------------------------------------|
| `id`                       | ngrok API resource ID                               |
| `uri`                      | ngrok API resource URI                              |
| `conditions`               | `Ready`, `Registered`, `Draining` (during deletion) |
| `enabledFeatures`          | Enabled features reported by the ngrok API          |
| `drain`                    | Structured drain progress (`drainedResources`, `totalResources`, `errors`) |

See [crds/kubernetesoperator.md](../crds/kubernetesoperator.md) for condition semantics.

## Cluster Identity and Deduplication

The controller stores the UID of the operator's release namespace in the ngrok API resource metadata under the key `namespace.uid`. On each reconcile, it compares the stored UID with the current namespace UID:

- **Match**: The remote resource belongs to this cluster — proceed with updates.
- **Mismatch**: The remote resource was created by a different cluster (e.g., a local dev cluster reusing the same Helm release name after the remote resource was not cleaned up). The controller creates a new ngrok API resource rather than overwriting the existing one.

This prevents different clusters with identical release names from clobbering each other's ngrok API registrations. The tradeoff is that ephemeral clusters (local dev, CI) that are deleted without running `helm uninstall` leak orphaned resources in the ngrok API.

## Notes

- Only one KubernetesOperator CR should exist per operator deployment.
- The namespace+name predicate ensures each operator instance only manages its own CR.
- See [features/multi-install.md](../features/multi-install.md) for multi-operator deployments.
