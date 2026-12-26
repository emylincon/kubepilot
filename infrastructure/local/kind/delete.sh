#!/usr/bin/env bash
set -euo pipefail

CLUSTER_NAME="${KIND_CLUSTER_NAME:-kubepilot}"

if ! command -v kind >/dev/null 2>&1; then
  echo "error: 'kind' is not installed or not on PATH." >&2
  exit 1
fi

if ! clusters="$(kind get clusters)"; then
  echo "error: could not list Kind clusters. Is Docker running?" >&2
  exit 1
fi

if ! grep -Fxq -- "${CLUSTER_NAME}" <<<"${clusters}"; then
  echo "Kind cluster '${CLUSTER_NAME}' does not exist; nothing to delete."
  exit 0
fi

echo "Deleting Kind cluster '${CLUSTER_NAME}'..."
kind delete cluster --name "${CLUSTER_NAME}"
echo "Kind cluster '${CLUSTER_NAME}' deleted."
