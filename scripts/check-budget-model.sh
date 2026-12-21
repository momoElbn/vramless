#!/usr/bin/env bash
# Measures what the budget model's context costs in speed, so that its
# context is chosen from a measurement (PLAN.md, Phase 9B; D24). With
# llama.cpp a longer context leaves fewer experts on the L4, so answers get
# slower; with Strata past 256K, rope scaling it calls experimental.
#
# For 131,072, 262,144, 524,288 and 1,048,576 tokens (or VRAMLESS_CONTEXTS,
# comma-separated), bench/sweep brings the budget model up with that context,
# times a prefill of about 16k tokens and an answer of 512, and writes
# bench/results/budget-context-<date>.json. Then choose a context and run:
#
#   go run ./bench/sweep -write <context> -from bench/results/budget-context-<date>.json
#
# Billed: each context starts a new GPU Spot instance (the budget profile's),
# which the sweep turns off when it ends (Ctrl-C included). The stack
# (VRAMLESS_STACK, default dev) keeps the budget model afterwards:
# `bin/vramless up --model qwen4-35b` switches back, and
# `bin/vramless down --remove` deletes the setup.
set -euo pipefail
cd "$(dirname "$0")/.."

stack=${VRAMLESS_STACK:-dev}
make build
go run ./bench/sweep -stack "$stack" -vramless bin/vramless ${VRAMLESS_CONTEXTS:+-contexts "$VRAMLESS_CONTEXTS"}
