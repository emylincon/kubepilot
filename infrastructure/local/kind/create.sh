#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CLUSTER_NAME="${KIND_CLUSTER_NAME:-kubepilot}"
CONFIG_FILE="${SCRIPT_DIR}/cluster-config.yaml"

if ! command -v kind >/dev/null 2>&1; then
  echo "error: 'kind' is not installed or not on PATH." >&2
  exit 1
fi

if ! clusters="$(kind get clusters)"; then
  echo "error: could not list Kind clusters. Is Docker running?" >&2
  exit 1
fi

if grep -Fxq -- "${CLUSTER_NAME}" <<<"${clusters}"; then
  echo "Kind cluster '${CLUSTER_NAME}' already exists."
  exit 0
fi

echo "Creating Kind cluster '${CLUSTER_NAME}'..."
kind create cluster --name "${CLUSTER_NAME}" --config "${CONFIG_FILE}"
echo "Kind cluster '${CLUSTER_NAME}' is ready."
