{{- /* A .tpl extension keeps this Helm-only check out of raw CRD readers. */}}
{{- if not .Values.legacy.install }}
{{- /* Never let Helm's CRD deletion race an operator still managing legacy objects. */}}
{{- range $kind, $resource := dict
      "AgentEndpoint" "agentendpoints.ngrok.k8s.ngrok.com"
      "CloudEndpoint" "cloudendpoints.ngrok.k8s.ngrok.com"
      "KubernetesOperator" "kubernetesoperators.ngrok.k8s.ngrok.com"
      "NgrokTrafficPolicy" "ngroktrafficpolicies.ngrok.k8s.ngrok.com"
      "Domain" "domains.ingress.k8s.ngrok.com"
      "IPPolicy" "ippolicies.ingress.k8s.ngrok.com" }}
{{- $crd := lookup "apiextensions.k8s.io/v1" "CustomResourceDefinition" "" $resource }}
{{- if $crd }}
{{- $apiVersion := printf "%s/v1alpha1" $crd.spec.group }}
{{- range (lookup $apiVersion $kind "" "").items }}
{{- $object := . }}
{{- range .metadata.finalizers }}
{{- if or (eq . "ngrok.com/finalizer") (eq . "k8s.ngrok.com/finalizer") }}
{{- fail (printf "Cannot remove legacy CRDs: %s %s/%s still has %s. First upgrade every operator to 1.0 with legacy.install=true, migrate objects on 0.25 before that upgrade, and wait for legacy finalizers to clear. Then set legacy.install=false (ngrok-crds.legacy.install in the operator chart)." $kind $object.metadata.namespace $object.metadata.name .) }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
{{- end }}
