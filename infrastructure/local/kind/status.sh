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
  echo "Kind cluster '${CLUSTER_NAME}' does not exist." >&2
  exit 1
fi

echo "Kind cluster '${CLUSTER_NAME}' is running."

if command -v kubectl >/dev/null 2>&1; then
  kubectl --context "kind-${CLUSTER_NAME}" get nodes
fi
