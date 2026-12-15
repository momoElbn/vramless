#!/usr/bin/env bash
# Finds out whether the budget model (qwen4-35b-budget) serves on its L4, and
# with how much context, then writes it down. It needs the budget model
# pinned, which Phase 9B does; 9B also turns it into a sweep for llama.cpp,
# where a longer context costs speed (PLAN.md, Phase 9B):
# models/catalog.yaml gets its --max-model-len, context and max_output, and
# the measurement goes to bench/results/budget-context-<date>.json.
#
# vLLM starts the model with --max-model-len auto: the largest context the
# GPU's cache holds. This script reads that value from vLLM.
#
# Billed: `vramless up --budget` asks first, then runs a g6 Spot instance until
# the script ends and turns it off. The stack (VRAMLESS_STACK, default dev)
# keeps the budget model afterwards: `bin/vramless up --model qwen4-35b`
# switches back, and `bin/vramless down --remove` deletes the setup.
#
# If vLLM can't start the model (it doesn't fit), `up` never sees it ready:
# stop it with Ctrl-C, read why with `bin/vramless logs`, and turn the GPU off
# with `bin/vramless down`.
set -euo pipefail
cd "$(dirname "$0")/.."

stack=${VRAMLESS_STACK:-dev}
make build
bin/vramless up --stack "$stack" --budget --no-code
trap 'bin/vramless down --stack "$stack"' EXIT

result="bench/results/budget-context-$(date -u +%F).json"
go run ./bench/context -stack "$stack" -out "$result" -write
make build

echo
echo "Commit models/catalog.yaml and $result."
echo "bin/vramless up --stack $stack --budget now serves it with the measured context."
