#!/usr/bin/env bash
# One disposable cluster per worker. Scenarios remain sequential because each
# intentionally installs and removes cluster-scoped CRDs.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
export E2E_RUN_ID=${E2E_RUN_ID:-ci-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')}
[[ "$E2E_RUN_ID" =~ ^ci-[0-9a-f]{16}$ ]] || { echo 'Invalid E2E_RUN_ID' >&2; exit 1; }
export CHAINSAW_NGROK_DOMAIN_SUFFIX="-$E2E_RUN_ID.ngrok.app"
base="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/ngrok-e2e"
mkdir -p "$base"
work=$(mktemp -d "$base/$E2E_RUN_ID.XXXXXX")
suite="$work/chainsaw-uninstall"
./scripts/e2e-render.sh tests/chainsaw-uninstall "$suite"
export E2E_REPORT_DIR="$work/reports"
mkdir -p "$E2E_REPORT_DIR"
export KIND_CLUSTER_NAME="e2e-$E2E_RUN_ID"
export KUBECONFIG
KUBECONFIG=$(mktemp)
export HELM_CONFIG_HOME="$work/helm/config"
export HELM_CACHE_HOME="$work/helm/cache"
export HELM_DATA_HOME="$work/helm/data"
inventory="$work/remote-paths.txt"
touch "$inventory"
echo "$$" > "$work/worker.pid"
printf '%s\n' "$KUBECONFIG" > "$work/kubeconfig.path"
echo "E2E_WORKER identity=$E2E_RUN_ID work=$work"
cluster_created=0
active_pid=

cleanup() {
    local result=$?
    trap - EXIT
    # A duplicate identity must not sweep the live worker's endpoints when
    # kind refuses to create a second cluster with the same name.
    if [[ "$cluster_created" != 1 ]]; then
        rm -f "$KUBECONFIG"
        exit "$result"
    fi
    # Capture IDs from this worker's private cluster before uninstall removes
    # Kubernetes objects. This also covers partial installs and Retain policy.
    for entry in 'cloudendpoints.ngrok.com:endpoints' 'domains.ngrok.com:reserved_domains' \
                 'ippolicies.ngrok.com:ip_policies' 'kubernetesoperators.ngrok.com:kubernetes_operators' \
                 'cloudendpoints.ngrok.k8s.ngrok.com:endpoints' 'domains.ingress.k8s.ngrok.com:reserved_domains' \
                 'ippolicies.ingress.k8s.ngrok.com:ip_policies' 'kubernetesoperators.ngrok.k8s.ngrok.com:kubernetes_operators'; do
        present=$(kubectl get crd "${entry%%:*}" -o name --ignore-not-found) || { result=1; continue; }
        [[ -n "$present" ]] || continue
        kubectl get "${entry%%:*}" -A -o json --ignore-not-found 2>/dev/null |
            jq -r --arg collection "${entry#*:}" '.items[]? | select(.status.id != null) | "/\($collection)/\(.status.id)"' >> "$inventory" || result=1
    done
    # Stop reconcilers before sweeping retained endpoints. Do not strip
    # finalizers first: normal drain must get an opportunity to finish.
    for ns in "uninstall-$E2E_RUN_ID" "ns-a-$E2E_RUN_ID" "ns-b-$E2E_RUN_ID"; do
        for release in "ngrok-operator-uninstall-$E2E_RUN_ID" ngrok-operator-a ngrok-operator-b; do
            helm uninstall "$release" -n "$ns" --ignore-not-found --wait --timeout 2m || result=1
        done
    done
    # Stop any controller whose Helm hook failed before deleting retained IDs.
    for ns in "uninstall-$E2E_RUN_ID" "ns-a-$E2E_RUN_ID" "ns-b-$E2E_RUN_ID"; do
        if kubectl get ns "$ns" >/dev/null 2>&1; then
            deployments=$(kubectl get deployment -n "$ns" -o name) || result=1
            if [[ -n "$deployments" ]]; then
                kubectl scale deployment --all -n "$ns" --replicas=0 || result=1
            fi
            pods=$(kubectl get pod -n "$ns" -o name) || result=1
            if [[ -n "$pods" ]]; then
                kubectl wait pod --all -n "$ns" --for=delete --timeout=90s || result=1
            fi
        fi
    done
    while read -r path; do
        "$suite/_fixtures/ngrok-api-helper.sh" api delete "$path" || result=1
    done < <(sort -u "$inventory")
    # Catch anything the cluster no longer listed, by this worker's identity.
    "$suite/_fixtures/ngrok-api-helper.sh" sweep || result=1
    if [[ "$result" == 0 ]]; then
        kind delete cluster --name "$KIND_CLUSTER_NAME" || result=1
        rm -f "$KUBECONFIG"
    fi
    echo "E2E_RESULT identity=$E2E_RUN_ID status=$result seconds=$SECONDS reports=$E2E_REPORT_DIR"
    exit "$result"
}
trap cleanup EXIT
stop() {
    trap - INT TERM
    if [[ -n "$active_pid" ]]; then
        kill -TERM "$active_pid" 2>/dev/null || true
        wait "$active_pid" || true
    fi
    exit 143
}
trap stop INT TERM

# Each argument is a scenario directory; "all" (the default) runs every one.
scenarios=("$@")
if [[ ${#scenarios[@]} == 0 || "${scenarios[0]}" == all ]]; then
    scenarios=()
    for directory in "$suite"/*/chainsaw-test.yaml; do
        directory=${directory%/chainsaw-test.yaml}
        scenarios+=("${directory##*/}")
    done
fi
for scenario in "${scenarios[@]}"; do
    [[ -f "$suite/$scenario/chainsaw-test.yaml" ]] || { echo "Unknown scenario: $scenario" >&2; exit 1; }
done
# Create the cluster while the image builds; each takes about a minute.
kind create cluster --name "$KIND_CLUSTER_NAME" --kubeconfig "$KUBECONFIG" --wait 2m >"$work/kind.log" 2>&1 &
active_pid=$!
# Build once per worker; scenarios call `make e2e-image`, which skips it.
build=0
make _helm_setup docker-build || build=$?
kind=0
wait "$active_pid" || kind=$?
active_pid=
cat "$work/kind.log"
# Only a cluster this worker created may be cleaned up; kind refuses a
# duplicate identity's cluster, and that must not sweep the live worker.
(( kind == 0 )) || exit 1
cluster_created=1
(( build == 0 )) || exit "$build"
export E2E_IMAGE_PREPARED=1
make kind-load-image
result=0
for scenario in "${scenarios[@]}"; do
    start=$SECONDS
    echo "E2E_START identity=$E2E_RUN_ID scenario=$scenario time=$(date -u +%FT%TZ)"
    # Keep namespace lifetime outside Chainsaw's suite cleanup. On failure it
    # must not delete the manager before this worker captures owned remote IDs.
    # Previous scenarios delete namespaces asynchronously. Faster setup must
    # not try to install into a namespace that is still Terminating.
    for ns in "uninstall-$E2E_RUN_ID" "ns-a-$E2E_RUN_ID" "ns-b-$E2E_RUN_ID"; do
        deleting=$(kubectl get namespace "$ns" --ignore-not-found -o jsonpath='{.metadata.deletionTimestamp}')
        if [[ -n "$deleting" ]]; then
            kubectl wait --for=delete namespace/"$ns" --timeout=2m
        fi
    done
    kubectl create namespace "uninstall-$E2E_RUN_ID" --dry-run=client -o yaml | kubectl apply -f -
    chainsaw test "$suite/$scenario" --namespace "uninstall-$E2E_RUN_ID" \
        --cleanup-timeout 2m --report-format JSON --report-path "$E2E_REPORT_DIR" --report-name "$scenario" \
        ${DEBUG:+--skip-delete --pause-on-failure} &
    active_pid=$!
    wait "$active_pid" || result=1
    active_pid=
    echo "E2E_END identity=$E2E_RUN_ID scenario=$scenario seconds=$((SECONDS-start)) status=$result"
    # A failed lifecycle may have removed APIs before finalizers ran. Do not
    # start another scenario and erase that evidence or orphan its remote IDs.
    (( result == 0 )) || break
done
exit "$result"
