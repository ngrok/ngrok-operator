# Aggregation Roles

## Overview

The operator creates editor and viewer ClusterRoles for each CRD, for cluster admins to bind to users. They do not aggregate into the Kubernetes built-in `admin`, `edit`, and `view` ClusterRoles: Kubernetes aggregates by label, and the roles carry only the chart's standard labels.

## Editor Roles

Editor roles grant full management access to the CRD resources.

| ClusterRole Name                         | Resources                |
|------------------------------------------|--------------------------|
| `boundendpoint-editor-role`              | `boundendpoints`, `boundendpoints/status` |
| `cloudendpoint-editor-role`              | `cloudendpoints`, `cloudendpoints/status` |
| `domain-editor-role`                     | `domains`, `domains/status` |
| `agentendpoint-editor-role`              | `agentendpoints`, `agentendpoints/status` |
| `ippolicy-editor-role`                   | `ippolicies`, `ippolicies/status` |
| `kubernetesoperator-editor-role`         | `kubernetesoperators`, `kubernetesoperators/status` |
| `privateendpoint-editor-role`            | `privateendpoints`, `privateendpoints/status` |
| `trafficpolicy-editor-role`         | `trafficpolicies`, `trafficpolicies/status` |

**Verbs:** create, delete, get, list, patch, update, watch

## Viewer Roles

Viewer roles grant read-only access to the CRD resources.

| ClusterRole Name                         | Resources                |
|------------------------------------------|--------------------------|
| `boundendpoint-viewer-role`              | `boundendpoints`, `boundendpoints/status` |
| `cloudendpoint-viewer-role`              | `cloudendpoints`, `cloudendpoints/status` |
| `domain-viewer-role`                     | `domains`, `domains/status` |
| `agentendpoint-viewer-role`              | `agentendpoints`, `agentendpoints/status` |
| `ippolicy-viewer-role`                   | `ippolicies`, `ippolicies/status` |
| `kubernetesoperator-viewer-role`         | `kubernetesoperators`, `kubernetesoperators/status` |
| `privateendpoint-viewer-role`            | `privateendpoints`, `privateendpoints/status` |
| `trafficpolicy-viewer-role`         | `trafficpolicies`, `trafficpolicies/status` |

**Verbs:** get, list, watch

## Custom Annotations

The `crdAccessRoles.annotations` Helm value adds annotations to all of these ClusterRoles. Annotations do not affect RBAC aggregation, which selects ClusterRoles by label.
