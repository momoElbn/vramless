# CLAUDE.md — Vramless

Vramless is a bring-your-own-cloud LLM serving tool: one Go CLI (`vramless`) that deploys a scale-to-zero vLLM GPU endpoint into the user's own AWS account and runs a local OpenAI-compatible gateway for coding agents like opencode.

## Read first
- `PLAN.md` — the build plan. **One phase = one PR.** Its "How to work on a phase" rules and its Contracts section are binding.
- `VRAMLESS.md` — what the product is and why it is designed this way (decisions D1–D17).
- `docs/architecture/*-detailed.png` — subnets, ports and every branch of the request flow. The overview versions are in the same folder.

## How to work
- Ask which phase to work on if it isn't stated. Build only that phase, on branch `phase-NN-<slug>`.
- If a contract in PLAN.md is missing something you need, update PLAN.md in the same PR. Don't invent interfaces silently.
- Done = every *Done when* box checked + `make lint test` green. Live checks (🟠) are for the human to run against AWS. Never mark one done yourself, and never run anything that creates AWS resources unless the human asks in this session.
- Never write a performance or cost number anywhere unless it comes from a committed file in `bench/results/` or `evals/results/`.

## Conventions
- Go (latest stable), standard library first. Errors are wrapped with `%w`. Logging uses `slog`. No CGO; SQLite comes from `modernc.org/sqlite`.
- Tests sit next to the code. Every new package gets tests. Run `go test -race ./...` before committing.
- AWS goes through SDK v2. Every AWS resource is tagged `vramless:stack`, `vramless:version`, `vramless:managed=true`.
- Region default: `ca-central-1`. Default model: `qwen4-35b` (FP8, g7e.2xlarge). Default frontier model (the fallback and hybrid mode, from Phase 10): Kimi K3.1 on Bedrock (`moonshotai.kimi-k3.1`), which from ca-central-1 goes through its US profile (VRAMLESS.md, D19); until Phase 10 the catalog's fallback is Claude Sonnet 5.5 through `ca.anthropic.claude-sonnet-5-5`. Remote requests go only to Bedrock in the user's account, which doesn't train on them or share them with the model's maker. `init` and `up` name the regions a request may be processed in, and `routing: country` must never use a profile outside the stack's country.
- Secrets never go in files, logs or opencode config. The API key lives in SSM and the `VRAMLESS_API_KEY` env var.

## Commands
- `make build` · `make lint` · `make test` · `make e2e-local` (from Phase 5) · `make cloud-leaks` (lists anything still running in AWS)
- `make docs` after editing PLAN.md or VRAMLESS.md (refreshes the copies in `docs/architecture/`)
- `scripts/preflight.sh <region>` (the human runs it; it makes one-token Bedrock calls)
