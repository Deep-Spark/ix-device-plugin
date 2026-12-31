#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/scripts/common.sh"
kind_enable_debug

: ${IXDP_RELEASE_NAME:="ix-device-plugin"}
: ${IXDP_NAMESPACE:="ix-device-plugin"}
: ${IXFD_ENABLED:="true"}
: ${NFD_ENABLED:="true"}

# Build version format: 5.1.0.YYYYMMDD (for example 5.1.0.20250716).
BASE_DRIVER_IMAGE_VERSION="5.1.0"
DATE_SUFFIX="$(date +%Y%m%d)"
DRIVER_IMAGE_VERSION="${BASE_DRIVER_IMAGE_VERSION}.${DATE_SUFFIX}"
DRIVER_IMAGE_TAG="${DRIVER_IMAGE_VERSION}-${DRIVER_ARCH}"
DRIVER_IMAGE="${DRIVER_IMAGE_REPO}:${DRIVER_IMAGE_TAG}"

if ! kind get clusters | awk '{print $1}' | awk -v name="${KIND_CLUSTER_NAME}" '$1 == name { found=1 } END { exit !found }'; then
    echo "kind cluster '${KIND_CLUSTER_NAME}' not found. Please create it first." >&2
    echo "Tip: run demo/clusters/kind/create-cluster.sh" >&2
    exit 1
fi

kind_log_stage "build plugin image with make image"
cd "${PROJECT_DIR}"
make image REGISTRY="${DRIVER_IMAGE_REGISTRY}" VERSION="${DRIVER_IMAGE_VERSION}" ARCH="${DRIVER_ARCH}"

kind_log_stage "load image into kind cluster ${KIND_CLUSTER_NAME}"
kind load docker-image \
    --name "${KIND_CLUSTER_NAME}" \
    "${DRIVER_IMAGE}"

# Helpful for running basic checks in kind without real accelerator hardware.
kind_log_stage "label worker node for basic gpu presence hint"
kubectl label node "${KIND_CLUSTER_NAME}-worker" --overwrite iluvatar.com/gpu.present=true || true

kind_log_stage "remove existing ix-device-plugin helm release ${IXDP_RELEASE_NAME}"
if helm status --namespace "${IXDP_NAMESPACE}" "${IXDP_RELEASE_NAME}" >/dev/null 2>&1; then
    helm uninstall --namespace "${IXDP_NAMESPACE}" "${IXDP_RELEASE_NAME}" --wait
fi

kind_log_stage "install ix-device-plugin helm release ${IXDP_RELEASE_NAME}"
helm upgrade -i --create-namespace --namespace "${IXDP_NAMESPACE}" "${IXDP_RELEASE_NAME}" "${PROJECT_DIR}/deployment/helm/ix-device-plugin" \
    --dependency-update \
    --set image.repository="${DRIVER_IMAGE_REPO}" \
    --set image.tag="${DRIVER_IMAGE_TAG}" \
    --set image.pullPolicy=IfNotPresent \
    --set ixfd.enabled="${IXFD_ENABLED}" \
    --set nfd.enabled="${NFD_ENABLED}" \
    --wait

set +x
printf '\033[0;32m'
echo "Deploy complete:"
echo "  image: ${DRIVER_IMAGE}"
echo "  cluster: ${KIND_CLUSTER_NAME}"
echo "  release: ${IXDP_RELEASE_NAME}"
echo "  namespace: ${IXDP_NAMESPACE}"
kubectl get pods -n "${IXDP_NAMESPACE}"
printf '\033[0m'
