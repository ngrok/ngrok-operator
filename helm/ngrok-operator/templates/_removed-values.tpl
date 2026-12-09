{{/*
Fail the render when values for a feature removed in 1.0 are present, so a
values file carried over from 0.25 says what happened instead of failing schema
validation. close-schema.jq keeps these keys in the schema for this check.
*/}}
{{- define "ngrok-operator.validateRemovedValues" -}}
{{- $found := list -}}
{{- if hasKey .Values.ngrok.features "bindings" }}{{ $found = append $found "  ngrok.features.bindings" }}{{ end -}}
{{- if hasKey .Values.components "bindingsForwarder" }}{{ $found = append $found "  components.bindingsForwarder" }}{{ end -}}
{{- if $found -}}
{{- fail (printf "\n\nKubernetes bindings was removed in 1.0. Delete these Helm values:\n\n%s\n\nSee the 1.0 upgrade guide for moving to private endpoints and cleaning up the projected Services." (join "\n" $found)) -}}
{{- end -}}
{{- end -}}
