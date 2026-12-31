#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/common.sh"
kind_enable_debug

# If an image ID already exists for KIND_IMAGE, skip.
EXISTING_IMAGE_ID="$(docker images --filter "reference=${KIND_IMAGE}" -q)"
if [ "${EXISTING_IMAGE_ID}" != "" ]; then
    kind_log_stage "kind image ${KIND_IMAGE} already exists"
    exit 0
fi

PREBUILT_IMAGE="$( ( docker manifest inspect "${KIND_IMAGE}" > /dev/null && echo "available" ) || ( echo "not-available" ) )"
if [ "${PREBUILT_IMAGE}" = "available" ] && [ "${KIND_IMAGE_BASE:-}" = "" ]; then
    kind_log_stage "using prebuilt kind image ${KIND_IMAGE}"
    exit 0
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

# Use an isolated DOCKER_CONFIG so buildx state is writable even when
# ~/.docker/buildx was created by a root-owned docker invocation.
KIND_DOCKER_CONFIG="${TMP_DIR}/docker-config"
mkdir -p "${KIND_DOCKER_CONFIG}/buildx/instances"
export DOCKER_CONFIG="${KIND_DOCKER_CONFIG}"

KIND_K8S_REPO="https://github.com/kubernetes/kubernetes.git"
KIND_K8S_DIR="${TMP_DIR}/kubernetes-${KIND_K8S_TAG}"

git clone --depth 1 --branch "${KIND_K8S_TAG}" "${KIND_K8S_REPO}" "${KIND_K8S_DIR}"

kind_log_stage "kind build node image ${KIND_IMAGE}"
kind build node-image \
    ${KIND_IMAGE_BASE:+--base-image "${KIND_IMAGE_BASE}"} \
    --image "${KIND_IMAGE}" \
    "${KIND_K8S_DIR}"
