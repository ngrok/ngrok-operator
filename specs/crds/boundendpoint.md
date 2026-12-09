# BoundEndpoint

| Property    | Value                       |
|-------------|-----------------------------|
| Group       | `bindings.k8s.ngrok.com`    |
| Version     | `v1alpha1`                  |
| Kind        | `BoundEndpoint`             |
| Scope       | Namespaced                  |

The Kubernetes bindings feature was removed in 1.0. The BoundEndpoint CRD still ships in 1.0 but is inert. Nothing reconciles it, and the operator no longer creates BoundEndpoints or their Services.

The legacy finalizer sweeper strips ngrok finalizers from BoundEndpoints in the release namespace, so leftover objects can be deleted. The CRD and its editor and viewer ClusterRoles are deleted in 1.1 with the other legacy CRDs.

Private endpoints replace bindings. See [features/private-endpoints.md](../features/private-endpoints.md).
