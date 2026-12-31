#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/scripts/common.sh"
kind_enable_debug

# Build the kind image and create a test cluster.
kind_log_stage "build kind node image if needed"
"${SCRIPTS_DIR}/build-kind-image.sh"
kind_log_stage "create kind cluster ${KIND_CLUSTER_NAME}"
"${SCRIPTS_DIR}/create-kind-cluster.sh"

# If an ix-device-plugin image already exists, load it into the cluster.
EXISTING_IMAGE_ID="$(docker images --filter "reference=${DRIVER_IMAGE}" -q)"
if [ "${EXISTING_IMAGE_ID}" != "" ]; then
    kind_log_stage "preload plugin image into kind cluster"
    "${SCRIPTS_DIR}/load-plugin-image-into-kind.sh"
fi

set +x
printf '\033[0;32m'
echo "Cluster creation complete: ${KIND_CLUSTER_NAME}"
printf '\033[0m'
