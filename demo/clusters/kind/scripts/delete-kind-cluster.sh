#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/common.sh"
kind_enable_debug

kind_log_stage "kind delete cluster ${KIND_CLUSTER_NAME}"
kind delete cluster \
    --name "${KIND_CLUSTER_NAME}"
