##@ Testing

# Every name the E2E tests create in the ngrok account includes this ID, so
# concurrent runs don't collide. CI sets it per job (scripts/e2e-env.sh).
# Locally each make invocation picks a new one; export E2E_RUN_ID to keep one
# across invocations, such as to sweep with ngrok-api-helper.sh afterwards.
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
	kubectl delete ns $(E2E_NAMESPACE) --ignore-not-found
	kubectl delete --all services -n ngrok-operator
	kubectl delete --all kubernetesoperators.ngrok.com -n ngrok-operator
	helm --namespace ngrok-operator uninstall ngrok-operator

##@ Uninstall E2E Tests
# Run specific scenario: make e2e-uninstall SCENARIO=delete-policy-bundled-crds
# Run with debug mode:   make e2e-uninstall SCENARIO=delete-policy-bundled-crds DEBUG=1

UNINSTALL_TEST_DIR := ./tests/chainsaw-uninstall
UNINSTALL_NAMESPACE := uninstall-test
SCENARIO ?= delete-policy-bundled-crds

.PHONY: e2e-uninstall
e2e-uninstall: _helm_setup ## Run uninstall e2e test. Usage: make e2e-uninstall SCENARIO=<scenario> [DEBUG=1]
	CHAINSAW_NGROK_DOMAIN_SUFFIX=$(CHAINSAW_NGROK_DOMAIN_SUFFIX) \
	chainsaw test $(UNINSTALL_TEST_DIR)/$(SCENARIO) \
		--namespace $(UNINSTALL_NAMESPACE) \
		--cleanup-timeout 2m \
		$(if $(DEBUG),--skip-delete --pause-on-failure,)

.PHONY: e2e-uninstall-all
e2e-uninstall-all: ## Run all uninstall e2e test scenarios
	@for scenario in $$(ls -d $(UNINSTALL_TEST_DIR)/*/  | grep -v _fixtures | xargs -n1 basename); do \
		echo "=== Running scenario: $$scenario ==="; \
		$(MAKE) e2e-uninstall SCENARIO=$$scenario || exit 1; \
	done

.PHONY: e2e-clean-uninstall
e2e-clean-uninstall: ## Force cleanup uninstall test resources
	-helm uninstall ngrok-operator-uninstall-test --namespace $(UNINSTALL_NAMESPACE) 2>/dev/null || true
	-helm uninstall ngrok-operator-a --namespace namespace-a 2>/dev/null || true
	-helm uninstall ngrok-operator-b --namespace namespace-b 2>/dev/null || true
	-helm uninstall ngrok-operator-crds --namespace kube-system 2>/dev/null || true
	-kubectl delete namespace $(UNINSTALL_NAMESPACE) namespace-a namespace-b --ignore-not-found --wait=false
	-rm -f /tmp/ko-id-*.txt
	@echo "Uninstall test cleanup complete"


.PHONY: helm-test
helm-test: _helm_setup ## Run helm unittest plugin
	$(MAKE) -C $(HELM_CHART_DIR) test
