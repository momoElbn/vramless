# CLAUDE.md — Vramless

Vramless is a bring-your-own-cloud LLM serving tool: one Go CLI (`vramless`) that deploys a scale-to-zero vLLM GPU endpoint into the user's own AWS account and runs a local OpenAI-compatible gateway for coding agents like opencode.

## Read first
- `PLAN.md` — the build plan. **One phase = one PR.** Its "How to work on a phase" rules and its Contracts section are binding.
- `VRAMLESS.md` — what the product is, in short. `docs/decisions.md` — every design decision (D1, D2, …) with its reasons; a new choice gets the next number there.
- `docs/architecture/README.md` — diagrams of the components, the network and every branch of the request flow.

## How to work
- Ask which phase to work on if it isn't stated. Build only that phase, on branch `phase-NN-<slug>`.
- If a contract in PLAN.md is missing something you need, update PLAN.md in the same PR. Don't invent interfaces silently.
- Done = every *Done when* box checked + `make lint test` green. Live checks (🟠) are for the human to run against AWS. Never mark one done yourself, and never run anything that creates AWS resources unless the human asks in this session.
- Never write a performance or cost number anywhere unless it comes from a committed file in `bench/results/` or `evals/results/`.

## Conventions
- Go (latest stable), standard library first. Errors are wrapped with `%w`. Logging uses `slog`. No CGO; SQLite comes from `modernc.org/sqlite`.
- Tests sit next to the code. Every new package gets tests. Run `go test -race ./...` before committing.
- AWS goes through SDK v2. Every AWS resource is tagged `vramless:stack`, `vramless:version`, `vramless:managed=true`. The one exception is the product site's infrastructure (`deploy/terraform/site/`, Phase 11), tagged `vramless:site=true` and `vramless:version`, so that `make cloud-leaks` doesn't list it.
- Region default: `ca-central-1`. Default model: `qwen4-35b` (FP8, g7e.2xlarge). Frontier models (the fallback and hybrid mode): on Bedrock in the user's account by default, with OpenRouter and the user's own OpenAI-compatible endpoint as options from Phase 10A (docs/decisions.md, D20, D21). Amazon Ergo 1.0 is the default model (D23: its US profile, called in us-east-1), and the default and backups are only models a new account calls without a request to AWS, while others may be listed marked red (D33: Claude Haiku 5.5 and Sonnet 5.5); a Bedrock stack also lists backups (D22: DeepSeek V3.2 and MiniMax M2.5, on demand in us-east-1) that the gateway's pool moves a refused request to. Every OpenRouter request requires zero data retention and no data collection (`provider: {zdr: true, data_collection: "deny"}`) and fails rather than go elsewhere; Vramless sends OpenRouter no app-attribution headers. On Bedrock, `init` names the regions a request may be processed in, `up`'s cards name the profile's geography (Canada, US or worldwide) and `up --verbose` says it in full, and `routing: country` must never use a profile outside the stack's country.
- Secrets never go in files, logs or opencode config. The API key lives in SSM and the `VRAMLESS_API_KEY` env var; the OpenRouter key and the user's own API keys live only in SSM.

## Commands
- `make build` · `make lint` · `make test` · `make e2e-local` (from Phase 5) · `make cloud-leaks` (lists anything still running in AWS)
- `make docs` after editing PLAN.md or VRAMLESS.md (refreshes the copies in `docs/architecture/`)
- `scripts/preflight.sh <region>` (the human runs it; it makes one-token Bedrock calls)
