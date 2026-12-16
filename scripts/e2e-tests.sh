#!/usr/bin/env bash
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
suite=${1:?suite required}
case "$suite" in
    chainsaw) namespace=e2e ;;
    chainsaw-multi-ns) namespace='namespace-a' ;;
    *) echo 'Unknown suite' >&2; exit 1 ;;
esac
directory="$root/tests/$suite"
if [[ -n "${E2E_RUN_ID:-}" ]]; then
    source ./scripts/e2e-env.sh
    base="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/ngrok-e2e"
    mkdir -p "$base"
    work=$(mktemp -d "$base/$E2E_RUN_ID.XXXXXX")
    ./scripts/e2e-render.sh "$directory" "$work/$suite"
    directory="$work/$suite"
    namespace="$E2E_NAMESPACE"
    [[ "$suite" != chainsaw-multi-ns ]] || namespace="$E2E_NAMESPACE_A"
fi
chainsaw test "$directory" --namespace "$namespace" --cleanup-timeout 2m \
    --exclude-test-regex 'chainsaw/_skip_*.yaml'
