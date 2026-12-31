#!/bin/bash

set -euo pipefail

TEST_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
SCRIPT_DIR="${TEST_DIR}/scripts"
source "${SCRIPT_DIR}/.definitions.sh"

MODE="${1:-${RUN_MODE:-dev-kind}}"
shift || true

e2e_log_stage "run mode: ${MODE}"

case "${MODE}" in
    dev-kind)
        e2e_log_stage "execute local e2e runner"
        "${SCRIPT_DIR}/e2e.sh" "${MODE}" "$@"
        ;;
    *)
        echo "Unsupported mode: ${MODE}" >&2
        echo "Usage: ./tests/local.sh [dev-kind]" >&2
        exit 1
        ;;
esac
