HELM ?= helm

.PHONY: setup

setup: ## Package the local ngrok-crds dependency into charts/; needs no network
	helm dependency build --skip-refresh .

.PHONY: lint
lint: ## Lint the helm chart
	helm lint .

.PHONY: template
template: ## Render the helm chart
	helm template ngrok-operator . --debug

.PHONY: test
test: ## Run helm unittest plugin
	helm unittest -f 'tests/**/*_test.yaml' .

.PHONY: update-snapshots
update-snapshots: ## Update helm unittest snapshots
	helm unittest -f 'tests/**/*_test.yaml' --update-snapshot .

.PHONY: update-readme
update-readme: ## Updates the README.md file with the chart values
	readme-generator --values "values.yaml" --readme "README.md" --schema "values.schema.json"
	$(MAKE) close-schema

.PHONY: close-schema
close-schema: ## Closes the generated schema, so unknown values keys are an error
	jq --indent 4 --rawfile values values.yaml -f close-schema.jq values.schema.json > values.schema.json.tmp
	mv values.schema.json.tmp values.schema.json
