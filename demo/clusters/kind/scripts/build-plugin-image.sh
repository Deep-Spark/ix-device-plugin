#!/usr/bin/env bash

CURRENT_DIR="$(cd -- "$( dirname -- "${BASH_SOURCE[0]}" )" &> /dev/null && pwd)"

set -euo pipefail

source "${CURRENT_DIR}/common.sh"
kind_enable_debug

# Build plugin image from repository root.
kind_log_stage "run make image"
cd "${PROJECT_DIR}"
make image REGISTRY="${DRIVER_IMAGE_REGISTRY}" VERSION="${DRIVER_IMAGE_VERSION}" ARCH="${DRIVER_ARCH}"
