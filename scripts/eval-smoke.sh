#!/usr/bin/env bash
# eval-smoke: start the local CPU model, put the gateway in front, and run the
# CI conformance cases. Then start the same model with the wrong tool-call
# parser: that run has to fail.
#
# Usage: scripts/eval-smoke.sh
#
# Creates no cloud resources. Needs Go, Docker with the compose plugin, and
# curl. The downloaded weights stay in a Docker volume, or in
# $VRAMLESS_HF_CACHE when that is set.
set -euo pipefail

cd "$(dirname "$0")/.."

if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
  echo "eval-smoke: needs Docker with the compose plugin" >&2
  exit 1
fi
if ! command -v curl >/dev/null; then
  echo "eval-smoke: needs curl" >&2
  exit 1
fi

wait_http() {
  local url=$1
  local deadline=$((SECONDS + ${EVAL_SMOKE_WAIT:-1200}))
  until curl -sf "$url" >/dev/null; do
    if [[ -n ${gw_pid} ]] && ! kill -0 "$gw_pid" 2>/dev/null; then
      echo "eval-smoke: the gateway stopped" >&2
      cat "$home/gateway.log" >&2 || true
      return 1
    fi
    if ((SECONDS >= deadline)); then
      echo "eval-smoke: $url didn't answer in time" >&2
      [[ -f $home/gateway.log ]] && cat "$home/gateway.log" >&2
      return 1
    fi
    sleep 2
  done
}

wait_backend() {
  local deadline=$((SECONDS + ${EVAL_SMOKE_WAIT:-1200}))
  until curl -sf http://127.0.0.1:8000/v1/models >/dev/null; do
    if [[ $("${compose[@]}" ps --status running -q | wc -l) -eq 0 ]]; then
      echo "eval-smoke: the backend didn't stay up" >&2
      "${compose[@]}" logs --tail 40 >&2 || true
      return 1
    fi
    if ((SECONDS >= deadline)); then
      echo "eval-smoke: the backend didn't answer in time" >&2
      "${compose[@]}" logs --tail 40 >&2 || true
      return 1
    fi
    sleep 2
  done
}

free_port() {
  python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
}

home=$(mktemp -d)
gw_pid=""
compose=()
cleanup() {
  if [[ -n ${gw_pid} ]]; then
    kill "$gw_pid" 2>/dev/null || true
    wait "$gw_pid" 2>/dev/null || true
  fi
  if [[ ${#compose[@]} -gt 0 ]]; then
    "${compose[@]}" down >/dev/null
  fi
  rm -rf "$home"
}
trap cleanup EXIT

mkdir -p "$home/.vramless"
port=$(free_port)
printf 'stacks:\n  dev:\n    model: dev-tiny\n    gateway: { listen: "127.0.0.1:%s" }\n' "$port" >"$home/.vramless/config.yaml"
key=$(openssl rand -hex 32)

make build >/dev/null
# Built, not `go run`: go run exits 1 for any failure, and the check below
# needs the runner's own 2 (it broke) apart from 1 (a case missed).
go build -o "$home/eval-run" ./evals/run

run_smoke() {
  local file=$1
  local status
  compose=(docker compose -f "$file")
  "${compose[@]}" up -d
  wait_backend || return 2

  HOME="$home" VRAMLESS_API_KEY="$key" bin/vramless serve --backend-url http://127.0.0.1:8000/v1 >/dev/null 2>"$home/gateway.log" &
  gw_pid=$!
  wait_http "http://127.0.0.1:${port}/healthz" || return 2

  status=0
  VRAMLESS_API_KEY="$key" "$home/eval-run" -base-url "http://127.0.0.1:${port}/v1" -model dev-tiny -suites conformance -smoke || status=$?

  kill "$gw_pid" 2>/dev/null || true
  wait "$gw_pid" 2>/dev/null || true
  gw_pid=""
  "${compose[@]}" down >/dev/null
  compose=()
  return "$status"
}

echo "eval-smoke: the model as it is served" >&2
if ! run_smoke deploy/dev/docker-compose.yml; then
  echo "eval-smoke: the good run missed a case" >&2
  exit 1
fi

echo "eval-smoke: the same model with the wrong tool-call parser" >&2
set +e
run_smoke deploy/dev/docker-compose.broken.yml
broken=$?
set -e
if [[ $broken -eq 0 ]]; then
  echo "eval-smoke: the broken parser passed; it has to fail" >&2
  exit 1
fi
if [[ $broken -ne 1 ]]; then
  echo "eval-smoke: the broken run exited $broken, want 1 (conformance failures)" >&2
  exit 1
fi

echo "eval-smoke: the good run passed and the broken run failed" >&2
