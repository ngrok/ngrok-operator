# IPPolicy Controller

## Summary

The IPPolicy controller reconciles `IPPolicy` resources by creating and managing IP policies and their rules in the ngrok API.

It reconciles only the `ngrok.com/v1` `IPPolicy`. See [Legacy IPPolicies](#legacy-ippolicies).

## Watches

| Resource   | Relation | Predicate                              |
|------------|----------|----------------------------------------|
| `IPPolicy` (`ngrok.com/v1`) | Primary  | AnnotationChanged or GenerationChanged |

## Reconciliation Flow

1. Add finalizer.
2. Create or update the IP Policy remote resource via `IPPoliciesClient`.
3. Reconcile IP Policy Rules via `IPPolicyRulesClient`:
   - Create new rules
   - Update existing rules
   - Delete rules that are no longer in the spec
4. Update status with ID, rule statuses, and conditions.
5. Call `ReconcileStatus()`.

## Created Resources

- IP Policy (via ngrok API)
- IP Policy Rules (via ngrok API)

## Status

| Field    | Description                              |
|----------|------------------------------------------|
| `id`     | ngrok IP policy ID                       |
| `rules`  | Status of each rule (id, cidr, action)   |

## Conditions

| Type                      | Description                               |
|---------------------------|-------------------------------------------|
| `IPPolicyCreated`         | Whether the ngrok IP policy was created   |
| `IPPolicyRulesConfigured` | Whether all rules were configured         |
| `Ready`                   | Overall readiness                         |

## Legacy IPPolicies

<!-- LEGACY-ippolicy-kind: delete this section in 1.1. -->

From 1.0, the operator no longer reconciles `ingress.k8s.ngrok.com/v1alpha1`
IPPolicies: it neither updates nor deletes their ngrok IP policies. The legacy
finalizer sweeper (`internal/legacy`) removes the operator's finalizer from
them so they can be deleted. There is no adoption: a v1 IPPolicy that has no
ID yet creates a new ngrok IP policy, so users migrate on 0.25, where the v1
object takes over the legacy object's ID. The legacy CRD is still installed in
1.0; 1.1 removes it, together with any legacy IPPolicies still stored under it.
