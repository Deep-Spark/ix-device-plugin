#!/bin/bash
set -e

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
TEST_DIR="$( cd "${SCRIPT_DIR}/.." && pwd )"
PROJECT_DIR="$( cd "${TEST_DIR}/.." && pwd )"

# Set default values if not defined
: ${PROJECT:="$(basename "${PROJECT_DIR}")"}
: ${RUN_MODE:="dev-kind"}
: ${GO_TEST_TIMEOUT:="30m"}
: ${GO_TEST_ARGS:=""}
: ${E2E_VERBOSE:="false"}
: ${E2E_DEBUG:="${DEBUG:-false}"}
: ${E2E_IMAGE_PULL_POLICY:="IfNotPresent"}
: ${E2E_TIMEOUT_SECONDS:="1800"}
: ${E2E_RESOURCE_NAME:="iluvatar.com/gpu"}
: ${IX_DRIVER_ENABLED:="true"}
: ${HELM_CHART:="${PROJECT_DIR}/deployment/helm/ix-device-plugin"}

function e2e_is_true() {
    case "${1:-}" in
        true|TRUE|True|1|yes|YES|Yes) return 0 ;;
        *) return 1 ;;
    esac
}

function e2e_log_stage() {
    echo "[e2e] $*"
}

function e2e_log_verbose() {
    if e2e_is_true "${E2E_VERBOSE:-false}"; then
        echo "[e2e][verbose] $*"
    fi
}

if e2e_is_true "${E2E_DEBUG:-false}"; then
    set -x
fi
