#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/scripts/common.sh"
kind_enable_debug

# Delete the test cluster.
kind_log_stage "delete kind cluster ${KIND_CLUSTER_NAME}"
"${SCRIPTS_DIR}/delete-kind-cluster.sh"

set +x
printf '\033[0;32m'
echo "Cluster deletion complete: ${KIND_CLUSTER_NAME}"
printf '\033[0m'
