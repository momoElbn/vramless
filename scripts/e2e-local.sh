#!/usr/bin/env bash
# e2e-local: run the gateway and the opencode config command against a real
# model on this machine, and check that a chat request with a tool definition
# comes back as a well-formed tool call (test/e2e, TestLocalBackend).
#
# Usage: scripts/e2e-local.sh
#   Without E2E_BACKEND_URL it starts deploy/dev/docker-compose.yml (vLLM on a
#   CPU, serving the catalog's dev-tiny) and stops it when it is done; the
#   downloaded weights stay in a Docker volume. With E2E_BACKEND_URL set to any
#   OpenAI-compatible base URL ending in /v1 that answers to the model name
#   dev-tiny, it uses that and starts nothing. See docs/development.md, "Local end-to-end".
#
# Other variables: E2E_WAIT (how long to wait for the backend, default 20m),
# E2E_REQUEST_TIMEOUT (per request, default 5m), E2E_TOOL_CHOICE (default
# "required"), E2E_BACKEND_KEY (a key the backend wants for GET /models).
#
# Creates no cloud resources. Needs Go, and Docker with the compose plugin
# unless E2E_BACKEND_URL is set.
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ -z ${E2E_BACKEND_URL:-} ]]; then
  if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
    echo "e2e-local: needs Docker with the compose plugin, or E2E_BACKEND_URL pointing at an OpenAI-compatible server" >&2
    exit 1
  fi
  compose=(docker compose -f deploy/dev/docker-compose.yml)
  trap '"${compose[@]}" down' EXIT
  "${compose[@]}" up -d
  E2E_BACKEND_URL=http://127.0.0.1:8000/v1
  export E2E_BACKEND_URL
fi

echo "e2e-local: backend ${E2E_BACKEND_URL}" >&2
go test -count=1 -v -timeout 60m -run '^TestLocalBackend$' ./test/e2e
