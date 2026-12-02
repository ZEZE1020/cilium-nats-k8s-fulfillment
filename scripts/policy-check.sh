#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

OVERLAY_DIR="${1:-${REPO_ROOT}/k8s/overlays/kind}"
POLICY_DIR="${REPO_ROOT}/policies/opa"
REQUIRE_MANIFESTS="${REQUIRE_MANIFESTS:-false}"

log() {
  printf '[policy-check] %s\n' "$*"
}

fail() {
  printf '[policy-check] ERROR: %s\n' "$*" >&2
  exit 1
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || fail "Required command '$1' not found in PATH"
}

render_kustomize() {
  local target_dir="$1"
  if command -v kustomize >/dev/null 2>&1; then
    kustomize build "$target_dir"
  elif command -v kubectl >/dev/null 2>&1; then
    kubectl kustomize "$target_dir"
  else
    fail "Neither 'kustomize' nor 'kubectl' is available to render Kustomize manifests"
  fi
}

require_cmd conftest

log "1/4 Verifying OPA/Rego policy unit tests in ${POLICY_DIR}"
conftest verify -p "${POLICY_DIR}"

if [[ ! -f "${OVERLAY_DIR}/kustomization.yaml" && ! -f "${OVERLAY_DIR}/kustomization.yml" && ! -f "${OVERLAY_DIR}/Kustomization" ]]; then
  if [[ "${REQUIRE_MANIFESTS}" == "true" ]]; then
    fail "No kustomization file found in ${OVERLAY_DIR} (REQUIRE_MANIFESTS=true)"
  fi
  log "2/4 Skipping manifest render/schema/policy test: no kustomization file in ${OVERLAY_DIR} yet"
  exit 0
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
RENDERED_FILE="${TMP_DIR}/rendered.yaml"

log "2/4 Rendering Kustomize overlay ${OVERLAY_DIR}"
render_kustomize "${OVERLAY_DIR}" > "${RENDERED_FILE}"

if [[ ! -s "${RENDERED_FILE}" ]]; then
  fail "Rendered Kustomize output from ${OVERLAY_DIR} is empty"
fi

log "3/4 Validating Kubernetes schemas with kubeconform"
if command -v kubeconform >/dev/null 2>&1; then
  kubeconform -strict -ignore-missing-schemas -summary "${RENDERED_FILE}"
else
  log "WARN: 'kubeconform' not installed; skipping schema validation (install kubeconform for full local parity)"
fi

log "4/4 Running Conftest OPA policy checks against rendered manifests"
conftest test -p "${POLICY_DIR}" "${RENDERED_FILE}"

if command -v trivy >/dev/null 2>&1; then
  log "Bonus: Running Trivy IaC misconfiguration scan on rendered manifests"
  trivy config --severity HIGH,CRITICAL --exit-code 1 "${RENDERED_FILE}"
else
  log "INFO: 'trivy' not installed; skipping local IaC scan"
fi

log "All policy checks passed."
