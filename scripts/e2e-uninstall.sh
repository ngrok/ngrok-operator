#!/usr/bin/env bash
# Run uninstall scenarios in order in a new kind cluster, then delete the
# cluster and sweep this run's ngrok resources. Scenarios can't share a
# cluster concurrently: each installs and removes cluster-scoped CRDs.
#
# Usage: e2e-uninstall.sh [all | <scenario>...]
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
[[ "${E2E_RUN_ID:-}" =~ ^ci-[0-9a-f]{16}$ ]] || { echo 'Set E2E_RUN_ID to ci-<16 hex digits>' >&2; exit 1; }
suite=tests/chainsaw-uninstall

scenarios=("$@")
if [[ ${#scenarios[@]} == 0 || "${scenarios[0]}" == all ]]; then
    scenarios=()
    for test in "$suite"/*/chainsaw-test.yaml; do
        scenarios+=("$(basename "$(dirname "$test")")")
    done
fi
for scenario in "${scenarios[@]}"; do
    [[ -f "$suite/$scenario/chainsaw-test.yaml" ]] || { echo "Unknown scenario: $scenario" >&2; exit 1; }
done

export KIND_CLUSTER_NAME="e2e-$E2E_RUN_ID"
cleanup() {
    # A delete during creation would leave the nodes created after it.
    [[ -z "${kind_pid:-}" ]] || wait "$kind_pid" 2>/dev/null || true
    # Delete the cluster first, so no operator recreates what the sweep deletes.
    kind delete cluster --name "$KIND_CLUSTER_NAME" || true
    "$suite/_fixtures/ngrok-api-helper.sh" sweep
}
trap cleanup EXIT
trap 'exit 143' INT TERM

# Create the cluster while the image builds; each takes about a minute.
kind create cluster --name "$KIND_CLUSTER_NAME" --wait 2m &
kind_pid=$!
make _helm_setup docker-build
wait "$kind_pid"
make kind-load-image
# Scenarios call `make e2e-image`; the image is already built and loaded.
export E2E_IMAGE_PREPARED=1

for scenario in "${scenarios[@]}"; do
    start=$SECONDS
    # The previous scenario deletes its namespaces without waiting.
    for ns in uninstall-test namespace-a namespace-b; do
        if [[ -n "$(kubectl get namespace "$ns" --ignore-not-found -o jsonpath='{.metadata.deletionTimestamp}')" ]]; then
            kubectl wait --for=delete "namespace/$ns" --timeout=2m
        fi
    done
    kubectl create namespace uninstall-test --dry-run=client -o yaml | kubectl apply -f -
    chainsaw test "$suite/$scenario" --cleanup-timeout 2m ${DEBUG:+--skip-delete --pause-on-failure}
    echo "E2E_END scenario=$scenario seconds=$((SECONDS - start))"
done
