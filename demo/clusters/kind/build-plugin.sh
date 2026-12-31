#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/scripts/common.sh"
kind_enable_debug

# Build the ix-device-plugin image.
kind_log_stage "build plugin image ${DRIVER_IMAGE}"
"${SCRIPTS_DIR}/build-plugin-image.sh"

# If a kind cluster is already running, load the image into the nodes.
EXISTING_CLUSTER="$(kind get clusters | grep -w "${KIND_CLUSTER_NAME}" || true)"
if [ "${EXISTING_CLUSTER}" != "" ]; then
    kind_log_stage "load image into existing kind cluster ${KIND_CLUSTER_NAME}"
    "${SCRIPTS_DIR}/load-plugin-image-into-kind.sh"
fi

set +x
printf '\033[0;32m'
echo "Plugin image build complete: ${DRIVER_IMAGE}"
printf '\033[0m'
