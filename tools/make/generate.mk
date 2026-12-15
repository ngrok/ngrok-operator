##@ Generated Code/Files

.PHONY: generate
generate: generate-mocks ## Generate code containing DeepCopy, DeepCopyInto, and DeepCopyObject method implementations.
	controller-gen object:headerFile="hack/boilerplate.go.txt" paths="$(CONTROLLER_GEN_PATHS)"

.PHONY: generate-mocks
generate-mocks:
	go generate ./...

.PHONY: manifests
manifests: ## Generate WebhookConfiguration and CustomResourceDefinition objects.
	controller-gen crd webhook paths="$(CONTROLLER_GEN_PATHS)" \
		output:crd:artifacts:config=$(CRD_TEMPLATES_DIR)
	@# YAML comments keep the raw CRDs readable by envtest and kubectl as well as Helm.
	@for file in $(CRD_TEMPLATES_DIR)/ngrok.k8s.ngrok.com_*.yaml $(CRD_TEMPLATES_DIR)/ingress.k8s.ngrok.com_*.yaml; do \
		{ printf '%s\n' '# {{ if .Values.legacy.install }}'; cat "$$file"; printf '%s\n' '# {{ end }}'; } > "$$file.tmp"; \
		mv "$$file.tmp" "$$file"; \
	done


.PHONY: manifest-bundle
manifest-bundle: _helm_setup ## Generates the manifest-bundle at the root of the repo.
	helm template ngrok-operator $(HELM_CHART_DIR) \
		--namespace $(KUBE_NAMESPACE) \
		--set ngrok.credentials.secret.name="ngrok-operator-credentials" > manifest-bundle.yaml

.PHONY: helm-update-snapshots
helm-update-snapshots: _helm_setup ## Update helm unittest snapshots
	$(MAKE) -C $(HELM_CHART_DIR) update-snapshots


helm-update-snapshots-no-deps: ## Update helm unittest snapshots without rebuilding dependencies
	$(MAKE) -C $(HELM_CHART_DIR) update-snapshots
