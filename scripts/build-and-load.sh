#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

BUILDER="${PAKETO_BUILDER:-paketobuildpacks/builder-jammy-base}"
IMAGE_TAG="${IMAGE_TAG:-$(git -C "${REPO_ROOT}" rev-parse --short HEAD)}"
KIND_CLUSTER="${KIND_CLUSTER:-mcp-demo}"
LOAD_KIND="${LOAD_KIND:-true}"

SERVICES=(
  catalog-api
  orders-api
  notifications-api
  frontend
)

log() {
  printf '[build-and-load] %s\n' "$*"
}

fail() {
  printf '[build-and-load] ERROR: %s\n' "$*" >&2
  exit 1
}

command -v pack >/dev/null 2>&1 || fail "'pack' CLI is required (see https://buildpacks.io/docs/for-platform-operators/how-to/integrate-ci/pack/)"

if [[ "${IMAGE_TAG}" == "latest" ]]; then
  fail "IMAGE_TAG must not be 'latest'; use a commit SHA or semantic tag"
fi

if [[ "${LOAD_KIND}" == "true" ]]; then
  command -v kind >/dev/null 2>&1 || fail "'kind' CLI is required when LOAD_KIND=true"
  if ! kind get clusters | grep -Fxq "${KIND_CLUSTER}"; then
    fail "kind cluster '${KIND_CLUSTER}' not found (available: $(kind get clusters | tr '\n' ' '))"
  fi
fi

for svc in "${SERVICES[@]}"; do
  svc_dir="${REPO_ROOT}/services/${svc}"
  image="prod-k8s/${svc}:${IMAGE_TAG}"
  log "Building ${image} from ${svc_dir} using ${BUILDER}"
  pack build "${image}" \
    --builder "${BUILDER}" \
    --path "${svc_dir}"

  if [[ "${LOAD_KIND}" == "true" ]]; then
    log "Loading ${image} into kind cluster '${KIND_CLUSTER}'"
    kind load docker-image "${image}" --name "${KIND_CLUSTER}"
  fi
done

log "Completed CNB build${LOAD_KIND:+ (and kind load)} for tag '${IMAGE_TAG}'."
