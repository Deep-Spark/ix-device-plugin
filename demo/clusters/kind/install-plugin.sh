#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/scripts/common.sh"
kind_enable_debug

: ${IXDP_RELEASE_NAME:="ix-device-plugin"}
: ${IXDP_NAMESPACE:="ix-device-plugin"}
: ${IXFD_ENABLED:="false"}
: ${NFD_ENABLED:="false"}

# Helpful for running basic checks in kind without real accelerator hardware.
kind_log_stage "label worker node for basic gpu presence hint"
kubectl label node "${KIND_CLUSTER_NAME}-worker" --overwrite iluvatar.com/gpu.present=true || true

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
echo "ix-device-plugin installation complete:"
kubectl get pods -n "${IXDP_NAMESPACE}"
printf '\033[0m'
