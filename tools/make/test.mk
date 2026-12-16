##@ Testing

# Every name the E2E tests create in the ngrok account includes this ID, so
# concurrent runs don't collide. CI sets it per job (scripts/e2e-env.sh).
ifeq ($(E2E_RUN_ID),)
E2E_RUN_ID := ci-$(shell od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
endif
export E2E_RUN_ID
E2E_NAMESPACE ?= e2e

# Domain suffix used when reserving ngrok domains in chainsaw e2e tests.
# Defaults to ngrok.app; override via CHAINSAW_NGROK_DOMAIN_SUFFIX in .envrc-user to use
# a domain suffix your ngrok account owns, avoiding conflicts with CI or other developers.
ifneq ($(CODESPACE_NAME),)
CHAINSAW_NGROK_DOMAIN_SUFFIX ?= -$(CODESPACE_NAME).ngrok.app
else
CHAINSAW_NGROK_DOMAIN_SUFFIX ?= .ngrok.app
endif
# Same suffix with dots replaced by dashes — used as the Domain CRD name component.
CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES := $(shell echo "$(CHAINSAW_NGROK_DOMAIN_SUFFIX)" | tr '.' '-')

.PHONY: test
test: manifests generate fmt vet _helm_setup ## Run tests. The chart tests in cmd/ render the chart, so its dependencies are set up first.
	setup-envtest use $$ENVTEST_K8S_VERSION
	go test $(if $(PACKAGE),$(PACKAGE),./...) -coverprofile cover.out -timeout 300s

.PHONY: test-coverage
test-coverage: test ## Run tests and open coverage report. Usage: make test-coverage PACKAGE=./internal/domain
	rm -rf coverage
	@mkdir -p coverage
	@if [ -n "$(PACKAGE)" ]; then \
		echo "Filtering coverage for package: $(PACKAGE)"; \
		go tool cover -html=cover.out -o coverage/index.html; \
		echo "Coverage report opened for package $(PACKAGE): coverage/index.html"; \
	else \
		go tool cover -html=cover.out -o coverage/index.html; \
		echo "Coverage report opened: coverage/index.html"; \
	fi
	open coverage/index.html

.PHONY: validate
validate: build test lint manifests helm-update-snapshots ## Validate the codebase before a PR


.PHONY: e2e-tests
e2e-tests: ## Run e2e tests
	CHAINSAW_NGROK_DOMAIN_SUFFIX=$(CHAINSAW_NGROK_DOMAIN_SUFFIX) \
	CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES=$(CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES) \
	chainsaw test ./tests/chainsaw \
		--exclude-test-regex 'chainsaw/_skip_*.yaml' \
		--namespace $(E2E_NAMESPACE) \
		--cleanup-timeout 2m

.PHONY: e2e-tests-multi-ns
e2e-tests-multi-ns: ## Run multi-namespace e2e tests
	CHAINSAW_NGROK_DOMAIN_SUFFIX=$(CHAINSAW_NGROK_DOMAIN_SUFFIX) \
	CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES=$(CHAINSAW_NGROK_DOMAIN_SUFFIX_DASHES) \
	chainsaw test ./tests/chainsaw-multi-ns \
		--namespace namespace-a \
		--cleanup-timeout 2m

.PHONY: e2e-tests-private-endpoints
e2e-tests-private-endpoints: ## Run private endpoints e2e tests in parallel. Needs the feature on and kind DNS set up (make deploy_with_private_endpoints kind-private-endpoints-dns).
	KUBE_NAMESPACE=$(KUBE_NAMESPACE) \
	chainsaw test ./tests/chainsaw-private-endpoints \
		--parallel 4 \
		--cleanup-timeout 2m

.PHONY: e2e-clean
e2e-clean: ## Clean up e2e tests
	@rc=0; \
	kubectl delete ns $(E2E_NAMESPACE) --ignore-not-found || rc=1; \
	kubectl delete --all services -n ngrok-operator || rc=1; \
	kubectl delete --all kubernetesoperators.ngrok.com -n ngrok-operator || rc=1; \
	helm --namespace ngrok-operator uninstall ngrok-operator || rc=1; \
	./tests/chainsaw-uninstall/_fixtures/ngrok-api-helper.sh sweep || rc=1; \
	exit $$rc

##@ Uninstall E2E Tests
# Run specific scenario: make e2e-uninstall SCENARIO=delete-policy-bundled-crds
# Run with debug mode:   make e2e-uninstall SCENARIO=delete-policy-bundled-crds DEBUG=1

SCENARIO ?= delete-policy-bundled-crds

.PHONY: e2e-uninstall
e2e-uninstall: ## Run uninstall scenarios in a new kind cluster. SCENARIO takes one or more names.
	CHAINSAW_NGROK_DOMAIN_SUFFIX=$(CHAINSAW_NGROK_DOMAIN_SUFFIX) ./scripts/e2e-uninstall.sh $(SCENARIO)

.PHONY: e2e-uninstall-all
e2e-uninstall-all: ## Run every uninstall scenario, in order, in a new kind cluster.
	CHAINSAW_NGROK_DOMAIN_SUFFIX=$(CHAINSAW_NGROK_DOMAIN_SUFFIX) ./scripts/e2e-uninstall.sh all

E2E_IMAGE_PREPARED ?=
.PHONY: e2e-image
e2e-image: ## Build and load the image, unless the uninstall worker already did.
ifeq ($(E2E_IMAGE_PREPARED),)
	$(MAKE) docker-build kind-load-image
endif


.PHONY: helm-test
helm-test: _helm_setup ## Run helm unittest plugin
	$(MAKE) -C $(HELM_CHART_DIR) test
