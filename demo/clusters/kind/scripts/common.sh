#!/usr/bin/env bash

set -e

# A reference to the current directory where this script is located
SCRIPTS_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"
PROJECT_DIR="$(cd -- "${SCRIPTS_DIR}/../../../.." &> /dev/null && pwd)"

function kind_is_true() {
    case "${1:-}" in
        true|TRUE|True|1|yes|YES|Yes) return 0 ;;
        *) return 1 ;;
    esac
}

function kind_enable_debug() {
    if kind_is_true "${E2E_DEBUG:-false}" || kind_is_true "${DEBUG:-false}"; then
        set -x
    fi
}

function kind_log_stage() {
    echo "[kind] $*"
}

function from_versions_mk() {
    local makevar=$1
    local line
    line="$(grep -E "^[[:space:]]*${makevar}[[:space:]]*[:?]?=" "${PROJECT_DIR}/versions.mk" | head -n 1 || true)"
    line="${line#*=}"
    echo "${line}" | xargs
}

# Image values derived from ix-device-plugin versions.mk.
TARGET_NAME="$(from_versions_mk "TARGET")"
TARGET_VERSION="$(from_versions_mk "VERSION")"
TARGET_REGISTRY="$(from_versions_mk "REGISTRY")"
TARGET_ARCH="$(from_versions_mk "ARCH")"

: ${DRIVER_IMAGE_NAME:="${TARGET_NAME:-ix-device-plugin}"}
: ${DRIVER_IMAGE_DATE:="$(date +%Y%m%d)"}
: ${DRIVER_IMAGE_VERSION:="${TARGET_VERSION:-5.1.0}.${DRIVER_IMAGE_DATE}"}
: ${DRIVER_IMAGE_REGISTRY:="${TARGET_REGISTRY}"}
: ${DRIVER_ARCH:="${TARGET_ARCH:-x86_64}"}

if [[ -n "${DRIVER_IMAGE_REGISTRY}" ]]; then
    : ${DRIVER_IMAGE_REPO:="${DRIVER_IMAGE_REGISTRY}/${DRIVER_IMAGE_NAME}"}
else
    : ${DRIVER_IMAGE_REPO:="${DRIVER_IMAGE_NAME}"}
fi

: ${DRIVER_IMAGE_TAG:="${DRIVER_IMAGE_VERSION}-${DRIVER_ARCH}"}
: ${DRIVER_IMAGE:="${DRIVER_IMAGE_REPO}:${DRIVER_IMAGE_TAG}"}

# The Kubernetes tag used to provision kind nodes.
: ${KIND_K8S_TAG:="v1.33.0"}

# Name of the kind cluster.
: ${KIND_CLUSTER_NAME:="${DRIVER_IMAGE_NAME}-cluster"}

# Path to kind cluster configuration.
: ${KIND_CLUSTER_CONFIG_PATH:="${SCRIPTS_DIR}/kind-cluster-config.yaml"}

# kind node image to use.
: ${KIND_IMAGE:="kindest/node:${KIND_K8S_TAG}"}
