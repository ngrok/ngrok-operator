{{/* vim: set filetype=mustache: */}}
{{/*
Expand the name of the chart.
*/}}
{{- define "ngrok-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ngrok-operator.computeGatewayName" -}}
{{- printf "%s-gateway" (include "ngrok-operator.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "ngrok-operator.computeReplicaNamespace" -}}
{{- $defaultName := printf "%s-compute" (.Release.Namespace | trunc 55 | trimSuffix "-") -}}
{{- default $defaultName .Values.ngrok.features.compute.replicaNamespace -}}
{{- end -}}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "ngrok-operator.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
*/}}
{{- define "ngrok-operator.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Create a default name for the credentials secret name using the helm release
*/}}
{{- define "ngrok-operator.credentialsSecretName" -}}
{{- if .Values.ngrok.credentials.secret.name -}}
{{- .Values.ngrok.credentials.secret.name -}}
{{- else -}}
{{- printf "%s-credentials" (include "ngrok-operator.fullname" .) -}}
{{- end -}}
{{- end -}}

{{/*
The secret key a component reads its access token from.

Each component reads its own key, so each can be given a token scoped to
only the permissions it needs. The key holds the component's own token
when one is set, and the shared ngrok.credentials.accessToken otherwise.

Note that both deployments annotate the same checksum over the whole rendered
secret, so changing any token restarts every component that holds one.

Usage: include "ngrok-operator.accessTokenSecretKey" "agent"
*/}}
{{- define "ngrok-operator.accessTokenSecretKey" -}}
{{- if eq . "agent" -}}
AGENT_ACCESS_TOKEN
{{- else if eq . "apiManager" -}}
API_MANAGER_ACCESS_TOKEN
{{- else if eq . "privateEndpointForwarder" -}}
PRIVATE_ENDPOINTS_ACCESS_TOKEN
{{- else -}}
{{- fail (printf "unknown component %q for accessTokenSecretKey" .) -}}
{{- end -}}
{{- end -}}

{{/*
The access token a component actually uses: its own override, else the shared one.

Usage: include "ngrok-operator.accessTokenFor" (dict "root" $ "component" "agent")
*/}}
{{- define "ngrok-operator.accessTokenFor" -}}
{{- $credentials := .root.Values.ngrok.credentials -}}
{{- /* credentials.<component>.accessToken, or empty when the component has no section. */ -}}
{{- $override := (get $credentials .component | default dict).accessToken -}}
{{- $override | default $credentials.accessToken -}}
{{- end -}}

{{/*
Common labels
*/}}
{{- define "ngrok-operator.labels" -}}
helm.sh/chart: {{ include "ngrok-operator.chart" . }}
{{ include "ngrok-operator.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/part-of: {{ template "ngrok-operator.name" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- if .Values.commonLabels}}
{{ toYaml .Values.commonLabels }}
{{- end }}
{{- end -}}

{{/*
Selector labels
*/}}
{{- define "ngrok-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ngrok-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{/*
Create the name of the controller service account to use
*/}}
{{- define "ngrok-operator.serviceAccountName" -}}
{{- if .Values.components.apiManager.serviceAccount.create -}}
    {{ default (include "ngrok-operator.fullname" .) .Values.components.apiManager.serviceAccount.name }}
{{- else -}}
    {{ default "default" .Values.components.apiManager.serviceAccount.name }}
{{- end -}}
{{- end -}}

{{/*
Create the name of the agent service account to use
*/}}
{{- define "ngrok-operator.agent.serviceAccountName" -}}
{{- if .Values.components.agent.serviceAccount.create -}}
    {{ default (printf "%s-agent" (include "ngrok-operator.fullname" .)) .Values.components.agent.serviceAccount.name }}
{{- else -}}
    {{ default "default" .Values.components.agent.serviceAccount.name }}
{{- end -}}
{{- end -}}

{{/*
Create the name of the private endpoint forwarder service account to use
*/}}
{{- define "ngrok-operator.privateEndpoints.forwarder.serviceAccountName" -}}
{{- if .Values.components.privateEndpointForwarder.serviceAccount.create -}}
    {{ default (printf "%s-private-endpoint-forwarder" (include "ngrok-operator.fullname" .)) .Values.components.privateEndpointForwarder.serviceAccount.name }}
{{- else -}}
    {{ default "default" .Values.components.privateEndpointForwarder.serviceAccount.name }}
{{- end -}}
{{- end -}}

{{/*
Return the ngrok operator image name
*/}}
{{- define "ngrok-operator.image" -}}
{{- $registryName := .Values.image.registry -}}
{{- $repositoryName := .Values.image.repository -}}
{{- $tag := .Values.image.tag | default .Chart.AppVersion | toString -}}
{{- printf "%s/%s:%s" $registryName $repositoryName $tag -}}
{{- end -}}

{{/*
Whether RBAC should use namespace-scoped Roles instead of ClusterRoles.
True when features.ingress.watchNamespace is set.
*/}}
{{- define "ngrok-operator.isNamespaced" -}}
{{- if .Values.ngrok.features.ingress.watchNamespace -}}
true
{{- end -}}
{{- end -}}

{{/*
The namespace to watch.
*/}}
{{- define "ngrok-operator.watchNamespace" -}}
{{- .Values.ngrok.features.ingress.watchNamespace -}}
{{- end -}}

{{/*
A component's pod settings: `components.common` with the component's own keys
on top. A key the component sets wins even when empty, so it can clear a common
value; a non-empty map merges with the common one, the component winning per
key. A key the component leaves unset inherits the common value.

Takes the root context for .Values and the component's key under
`components`, since an include passes only one argument.

Usage: fromYaml (include "ngrok-operator.componentValues" (dict "context" $ "component" "agent"))
*/}}
{{- define "ngrok-operator.componentValues" -}}
{{- /* deepCopy both, so the merge leaves .Values untouched. log is operator config, not a pod setting. */ -}}
{{- $values := deepCopy .context.Values.components.common -}}
{{- $component := deepCopy (omit (index .context.Values.components .component) "log") -}}
{{- range $key, $val := $component -}}
{{- $common := get $values $key -}}
{{- if and (kindIs "map" $val) $val (kindIs "map" $common) -}}
{{- $_ := set $values $key (mergeOverwrite $common $val) -}}
{{- else -}}
{{- $_ := set $values $key $val -}}
{{- end -}}
{{- end -}}
{{- $values | toYaml -}}
{{- end -}}

{{/*
A component's pod affinity or anti-affinity for a `soft` or `hard` preset, or
nothing for any other value: a term that matches the component's own pods
on the same node.

Usage: include "ngrok-operator.affinities.pods" (dict "type" "soft" "component" "agent" "context" $)
*/}}
{{- define "ngrok-operator.affinities.pods" -}}
{{- $matchLabels := dict "app.kubernetes.io/name" (include "ngrok-operator.name" .context) "app.kubernetes.io/instance" .context.Release.Name -}}
{{- if eq .type "soft" -}}
preferredDuringSchedulingIgnoredDuringExecution:
  - podAffinityTerm:
      labelSelector:
        matchLabels: {{- toYaml $matchLabels | nindent 10 }}
          app.kubernetes.io/component: {{ .component }}
      topologyKey: kubernetes.io/hostname
    weight: 1
{{- else if eq .type "hard" -}}
requiredDuringSchedulingIgnoredDuringExecution:
  - labelSelector:
      matchLabels: {{- toYaml $matchLabels | nindent 8 }}
        app.kubernetes.io/component: {{ .component }}
    topologyKey: kubernetes.io/hostname
{{- end -}}
{{- end -}}

{{/*
A node affinity for a `soft` or `hard` preset, or nothing for any other
value: nodes whose label `key` has one of `values`.

Usage: include "ngrok-operator.affinities.nodes" (dict "type" "hard" "key" "kubernetes.io/arch" "values" (list "amd64"))
*/}}
{{- define "ngrok-operator.affinities.nodes" -}}
{{- if eq .type "soft" -}}
preferredDuringSchedulingIgnoredDuringExecution:
  - preference:
      matchExpressions:
        - key: {{ .key }}
          operator: In
          values:
            {{- range .values }}
            - {{ . | quote }}
            {{- end }}
    weight: 1
{{- else if eq .type "hard" -}}
requiredDuringSchedulingIgnoredDuringExecution:
  nodeSelectorTerms:
    - matchExpressions:
        - key: {{ .key }}
          operator: In
          values:
            {{- range .values }}
            - {{ . | quote }}
            {{- end }}
{{- end -}}
{{- end -}}

{{/*
The operator configuration for one component: the `ngrok` values, with
`components.<component>.log` overriding `ngrok.log` per key. An empty component
log value inherits the shared one.
*/}}
{{- define "ngrok-operator.componentConfig" -}}
{{- $component := index .context.Values.components .component -}}
{{- /* values.schema.json rejects these keys first. This is what is left when schema validation is skipped, and it names where they belong. */ -}}
{{- range $key := list "ngrok" "features" -}}
{{- if hasKey $component $key -}}
{{- fail (printf "components.%s.%s is not supported: ngrok settings apply to every component. Set them under ngrok instead." $.component $key) -}}
{{- end -}}
{{- end -}}
{{- /* Values only the chart reads: credentials go in a Secret, ingressClass renders the IngressClass, cleanup.enabled and timeout run the hook. */ -}}
{{- $config := omit (deepCopy .context.Values.ngrok) "credentials" -}}
{{- $_ := unset $config.features.ingress "ingressClass" -}}
{{- $_ = set $config.features "cleanup" (omit $config.features.cleanup "enabled" "timeout") -}}
{{- if eq $config.features.compute.mode "remoteAccess" -}}
{{- $_ = set $config.features.compute "replicaNamespace" (include "ngrok-operator.computeReplicaNamespace" .context) -}}
{{- end -}}
{{- if eq $config.features.compute.mode "disabled" -}}
{{- $_ = unset $config.features "compute" -}}
{{- else if eq .component "agent" -}}
{{- $_ = set $config.features "compute" (pick $config.features.compute "mode" "replicaNamespace") -}}
{{- else if ne .component "apiManager" -}}
{{- $_ = unset $config.features "compute" -}}
{{- end -}}
{{- $log := deepCopy ($config.log | default dict) -}}
{{- range $key, $val := ($component.log | default dict) -}}
{{- if not (include "ngrok-operator.isEmpty" $val) -}}
{{- $_ := set $log $key $val -}}
{{- end -}}
{{- end -}}
{{- $_ = set $config "log" $log -}}
{{- $config | toYaml -}}
{{- end -}}

{{/*
The component's operator configuration as container env entries: for each
setting in files/operator-env.yaml (paths under `ngrok`) that holds a value, its
variable. Strings are written as-is, booleans and numbers as text, lists and
maps as JSON. An empty setting is left out so the operator's default applies;
a map or list setting is written whole, so an empty value inside it is kept.

A variable the component's extraEnv sets is left out too, so extraEnv replaces
it rather than adding a second entry with the same name.

Usage: include "ngrok-operator.componentEnv" (dict "context" $ "component" "agent")
*/}}
{{- define "ngrok-operator.componentEnv" -}}
{{- $config := fromYaml (include "ngrok-operator.componentConfig" .) -}}
{{- $extraEnv := (fromYaml (include "ngrok-operator.componentValues" .)).extraEnv | default dict -}}
{{- range $path, $name := .context.Files.Get "files/operator-env.yaml" | fromYaml }}
{{- /* Walk the dotted path ("features.gateway.enabled") into $config. $found turns false at the first missing key: the setting is unset. */ -}}
{{- $value := $config -}}
{{- $found := true -}}
{{- range splitList "." $path -}}
{{- if and $found (kindIs "map" $value) (hasKey $value .) -}}
{{- $value = get $value . -}}
{{- else -}}
{{- $found = false -}}
{{- end -}}
{{- end }}
{{- if and $found (not (include "ngrok-operator.isEmpty" $value)) (not (hasKey $extraEnv $name)) }}
{{- /* ternary picks JSON for lists and maps, plain text for everything else. */}}
- name: {{ $name }}
  value: {{ ternary (toJson $value) (toString $value) (or (kindIs "map" $value) (kindIs "slice" $value)) | quote }}
{{- end }}
{{- end }}
{{- end -}}

{{/*
"true" when a value is an empty string, list or map, or null. Booleans are
never empty, since false is a real value.
*/}}
{{- define "ngrok-operator.isEmpty" -}}
{{- if and (not (kindIs "bool" .)) (empty .) -}}
true
{{- end -}}
{{- end -}}

{{/*
api-manager rules for cluster-scoped Kubernetes resources.
These resources have no namespace and always require a ClusterRole, regardless of watchNamespace.
*/}}
{{- define "ngrok-operator.api-manager.clusterScopedRules" -}}
- apiGroups:
  - ""
  resources:
  - namespaces
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - networking.k8s.io
  resources:
  - ingressclasses
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - gateway.networking.k8s.io
  resources:
  - gatewayclasses
  verbs:
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - gateway.networking.k8s.io
  resources:
  - gatewayclasses/status
  verbs:
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - gateway.networking.k8s.io
  resources:
  - gatewayclasses/finalizers
  verbs:
  - patch
  - update
{{- end -}}

{{- define "ngrok-operator.computeAgentRules" -}}
- apiGroups: ["events.k8s.io"]
  resources: ["events"]
  verbs: ["create", "patch", "update"]
- apiGroups: [""]
  resources: ["secrets"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["ngrok.com"]
  resources: ["domains"]
  verbs: ["create", "delete", "get", "list", "patch", "update", "watch"]
- apiGroups: ["ngrok.com"]
  resources: ["agentendpoints"]
  verbs: ["get", "list", "patch", "update", "watch"]
- apiGroups: ["ngrok.com"]
  resources: ["agentendpoints/finalizers"]
  verbs: ["patch", "update"]
- apiGroups: ["ngrok.com"]
  resources: ["agentendpoints/status"]
  verbs: ["get", "patch", "update"]
- apiGroups: ["ngrok.com"]
  resources: ["trafficpolicies"]
  verbs: ["get", "list", "watch"]
{{- end -}}
