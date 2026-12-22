#!/usr/bin/env bash
#
# ngrok-api-helper.sh - Helper script for ngrok API assertions in e2e tests
#
# Usage:
#   ngrok-api-helper.sh endpoint exists <url-pattern>
#   ngrok-api-helper.sh endpoint absent <url-pattern>
#   ngrok-api-helper.sh endpoint list
#   ngrok-api-helper.sh endpoint delete-matching <pattern>
#   ngrok-api-helper.sh k8sop exists <id>
#   ngrok-api-helper.sh k8sop absent <id>
#   ngrok-api-helper.sh api exists <path>
#   ngrok-api-helper.sh api delete <path>
#   ngrok-api-helper.sh sweep
#
# Environment:
#   NGROK_ACCESS_TOKEN - Required for ngrok API access
#
# Examples:
#   ngrok-api-helper.sh endpoint exists "my-app.internal"
#   ngrok-api-helper.sh endpoint delete-matching "uninstall-test"
#   ngrok-api-helper.sh k8sop absent "k8sop_abc123"
#

set -euo pipefail

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Retry settings
MAX_RETRIES="${MAX_RETRIES:-10}"
RETRY_DELAY="${RETRY_DELAY:-3}"
MAX_RETRY_DELAY="${MAX_RETRY_DELAY:-30}"

# Calculate backoff delay: linear backoff (delay * attempt), capped at MAX_RETRY_DELAY
get_backoff_delay() {
    local attempt=$1
    local delay=$((RETRY_DELAY * attempt))
    if [ "$delay" -gt "$MAX_RETRY_DELAY" ]; then
        delay=$MAX_RETRY_DELAY
    fi
    echo "$delay"
}

# API settings
NGROK_API_URL="${NGROK_API_URL:-https://api.ngrok.com}"

log_success() { echo -e "${GREEN}✓${NC} $1"; }
log_error() { echo -e "${RED}✗${NC} $1" >&2; }
log_info() { echo -e "${YELLOW}→${NC} $1"; }

# Check for required env var
if [[ -z "${NGROK_ACCESS_TOKEN:-}" ]]; then
    log_error "NGROK_ACCESS_TOKEN environment variable is required"
    exit 1
fi

# ============================================================
# Endpoint functions
# ============================================================

# Read every page, validating each response before using it for absence or
# cleanup. TCP reservations also need pagination in long-lived CI accounts.
# The response key usually matches the path; pass it when it doesn't.
# Transient failures (transport error, 429, 5xx) are retried a few times, then
# return 2; other statuses and malformed responses return 3.
fetch_resources() {
    local path="$1"
    local collection="${2:-$1}"
    local url="${NGROK_API_URL}/$path?limit=100"
    local pages=()
    local page response status attempt
    while [[ -n "$url" ]]; do
        for attempt in 1 2 3 4; do
            response=$(curl --connect-timeout 10 --max-time 30 -s -w '\n%{http_code}' \
                -H "Authorization: Bearer ${NGROK_ACCESS_TOKEN}" \
                -H "Ngrok-Version: 2" \
                "$url") || response=$'\n000'
            status=${response##*$'\n'}
            [[ "$status" =~ ^(000|429|5..)$ ]] || break
            (( attempt < 4 )) && sleep "$(get_backoff_delay "$attempt")"
        done
        page=${response%$'\n'*}
        case "$status" in
            000) log_error "listing $path: transfer failed"; return 2 ;;
            200) ;;
            429|5??) log_error "listing $path: HTTP $status"; return 2 ;;
            *) log_error "listing $path: HTTP $status"; return 3 ;;
        esac
        jq -e --arg key "$collection" '.[$key] | type == "array"' <<<"$page" >/dev/null || return 3
        pages+=("$page")
        url=$(jq -r '.next_page_uri // empty' <<<"$page")
    done
    printf '%s\n' "${pages[@]}" | jq -s --arg key "$collection" '{($key): (map(.[$key]) | add // [])}'
}

get_endpoint_urls() {
    local endpoints
    endpoints=$(owned_endpoints) || return $?
    jq -r '.endpoints[].url // empty' <<<"$endpoints"
}

# Scope both observations and deletion. A broad scenario regex must never see
# another run, including the old singleton workflow's unscoped fixtures.
owned_endpoints() {
    [[ "${E2E_RUN_ID:-}" =~ ^ci-[0-9a-f]{16}$ ]] || {
        log_error 'A valid E2E_RUN_ID is required for endpoint operations'
        return 3
    }
    local endpoints
    endpoints=$(fetch_resources endpoints) || return $?
    jq -e --arg id "$E2E_RUN_ID" '
      if (.endpoints | type) != "array" then error("invalid endpoint response")
      else {endpoints: [.endpoints[] | select(.url | test("(^|[^0-9a-z])" + $id + "([^0-9a-z]|$)"))]} end
    ' <<<"$endpoints" || return 3
}

# Returns 0 on a match, 1 on none, 2 when the lookup failed but a retry may
# succeed, and 3 when it can't (invalid E2E_RUN_ID, pattern or response).
endpoint_pattern_exists() {
    local pattern="$1"
    local urls
    urls=$(get_endpoint_urls) || return $?
    grep -E "$pattern" <<<"$urls" >/dev/null && return 0
    (( $? == 1 )) && return 1
    return 3
}

endpoint_exists() {
    local pattern="${1:?Missing pattern argument}"
    log_info "Checking if endpoint matching '$pattern' exists (max ${MAX_RETRIES} retries)..."
    for i in $(seq 1 "$MAX_RETRIES"); do
        if endpoint_pattern_exists "$pattern"; then
            log_success "Endpoint matching '$pattern' found"
            return 0
        else
            rc=$?
            (( rc != 3 )) || return 3
        fi
        if [ "$i" -lt "$MAX_RETRIES" ]; then
            delay=$(get_backoff_delay "$i")
            log_info "Attempt $i/$MAX_RETRIES failed, retrying in ${delay}s..."
            sleep "$delay"
        fi
    done
    (( rc != 2 )) || { log_error "Listing endpoints still failing after $MAX_RETRIES attempts"; return 2; }
    log_error "Endpoint matching '$pattern' NOT found after $MAX_RETRIES attempts"
    echo "Current endpoints:"
    get_endpoint_urls | sed 's/^/  /'
    return 1
}

endpoint_absent() {
    local pattern="${1:?Missing pattern argument}"
    log_info "Checking if endpoint matching '$pattern' is absent (max ${MAX_RETRIES} retries)..."
    for i in $(seq 1 "$MAX_RETRIES"); do
        # A failed lookup is never absence; retry it.
        if endpoint_pattern_exists "$pattern"; then
            rc=0
        else
            rc=$?
            (( rc != 3 )) || return 3
            if (( rc == 1 )); then
                log_success "Endpoint matching '$pattern' is absent"
                return 0
            fi
        fi
        if [ "$i" -lt "$MAX_RETRIES" ]; then
            delay=$(get_backoff_delay "$i")
            log_info "Attempt $i/$MAX_RETRIES: not confirmed absent, retrying in ${delay}s..."
            sleep "$delay"
        fi
    done
    (( rc != 2 )) || { log_error "Listing endpoints still failing after $MAX_RETRIES attempts"; return 2; }
    log_error "Endpoint matching '$pattern' still exists after $MAX_RETRIES attempts (expected absent)"
    echo "Matching endpoints:"
    get_endpoint_urls | grep -E "$pattern" | sed 's/^/  /'
    return 1
}

endpoint_list() {
    log_info "Listing all endpoints..."
    get_endpoint_urls | sed 's/^/  /'
}

endpoint_delete_matching() {
    local pattern="${1:?Missing pattern argument}"
    log_info "Deleting endpoints matching '$pattern'..."

    ENDPOINTS_JSON=$(owned_endpoints) || return 2
    MATCHING=$(jq -r --arg pattern "$pattern" '.endpoints[] | select(.url | test($pattern)) | "\(.id) \(.url)"' <<<"$ENDPOINTS_JSON") || return 2

    if [ -z "$MATCHING" ]; then
        log_info "No endpoints matching '$pattern' to delete"
        return 0
    fi

    local failed=0
    while read -r id url; do
        log_info "Deleting endpoint: $url ($id)"
        api_delete "/endpoints/$id" || failed=1
    done <<<"$MATCHING"

    if [ "$failed" -eq 1 ]; then
        log_error "Some endpoints failed to delete"
        return 1
    fi
    log_success "Deleted all endpoints matching '$pattern'"
}

# sweep deletes the account resources that carry a run identity in their URL,
# domain, description or metadata. With E2E_RUN_ID it
# deletes that run's resources at any age. With SWEEP_OLDER_THAN=<seconds>
# instead, it collects orphans: every ci-<16 hex> run's resources created
# longer ago than that. Agent endpoints are skipped; they end with their agent.
sweep() {
    local id_pattern min_age=0 failed=0 entry collection key field resources matches count=0
    if [[ -n "${SWEEP_OLDER_THAN:-}" ]]; then
        [[ "$SWEEP_OLDER_THAN" =~ ^[0-9]+$ ]] && (( SWEEP_OLDER_THAN > 0 )) || {
            log_error 'SWEEP_OLDER_THAN must be a positive number of seconds'
            return 2
        }
        id_pattern='ci-[0-9a-f]{16}'
        min_age=$SWEEP_OLDER_THAN
    elif [[ "${E2E_RUN_ID:-}" =~ ^ci-[0-9a-f]{16}$ ]]; then
        id_pattern=$E2E_RUN_ID
    else
        log_error 'sweep needs a valid E2E_RUN_ID or SWEEP_OLDER_THAN'
        return 2
    fi
    # Order matters: endpoints and operators release the domains they use.
    for entry in \
        'endpoints|select(.type == "cloud") | .url' \
        'kubernetes_operators:operators|.description' \
        'reserved_domains|.domain' \
        'ip_policies|.description' \
        'reserved_addrs|.metadata'; do
        collection=${entry%%|*}
        key=${collection#*:}
        collection=${collection%%:*}
        field=${entry#*|}
        resources=$(fetch_resources "$collection" "$key") || { log_error "listing $collection failed"; failed=1; continue; }
        matches=$(jq -r --arg key "$key" --arg re "(^|[^0-9a-z])${id_pattern}([^0-9a-z]|\$)" \
            --argjson age "$min_age" --argjson now "$(date +%s)" "
            .[\$key][] | select(((${field}) // \"\") | test(\$re))
            | select(\$age == 0 or \$now - (.created_at | sub(\"[.][0-9]+\"; \"\") | fromdateiso8601) >= \$age)
            | .id" <<<"$resources") || { failed=1; continue; }
        while read -r id; do
            [[ -n "$id" ]] || continue
            api_delete "/$collection/$id" || failed=1
            count=$((count + 1))
        done <<<"$matches"
    done
    log_info "sweep: found $count resources to delete${E2E_RUN_ID:+ for $E2E_RUN_ID}"
    return "$failed"
}

# ============================================================
# Kubernetes Operator functions
# ============================================================

k8sop_exists() {
    local id="${1:?Missing k8sop ID argument}"
    log_info "Checking if KubernetesOperator '$id' exists..."

    HTTP_STATUS=$(api_status "/kubernetes_operators/$id") || return 1

    if [ "$HTTP_STATUS" = 200 ]; then
        log_success "KubernetesOperator '$id' exists"
        return 0
    else
        log_error "KubernetesOperator '$id': HTTP $HTTP_STATUS"
        return 1
    fi
}

k8sop_absent() {
    local id="${1:?Missing k8sop ID argument}"
    log_info "Checking if KubernetesOperator '$id' is absent (max ${MAX_RETRIES} retries)..."

    for i in $(seq 1 "$MAX_RETRIES"); do
        STATUS_CODE=$(api_status "/kubernetes_operators/$id") || STATUS_CODE=000
        case "$STATUS_CODE" in
            404)
                log_success "KubernetesOperator '$id' is absent (got 404)"
                return 0
                ;;
            200|000|429|5??) ;; # still there, or a failed lookup worth retrying
            *)
                log_error "KubernetesOperator '$id': HTTP $STATUS_CODE is not absence"
                return 1
                ;;
        esac

        if [ "$i" -lt "$MAX_RETRIES" ]; then
            delay=$(get_backoff_delay "$i")
            log_info "Attempt $i/$MAX_RETRIES: not confirmed absent, retrying in ${delay}s..."
            sleep "$delay"
        fi
    done

    log_error "KubernetesOperator '$id' still exists after $MAX_RETRIES attempts"
    echo "HTTP status: $STATUS_CODE"
    return 1
}

# ============================================================
# Generic API functions, by path (e.g. /ip_policies/ipp_123)
# ============================================================

# api_status prints the HTTP status of a GET on path.
api_status() {
    local path="${1:?Missing API path argument}"
    curl --connect-timeout 10 --max-time 30 -s -o /dev/null -w '%{http_code}' -X GET \
        -H "Authorization: Bearer ${NGROK_ACCESS_TOKEN}" \
        -H "Ngrok-Version: 2" \
        "${NGROK_API_URL}${path}"
}

api_exists() {
    local path="${1:?Missing API path argument}"
    local status
    status=$(api_status "$path")
    if [ "$status" = "200" ]; then
        log_success "$path exists"
        return 0
    fi
    log_error "$path: got HTTP $status, want 200"
    return 1
}

# api_delete deletes path. A resource that is already gone counts as deleted.
api_delete() {
    local path="${1:?Missing API path argument}"
    local status attempt
    # Retry transient failures, so one API hiccup doesn't fail a passing job.
    for attempt in 1 2 3 4; do
        status=$(curl --connect-timeout 10 --max-time 30 -s -o /dev/null -w '%{http_code}' -X DELETE \
            -H "Authorization: Bearer ${NGROK_ACCESS_TOKEN}" \
            -H "Ngrok-Version: 2" \
            "${NGROK_API_URL}${path}") || status=000
        [[ "$status" =~ ^(000|429|5..)$ ]] || break
        (( attempt < 4 )) && sleep "$(get_backoff_delay "$attempt")"
    done
    case "$status" in
        204|404)
            log_success "$path deleted (HTTP $status)"
            ;;
        *)
            log_error "deleting $path: got HTTP $status"
            return 1
            ;;
    esac
}

# ============================================================
# Main command handling
# ============================================================

case "${1:-help}" in
    sweep)
        sweep
        ;;
    endpoint)
        case "${2:-}" in
            exists)       endpoint_exists "${3:-}" ;;
            absent)       endpoint_absent "${3:-}" ;;
            list)         endpoint_list ;;
            delete-matching) endpoint_delete_matching "${3:-}" ;;
            *)
                log_error "Unknown endpoint command: ${2:-}"
                echo "Usage: $0 endpoint {exists|absent|list|delete-matching} [args]"
                exit 1
                ;;
        esac
        ;;

    k8sop)
        case "${2:-}" in
            exists) k8sop_exists "${3:-}" ;;
            absent) k8sop_absent "${3:-}" ;;
            *)
                log_error "Unknown k8sop command: ${2:-}"
                echo "Usage: $0 k8sop {exists|absent} <id>"
                exit 1
                ;;
        esac
        ;;

    api)
        case "${2:-}" in
            exists) api_exists "${3:-}" ;;
            delete) api_delete "${3:-}" ;;
            *)
                log_error "Unknown api command: ${2:-}"
                echo "Usage: $0 api {exists|delete} <path>"
                exit 1
                ;;
        esac
        ;;

    help|--help|-h)
        echo "Usage: $0 <resource> <command> [args]"
        echo ""
        echo "Endpoint commands:"
        echo "  endpoint exists <pattern>         Assert endpoint URL matching pattern exists"
        echo "  endpoint absent <pattern>         Assert endpoint URL matching pattern is absent"
        echo "  endpoint list                     List all endpoint URLs"
        echo "  endpoint delete-matching <pattern> Delete all endpoints matching pattern"
        echo ""
        echo "KubernetesOperator commands:"
        echo "  k8sop exists <id>                 Assert KubernetesOperator exists in ngrok API"
        echo "  k8sop absent <id>                 Assert KubernetesOperator is gone from ngrok API"
        echo ""
        echo "Generic commands (path such as /ip_policies/<id>):"
        echo "  api exists <path>                 Assert GET <path> returns 200"
        echo "  api delete <path>                 Delete <path>; already gone is fine"
        echo ""
        echo "  sweep                             Delete this run's resources (E2E_RUN_ID), or every run's"
        echo "                                    resources older than SWEEP_OLDER_THAN seconds"
        echo ""
        echo "Environment:"
        echo "  NGROK_ACCESS_TOKEN     Required for ngrok API access"
        echo "  MAX_RETRIES            Max retry attempts (default: 10)"
        echo "  RETRY_DELAY            Base seconds for backoff (default: 3)"
        echo "  MAX_RETRY_DELAY        Max backoff delay cap (default: 30)"
        exit 0
        ;;

    *)
        log_error "Unknown resource: $1"
        echo "Run '$0 --help' for usage"
        exit 1
        ;;
esac
