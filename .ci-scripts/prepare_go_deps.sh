#!/usr/bin/env bash
# IXCI `config` step (see build.json in SWCI/ix-device-plugin-ci).
#
# go.mod points at two source dependencies through `replace` directives, but the
# IXCI clone node only clones this repository, so neither is on disk. Fetch them
# as siblings and rewrite go.mod the same way the legacy Argo `build-plugin` step
# did, so the binaries the gate produces match the ones it replaces.
#
# Env (set in build.json):
#   GO_IXML_REPO / GO_IXML_REF / GO_IXML_DIR
#   IX_CONTAINER_TOOLKIT_REPO / IX_CONTAINER_TOOLKIT_REF / IX_CONTAINER_TOOLKIT_DIR
set -euo pipefail

# The Makefile derives MOD_PREP_TARGET from `go env GOWORK`; with GOWORK=off it
# vendors before building, which keeps vendor/ consistent with the edited go.mod.
export GOWORK=off

require_tool() {
    local tool="$1" why="$2"
    if ! command -v "${tool}" >/dev/null 2>&1; then
        echo "ERROR: ${tool} not found in the build image (${why})" >&2
        exit 1
    fi
}

require_tool git "dependency sources are cloned from Bitbucket"
require_tool make "the component builds through its Makefile"
require_tool gcc "cmd/* are built with CGO_ENABLED=1"
require_tool go "GOTOOLCHAIN=go1.26.9 is pinned in the Makefile and fetched through GOPROXY"

# github.com/jochenvg/go-udev needs the libudev headers at compile time. Fail
# here with a clear message instead of deep inside the Go build.
if ! printf '#include <libudev.h>\n' | gcc -fsyntax-only -x c - >/dev/null 2>&1; then
    echo "ERROR: libudev.h not found; the build image needs libudev-dev" >&2
    exit 1
fi

echo "INFO: go $(go version)"

fetch_dep() {
    local name="$1" repo="$2" ref="$3" dest="$4"

    echo "INFO: prepare ${name}"
    echo "INFO:   repo=${repo} ref=${ref} dest=${dest}"

    # Leftovers from an earlier run on the same PVC may have no write bit, which
    # makes `rm -rf` a silent no-op and the clone fail with "already exists".
    if [ -e "${dest}" ]; then
        chmod -R u+w "${dest}" 2>/dev/null || true
        rm -rf "${dest}"
    fi

    git clone --no-single-branch "${repo}" "${dest}"
    # ref may be a branch, a tag or a commit. A full clone carries every branch
    # and tag, but a commit that no ref points at has to be fetched explicitly.
    if ! git -C "${dest}" checkout --quiet "${ref}" 2>/dev/null; then
        git -C "${dest}" fetch --quiet origin "${ref}"
        git -C "${dest}" checkout --quiet FETCH_HEAD
    fi
    echo "INFO:   ${name} at $(git -C "${dest}" rev-parse HEAD)"
}

fetch_dep go-ixml \
    "${GO_IXML_REPO:?GO_IXML_REPO is required}" \
    "${GO_IXML_REF:-master}" \
    "${GO_IXML_DIR:-../go-ixml}"

fetch_dep ix-container-toolkit \
    "${IX_CONTAINER_TOOLKIT_REPO:?IX_CONTAINER_TOOLKIT_REPO is required}" \
    "${IX_CONTAINER_TOOLKIT_REF:-master}" \
    "${IX_CONTAINER_TOOLKIT_DIR:-../ix-container-toolkit}"

# ix-container-runtime is commented out in go.mod, so it has to be required
# before it can be replaced.
go mod edit -replace "gitee.com/deep-spark/go-ixml=${GO_IXML_DIR:-../go-ixml}"
go mod edit -require=gitee.com/deep-spark/ix-container-runtime@v0.0.0
go mod edit -replace "gitee.com/deep-spark/ix-container-runtime=${IX_CONTAINER_TOOLKIT_DIR:-../ix-container-toolkit}"

echo "INFO: effective replace directives"
go mod edit -json | python3 -c '
import json, sys
for r in json.load(sys.stdin).get("Replace") or []:
    print("INFO:   {} => {}".format(r["Old"]["Path"], r["New"]["Path"]))
'

echo "INFO: go deps prepared"
