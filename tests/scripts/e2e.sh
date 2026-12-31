#!/usr/bin/env bash

set -euo pipefail

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "${SCRIPT_DIR}/.definitions.sh"

KIND_DEMO_DIR="${PROJECT_DIR}/demo/clusters/kind"
KIND_COMMON_SH="${KIND_DEMO_DIR}/scripts/common.sh"

function usage() {
    cat <<'EOF'
Usage:
  tests/scripts/e2e.sh dev-kind
EOF
}

function require_command() {
    local cmd="$1"
    if ! command -v "${cmd}" >/dev/null 2>&1; then
        echo "required command not found: ${cmd}" >&2
        exit 1
    fi
}

function normalize_bool() {
    local v="${1:-}"
    case "${v}" in
        true|TRUE|True|1|yes|YES|Yes) echo "true" ;;
        *) echo "false" ;;
    esac
}

function setup_common_defaults() {
    export E2E_RUN=true
    export HELM_CHART="${HELM_CHART:-${PROJECT_DIR}/deployment/helm/ix-device-plugin}"
    export E2E_TIMEOUT_SECONDS="${E2E_TIMEOUT_SECONDS:-1800}"
    export E2E_RESOURCE_NAME="${E2E_RESOURCE_NAME:-iluvatar.com/gpu}"
    export IX_DRIVER_ENABLED="${IX_DRIVER_ENABLED:-true}"
}

function setup_kind_image_defaults() {
    # shellcheck source=/dev/null
    source "${KIND_COMMON_SH}"
    export E2E_IMAGE_REPO="${E2E_IMAGE_REPO:-${DRIVER_IMAGE_REPO}}"
    export E2E_IMAGE_TAG="${E2E_IMAGE_TAG:-${DRIVER_IMAGE_TAG}}"
}

function ensure_dev_kind_cluster() {
    require_command kind
    require_command docker

    # shellcheck source=/dev/null
    source "${KIND_COMMON_SH}"

    local existing_cluster
    existing_cluster="$(kind get clusters | rg "^${KIND_CLUSTER_NAME}$" || true)"
    if [[ -z "${existing_cluster}" ]]; then
        "${KIND_DEMO_DIR}/create-cluster.sh"
    fi
}

function prepare_dev_kind() {
    require_command go
    require_command helm
    setup_kind_image_defaults

    local build_image
    local load_image
    build_image="$(normalize_bool "${DEV_BUILD_IMAGE:-true}")"
    load_image="$(normalize_bool "${DEV_LOAD_IMAGE:-true}")"

    if [[ "${build_image}" == "true" ]]; then
        e2e_log_stage "build plugin image for kind"
        DRIVER_IMAGE_REPO="${E2E_IMAGE_REPO}" \
        DRIVER_IMAGE_TAG="${E2E_IMAGE_TAG}" \
            "${KIND_DEMO_DIR}/build-plugin.sh"
    fi

    e2e_log_stage "ensure kind cluster exists"
    ensure_dev_kind_cluster

    if [[ "${load_image}" == "true" ]]; then
        e2e_log_stage "load plugin image into kind"
        DRIVER_IMAGE_REPO="${E2E_IMAGE_REPO}" \
        DRIVER_IMAGE_TAG="${E2E_IMAGE_TAG}" \
            "${KIND_DEMO_DIR}/scripts/load-plugin-image-into-kind.sh"
    fi

    export E2E_IMAGE_PULL_POLICY="${E2E_IMAGE_PULL_POLICY:-IfNotPresent}"
    export KUBECONFIG="${KUBECONFIG:-${HOME}/.kube/config}"
}

function run_e2e_tests() {
    local go_test_timeout
    go_test_timeout="${GO_TEST_TIMEOUT:-30m}"

    cd "${PROJECT_DIR}"
    e2e_log_stage "run go test for tests/e2e"
    if [[ -n "${GO_TEST_ARGS:-}" ]]; then
        # shellcheck disable=SC2086
        go test ./tests/e2e -v -count=1 -timeout "${go_test_timeout}" ${GO_TEST_ARGS}
    else
        go test ./tests/e2e -v -count=1 -timeout "${go_test_timeout}"
    fi
}

mode="${1:-}"
if [[ -z "${mode}" || "${mode}" == "-h" || "${mode}" == "--help" ]]; then
    usage
    exit 0
fi
shift || true

setup_common_defaults

case "${mode}" in
    dev-kind)
        prepare_dev_kind
        ;;
    *)
        echo "unsupported mode: ${mode}" >&2
        usage
        exit 1
        ;;
esac

echo "Running e2e with:"
echo "  mode=${mode}"
echo "  kubeconfig=${KUBECONFIG:-<unset>}"
echo "  helm_chart=${HELM_CHART}"
echo "  image=${E2E_IMAGE_REPO:-<unset>}:${E2E_IMAGE_TAG:-<unset>}"
echo "  image_pull_policy=${E2E_IMAGE_PULL_POLICY:-<unset>}"
echo "  timeout_seconds=${E2E_TIMEOUT_SECONDS}"
echo "  ix_driver_enabled=${IX_DRIVER_ENABLED}"

run_e2e_tests
