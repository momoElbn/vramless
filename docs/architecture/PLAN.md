<!-- Copy of PLAN.md at the repository root. Edit that file, then run `make docs`. -->

# Vramless — build plan

This is the build plan. **One phase = one pull request**, always with CI tests. Work through the phases in order, unless the person picks another, and start one only when the one before it is merged. The plan has three parts: the rules, the contracts every phase builds against, and the phases themselves with what was built and what is still to check.

- What the product is and why it's designed this way: [VRAMLESS.md](VRAMLESS.md), and each decision (D1, D2, …) in [docs/decisions.md](docs/decisions.md)
- Diagrams of the components, the network and each step of a request: [docs/architecture](docs/architecture/README.md)

## Where things stand

As of 2027-01-01, the latest release is **v0.10.1**: the desktop app with the person's own AI accounts and hardware, and from another computer (v0.8.0), a Mac app that opens without the spinning cursor (v0.8.1), buttons to start over and to delete everything (v0.8.2), a deletion from AWS that asks once and can forget the GPU's settings (v0.8.3), a gateway that says when the AWS sign-in has ended and goes on after the next one (v0.8.4), one dark look with a model server that is used as it runs (v0.8.5), the model of another computer for the projects on this one (v0.8.6), one sidebar with the projects of all paired computers (v0.8.7), the work of each subagent with `/delegate`, a skill for leading them (v0.9.0), a Linux service that works with any config folder (v0.9.1), and OpenRouter for when a plan runs out, with the Claude plan's usage (v0.9.2), and an agent that asks with buttons, shows what it made and looks after a pull request (v0.10.0), and a Windows app that hides nothing, with starting at login as a choice of its own (v0.10.1). Live checks are the 🟠 boxes: tests on a real AWS account.

| Phase | What | Built | Live checks still open |
|---|---|---|---|
| 0–8 | Skeleton, catalog, gateway, router, meter, opencode, Terraform, agent, `up` / `down` / `status` | Yes | None |
| 8B | Guided setup | Yes | Someone who isn't the author follows it from install to a reply |
| 9 | Qwen4 on a GPU | Yes | Five cold starts (two were run) |
| 9B | Budget tier | Yes | opencode's three tasks, three cold starts, and whether it becomes solo's default |
| 10 | Frontier fallback | Yes | A Spot interruption with no refused request |
| 10A | OpenRouter and your own API | Yes | Everything on OpenRouter; backups with opencode itself |
| 10B | Hybrid mode | Yes | The OpenRouter half |
| 10C | UI polish | Yes | Linux notifications, a real handover, a crashing engine |
| 10D | Frontier only | Yes | None |
| 11 | Cost, release, website | Yes | Costs against the AWS bill, an install on a second machine |
| 11B | US regions and `vramless scores` | Yes | Both. Muse Glimmer 1.5 ran on Team and Budget GPUs in Ohio and Virginia on 2026-12-25, without the default model or a fallback |
| 11C | Windows | Yes | The full run on Windows 11; WinGet waits for Microsoft's review |
| 11D | One stack on several computers | Yes | Parts were run (docs/live-checks.md); no box is ticked yet |
| 11E | Windows notifications | Yes | A real handover, and Do Not Disturb |
| 11F | Desktop app, the main way in | Yes | All of them |
| 11G | The models you already have: accounts, your own hardware, helpers | Yes | All of them |
| 11H | The app on another computer | Yes | All of them |
| 11I | Without a GPU, from the first screen or later | Yes | All of them |
| 11J | A Google account, through Antigravity | Yes | All of them |
| 11L | For everyday work: questions, rules, pictures, pull requests | Yes | All of them |
| 12 | Team mode | Yes | None |
| 12A | Tier picker | Yes | None |
| 12B | More models | In part | Mistral 5 Nano on Budget |
| 13 | Benchmarks of the solo and team tiers | Yes | None |
| 13A | Scale mode (after v1.0.0) | No | |
| 13B | Benchmarks of scale mode (after v1.0.0) | No | |
| 14–15 | Faster cold starts, observability | No | |
| 16 | Evals and model promotion | In part | `qwen4-35b` promoted to `stable` through the GPU workflow |
| 17 | Launch | No | |

**Next:** v0.8.x, for what the first people who install it run into. After that v1.0.0, which means that the app is solid for one person or a small team (D65). The rest of its work is in [its milestone](https://github.com/momoElbn/vramless/milestone/1), one issue per phase. The open live checks have [issues](https://github.com/momoElbn/vramless/issues) too, for anyone with the machine or the account they need.

---

## How to work on a phase (rules for agents)

1. **Branch** `phase-NN-<slug>` from `main`.
2. **Build only what the phase lists.** If something is missing from a contract below, add it to this file in the same PR instead of inventing it silently. A new design choice gets the next number in `docs/decisions.md`. After editing PLAN.md or VRAMLESS.md, run `make docs` to refresh their copies in `docs/architecture/` (`make lint` checks them).
3. **Merge gate:** every item under *Done when* is checked, `make lint test` passes, and CI is green. A phase is mergeable without AWS unless it says otherwise.
4. **Live checks** (marked 🟠) need a real AWS account. They can run right after the merge, or later if the GPU quota isn't granted yet. Record each result in `docs/live-checks.md`: phase, date, result, link to any result file. Never mark a live check done without running it.
5. **Cloud hygiene:** every live check ends with `vramless down --remove` (or `terraform destroy`) and `make cloud-leaks` showing nothing. Record what a costly run spent in `docs/spend.md`. If a phase reaches its money cap, stop and ask.
6. **Numbers:** never write a performance or cost number in docs, README or code comments unless it comes from a committed file in `bench/results/` or `evals/results/`.
7. **PR description:** what changed, how it was tested, the *Done when* checklist ticked, and live-check status.

---

## Repository layout

```
vramless/
├── cmd/vramless/            # CLI + gateway (cobra); `vramless serve` runs the gateway
├── cmd/vramless-agent/      # runs on the GPU instance
├── cmd/vramless-window/     # the desktop app's window on macOS and Linux (from Phase 11F)
├── cmd/vramless-app/        # starts the desktop app on Windows, without a console window (Phase 11F)
├── internal/
│   ├── remote/     # the line between two of a person's computers: keys, pairing, TLS (Phase 11H)
│   ├── app/        # the desktop app's local server and interface (`vramless app`, from Phase 11F)
│   ├── api/        # OpenAI-compatible handlers, SSE relay, error mapping
│   ├── router/     # model → backend, cold policy, retry-before-first-token
│   ├── backend/    # vllm (HTTP + pinned TLS), bedrock, openai (OpenRouter and the person's own endpoint, from Phase 10A), mock
│   ├── openrouter/ # connecting an OpenRouter account (OAuth with PKCE), key info (from Phase 10A)
│   ├── wake/       # state machine; asg implementation (solo and team)
│   ├── team/       # a team's members, reserved contexts and usage; DynamoDB and in-memory stores
│   ├── stackstate/ # a stack's Terraform state and variables in the account's state bucket (Phase 11D)
│   ├── auth/       # the check of the stack's API key
│   ├── meter/      # usage rows, sessions, cost; the SQLite store
│   ├── pricing/    # Spot prices now and the AWS Price List (gp3, public IPv4); Bedrock prices from the catalog; OpenRouter's read from its API
│   ├── catalog/    # models/catalog.yaml parsing + validation
│   ├── config/     # ~/.vramless/config.yaml
│   ├── opencode/   # read / merge / back up / write opencode config
│   ├── tf/         # embedded Terraform, pinned binary install, state dir
│   ├── awslogin/   # signing in to AWS in the browser: the console's sign-in and IAM Identity Center (Phase 11F)
│   ├── tools/      # opencode and gh, pinned and checked, for a computer without them (Phase 11F)
│   ├── awsx/       # AWS SDK v2 helpers: preflight, SG /32 updater, SSM, ASG, models bucket; awsfake for tests
│   ├── service/    # the gateway as a user service: launchd (macOS), systemd user unit (Linux), Scheduled Task (Windows)
│   ├── notify/     # desktop notifications (macOS, Linux, Windows)
│   ├── private/    # files only their owner can read, Windows included
│   ├── agent/      # TLS proxy, idle timer, IMDS Spot watcher, HF→S3 mirror, /healthz
│   ├── telemetry/  # slog, Prometheus, OpenTelemetry
│   ├── ui/         # prompts, step output, headline
│   └── version/    # build version of both binaries (also the vramless:version tag)
├── deploy/
│   ├── terraform/solo/          # embedded in the CLI (go:embed)
│   ├── terraform/site/          # vramless.com: S3, CloudFront, ACM, Route 53, the deploy role (Phase 11; applied by the person, never by the CLI)
│   ├── terraform/site-bootstrap/ # the site's own state bucket
│   ├── dev/                     # docker-compose for a local CPU backend
│   └── observability/           # compose + dashboards (Phase 15, not built)
├── models/       # catalog.yaml, embedded in the CLI by models.go
├── bench/   (overhead, coldstart, context, sweep, team, agentic; internal/live for the ones that use a deployed stack; results/*.json)
├── test/e2e/ (the real binary against a stub backend, or a local model with `make e2e-local`)
├── evals/   (suites, runner, results/*.json; Phase 16)
├── packaging/ (the app's installers: the macOS disk image and cask, the Windows setup and WinGet manifest, the Linux menu entry)
├── scripts/ (preflight, cloud-leaks, check-budget-model, check-release, check-mac-app, check-windows-setup, e2e-local, eval-smoke, reconcile, test-notifications)
├── docs/    (user guides, decisions.md, live-checks.md, architecture/, diagrams/)
├── site/    (the vramless.com product site, several pages; full docs from Phase 17)
├── .github/workflows/
├── PLAN.md
└── VRAMLESS.md
```

Tooling: Go (latest stable), golangci-lint, Terraform (pinned; the CLI installs it if missing), tflint, checkov, GoReleaser. SQLite through `modernc.org/sqlite` (no CGO).

---

## Contracts

All phases build against these. Change them only by editing this section in the PR that needs the change.

### CLI

There are five everyday commands, and `vramless --help` shows only these, the app first. Don't add one without changing this list in the same PR.

```
vramless app                         # the desktop app, the main way to use Vramless (Phase 11F, D44)
vramless init [--stack dev] [--region ca-central-1] [--model qwen4-35b] [--tier budget|premium|team] [--gpu on|off] [--provider openrouter|bedrock|api] [--fallback <frontier model>|<api>|off] [--hybrid <frontier model>|<api>|off] [--backups <frontier models>|off] [--idle-timeout 15m] [--no-browser] [--spending-cap <USD>] [--key-stdin] [--api-name <name> --api-url <https://…/v1> --api-model <model> --api-location <where>] [--yes]   # guided setup and checks → ~/.vramless/config.yaml
vramless up [--stack dev] [--model qwen4-35b] [--tier budget|premium|team] [--gpu on|off] [--team-update] [--on-capacity wait|budget|premium|stop] [--chaos] [--fallback <frontier model>|off] [--hybrid <frontier model>|off] [--days-per-week 5] [--hours-per-day 4] [--yes] [--no-code] [--dry-run] [-v|--verbose]
vramless down [--stack dev] [--remove] [--purge] [--yes]
vramless status [--stack dev] [--verbose]
```

- **`init`**, once: checks AWS credentials, region offerings, GPU quota, the frontier provider and the opencode version, says how to fix each failure, then asks for the tier (budget, premium, team, or frontier only), the model family and its context (Phase 12A), the frontier provider (from Phase 10A: Bedrock, the default; OpenRouter; the person's own endpoint; or off), the fallback, hybrid mode (from Phase 10B) and the idle timeout. Running it again changes an answer or repeats the checks.
  - The tier picker (Phase 12A, D30) asks the tier, then the model family (skipped when the tier has one family), then the context variant — asked even when the tier has a single variant, so every tier's models are chosen the same way; `← back` is the last option of every question after the tier, so the person can change their mind at each step. Every model suggestion names the model (e.g. `qwen4-35b`), its context, engine and quantization. Spot prices and placement scores are read once before the questions, so the arrows stay instant; the highlighted variant's Spot price and placement score show in grey beneath it. When the chosen variant's Spot placement score is 5 or less, `init` says availability looks low and offers the combinations whose score is 5 or more, best first, or to keep the selection; with none it says so and keeps the selection.
  - Every question has a flag, and `--yes` takes the default of each. Without a terminal `init` asks nothing: it fails and names the flags it needs.
  - The checks are the one list in `internal/awsx` (credentials, instance types, the GPU quota, and Bedrock when the fallback or hybrid mode is on) plus the opencode version. A failed credentials or offerings check stops `init`; a GPU quota that can't be used, or a request for it that is still open, doesn't: `init` says so and keeps the stack's model until the quota is there. A quota that fits the smallest type but is under twice the smallest only warns, and asks for twice the smallest (or names the open request for it): below that, a wake soon after the GPU stops can't launch until the old instance is gone. A missing or old opencode only warns.
  - From Phase 10A, the frontier questions come in this order, each with arrow keys: what a frontier model does (a fallback, the recommended answer; a fallback and hybrid planning; hybrid only; or neither), then where frontier models run (Bedrock, recommended; OpenRouter; or the person's own OpenAI-compatible API), then that provider's setup, then the models.
  - With OpenRouter, `init` connects the account in the browser and reads the key's info for free (Phase 10A has the steps). It makes no test request. Without a terminal it uses the key already in SSM, or one from `--key-stdin`; with neither, frontier models are turned off with the way back, unless `--fallback` or `--hybrid` named one, which fails.
  - With the person's own API, `init` asks for a name, the base URL (HTTPS only), the model, where the provider runs requests and the key (not shown as it is typed, or `--key-stdin`), and checks the key with the API's free model list.
  - With Bedrock, the check is one small request (16 output tokens at most: Amazon Ergo 1.0 refuses fewer, 2026-12-18; `bedrockCheckTokens` in `internal/awsx`), which AWS bills: `init` asks first (`--yes` answers; without a terminal and without `--yes` it isn't made). When it fails, it is only a warning, and a refusal of the request itself is shown in AWS's own words, not as a missing model: the fallback defaults to `off`, with the reason and `--fallback <model>` to turn it back on.
  - The other stacks in the file, and the answers a flag doesn't change, are kept.
  - The fallback and hybrid questions (from Phase 10) offer the Frontier box of `vramless models` for the chosen provider, the default first. With Bedrock they mark a model whose quota for the stack's routing is 0 ("needs a quota increase", with the quota's name). They say which regions the chosen model's requests may be processed in, that Bedrock doesn't train on them or share them with the model's maker, and the region's Bedrock data retention mode with what it keeps. `init` doesn't change the mode: no frontier model's card says it works under mode `none` but Ergo, which keeps nothing anyway, and the GPT models fail under it unless the account opted in to OpenAI's zero retention, so `init` warns when the mode and the model don't fit (Phase 10).
- **`up`**, for each coding session: creates whatever is missing, starts the gateway, wakes the GPU and opens opencode. `--no-code` stops before opencode, for other clients.
  - It waits for the model before opening opencode, unless the frontier model takes cold requests (`cold_policy: fallback` with a fallback, from Phase 10): then opencode opens as soon as the GPU is woken, the frontier model answers until the gateway sees the GPU ready, and `vramless status` follows the start. `--no-code` always waits, for scripts that need the model.
  - It asks before it creates, changes or starts anything billed; `--yes` answers, and without a terminal it is needed. A second `up` with nothing to change and the GPU running asks nothing.
  - `--model`, `--fallback` and `--hybrid` are saved in the stack's config, so that the next `up` and the gateway use them. A `--stack` the config doesn't have is added with the defaults. `--fallback off` with `cold_policy: fallback` sets `cold_policy: wait`.
  - `--tier team` makes the stack a team's (`mode: team`), as does picking Team in `init`; naming a team-tier model with `--model` doesn't, so one person can have the 96 GB GPU alone. On a stack whose recorded variables say it is a team's (Phase 12), `up` uses the settings the team runs with and refuses another tier, `--gpu off`, or a config that isn't a team's. `--team-update` changes the team's setup to this computer's settings and version, for everyone.
  - `--dry-run` runs the checks and `terraform plan`, prints the plan, the cost notice and the steps, and changes nothing in AWS, the config, opencode or the services.
  - The first `up` of a stack (nothing deployed yet), and `--dry-run`, ask how many days a week and how many hours on those days the person codes with AI (`--days-per-week`, `--hours-per-day`; `--yes` takes 5 and 4), then show an estimate of a month before asking to set it up. The estimate is the coding hours plus `idle_timeout` each day, at the Spot prices of the profile's instance types now (`DescribeSpotPriceHistory`), with the instance's disk and public IPv4 address at the AWS Price List's prices (`pricing:GetProducts`, which answers in us-east-1; only the price query goes there). Every price is read from AWS when `up` runs; none is written in the code. Without a Spot price there is no estimate, and the box says what is billed instead. An `up` that only starts the instance says the hourly Spot price.
  - On a terminal `up` shows one line per step (a spinner, then a check mark), the cost box and the problems; the Terraform plan, the instance IDs, the addresses and what is written where are left out. `--verbose`, a pipe and a log get every detail as plain lines.
- **`vramless models`** isn't an everyday command. It starts with the headline, then a box per tier and one for the frontier models:
  - **Budget, Premium and Team:** each of the tier's models with its GPU, context and Spot price per hour now, and "not enabled" for one that waits for its live check. A line under them says the scores are of the models as released.
  - **Frontier:** the models the stack's provider serves, the default marked, each with:
    - on Bedrock, a green circle when a new account can call it as it is (the catalog's `out_of_box_checked`), its quota isn't 0 and the stack's routing reaches it, else a red one with the reason (`ok` and `no` without UTF-8); the regions its requests may be processed in;
    - on OpenRouter, how many zero-retention providers serve it;
    - its price per 1M tokens, in and out, and a **cost level**, `●○○ low`, `●●○ medium` or `●●● high`: the price of a typical request as a multiple of the cheapest model in the box (on Bedrock, the cheapest that works on a new account, D33), under 2× low, under 5× medium, 5× and more high. A typical request has the token mix of the person's own last 30 days in `usage.db`, or half in and half out without any. Prices are the catalog's for Bedrock, and for OpenRouter the median of its zero-retention endpoints that take tool calls, read when the command runs. A model without a price gets no level.
  - **One score**, in every box (D34): the column `Terminal-Bench 4.1 (AA)`, a bar on a fixed 0–100 scale and the percentage, or "not tested". It comes from the newest `bench/results/coding-<date>.json`, written by hand, with a key for each catalog `family` and fallback name.
  - `--sort coding|cost` reorders the frontier models (the default first otherwise), and `--provider openrouter|bedrock` shows the other provider's box.

  `--json` prints the same rows, with the exact prices, and `coding` and `coding_version` for the score. Without AWS credentials the Spot prices, regions and quotas are left out and the boxes say so. `--stack` picks the stack whose region, provider and routing are shown. The Frontier box credits Artificial Analysis for the scores. `vramless models list` prints the plain table.
- **`down`**: stops the gateway and turns the GPU off now. The GPU also turns itself off after `idle_timeout`, so `down` is optional. `--remove` deletes the AWS setup but keeps the weights bucket; `--purge` (which implies `--remove`) deletes the bucket too, unless another stack of the account and region uses it. `down` alone never deletes anything; `--remove` and `--purge` ask first (`--yes`). On a **team** stack a plain `down` disconnects this member only: the shared GPU stays for teammates and turns itself off when idle, and the membership and usage history stay; `--remove` deletes the whole team (every member's place and usage), and says so before it asks. Whether a stack is a team's comes from its recorded variables in S3 as well as from the config, so both hold for a computer that left the team or never joined it.
- **`status`**: GPU state, instance, idle time left, uptime and $ today, the frontier model and today's fallbacks by reason, and anything broken with the command that fixes it. From Phase 10B, in hybrid mode, a `Hybrid` row names the model that answers the plan agent and where (a Bedrock quota of 0 for it is a problem), the `Today` row counts only the fallback's requests ("answered by the fallback"), and a `Planning` row has today's hybrid requests, tokens and $. From Phase 10A it names the frontier provider (row `Frontier`), the saved hybrid model, and, for OpenRouter (row `Spend`), the month's spend on the Vramless key, its cap and what is left; today's refusals by cause go on the `Today` row and each cause is a problem with its fix (credits used up, the key's cap, a new account's limit, throttling). On a **team** stack (Phase 12) it also lists every member — active and offline — with the context each reserves and what each has used today (requests, input and output tokens).

Everything else is hidden from `--help` and listed by `vramless help --all`:

```
vramless serve [--backend-url <url> [--backend-cert-sha256 <hex>]]   # gateway in the foreground (up installs it as a user service).
                                    # Without --backend-url it serves the stack's GPU, with the key from SSM if VRAMLESS_API_KEY is unset;
                                    # with it, no fallback and no hybrid model (they need AWS)
vramless host [--install|--uninstall|--code] [--stack dev]   # the app's server without a window, for the person's other computers (Phase 11H)
vramless opencode configure [--project]   # only the config step of `up`; the local end-to-end uses it
vramless cost [--since 7d] [--by session|day|model] [--json]
vramless logs [--stack dev] [--follow] [--since 1h]   # gateway.log and the stack's CloudWatch log group
vramless models list
vramless scores [--json]             # the regions side by side: each tier's GPUs with their Spot score and price, and the Spot quota (Phase 11B)
vramless notify-test                # shows the gateway's two desktop notifications
vramless team context <512k|1m>|leave|usage [--since <dur>] [--json]   # team mode: change the reserved context, leave, see each member's usage (join is `up --tier team`)
```

The benchmarks aren't commands: they run from the repository with `go run ./bench/<name>` (Phase 13).

Planned, not built: `vramless scale` (Phase 13A) and `vramless image build` (Phase 14).

### CLI output

- Every prompt has a flag with the same meaning, and `--yes` takes the defaults. Without a terminal the CLI never prompts: it fails and names the flag.
- A long step says what it is doing and how it ended. Every failure says what is wrong and gives the next command or console link.
- Output reads without colour, and `NO_COLOR` is honoured. The API key is never printed.
- On a UTF-8 terminal the commands use the compact view: a header (`vramless · <stack> · <model> · <region>`), one line per long step that redraws in place (a spinner and what it is on, a progress bar with the speed and the time left for a copy, then a check mark and how long it took), problems with a `→` before their fix, and boxes for the cost and the client setup. A line never wraps: on a narrow terminal it keeps its title only. Everything else, and every detail with `--verbose`, is the plain output: one sentence per line, the same words a log or a test reads.
- A problem that repeats, such as a poll that fails the same way every few seconds, is said once, and again only when it changes.
- Anything billable, the preflight's one-token Bedrock call included, says so and asks first (`--yes` skips the prompt). A command that creates resources prints what is billed while running and while idle.
- Bare `vramless` shows the headline, the everyday commands and the next step to take; `init` and every `up` start with the headline (Phase 10C: `up` no longer has a one-line header), and `up` follows it with small cards side by side for the model (context, quantization, engine) and the frontier models that help it (price per 1M tokens in and out, where they run), then the Spot price range next to the instance step; the sentences those replace are in the plain output and `--verbose`. The CLI has one accent colour, blue `#1F6FEB`: the headline and every coloured component (prompts, selections, spinners, step marks) use it, and a terminal without 24-bit colour gets the nearest one. The headline is never written to a pipe, `--json` output or the gateway's log. A narrow or non-UTF-8 terminal gets one plain line instead.

```
██╗   ██╗██████╗  █████╗ ███╗   ███╗██╗     ███████╗███████╗███████╗
██║   ██║██╔══██╗██╔══██╗████╗ ████║██║     ██╔════╝██╔════╝██╔════╝
██║   ██║██████╔╝███████║██╔████╔██║██║     █████╗  ███████╗███████╗
╚██╗ ██╔╝██╔══██╗██╔══██║██║╚██╔╝██║██║     ██╔══╝  ╚════██║╚════██║
 ╚████╔╝ ██║  ██║██║  ██║██║ ╚═╝ ██║███████╗███████╗███████║███████║
  ╚═══╝  ╚═╝  ╚═╝╚═╝  ╚═╝╚═╝     ╚═╝╚══════╝╚══════╝╚══════╝╚══════╝
  Big models, your cloud, zero idle cost.                     <version>
```

### Config `~/.vramless/config.yaml`

```yaml
stacks:
  dev:
    region: ca-central-1
    mode: solo                  # solo | team (shared ASG GPU)
    model: qwen4-35b
    idle_timeout: 15m
    max_uptime: 12h
    cold_policy: fallback       # fallback | wait | error
    wait_timeout: 10m
    fallback: ergo              # a frontier model (the catalog's fallbacks), an apis name | off
    provider: bedrock           # bedrock | openrouter: where the catalog's frontier models are reached (Phase 10A)
    hybrid: off                 # a frontier model or an apis name answers opencode's plan agent | off (init asks from Phase 10A; served from Phase 10B)
    routing: auto               # auto | country | global: which Bedrock inference profile the frontier model is reached through
    gateway: { listen: 127.0.0.1:4141 }
    telemetry: { otlp_endpoint: "" }
    session_gap: 30m
```

Rules:
- Keys missing from a stack take the defaults above. A missing or empty file means one `dev` stack with the defaults. Unknown keys are errors.
- Durations use Go units (`15m`, `12h`). A bare number is an error, so it can't be read as nanoseconds.
- `VRAMLESS_STACK` selects the stack (default `dev`). `VRAMLESS_REGION` overrides that stack's region for one run and is never saved. `VRAMLESS_CONTEXT` (tokens, at least 4096) makes `up` serve the model with another context for one run, never saved: the budget model's context sweep uses it (Phase 9B). `VRAMLESS_INSTANCE_TYPE` (one EC2 instance type) narrows the stack's GPU profile to that one type for one run, never saved; it must be one of the profile's types, and `up` refuses any other before it changes anything: the budget tier's live checks use it, one type per run.
- Stack names are 1–20 lowercase letters, digits or hyphens, starting with a letter. They go into AWS resource names, including names capped at 32 characters.
- `cold_policy: fallback` needs a `fallback` other than `off`.
- Phase 10D adds `gpu: on|off` after `model` (D25); it is left out of the example above because omitting it means `on`, and the example is what the defaults are tested against. With `off`, the stack has no GPU, Terraform state or bucket; `fallback` is the frontier model that answers every request (it can't be `off`), `hybrid` must be `off`, and `model`, `idle_timeout`, `max_uptime`, `cold_policy` and `wait_timeout` are kept but unused. The gateway serves the model as `vramless/<fallback>`.
- Phase 12 adds `team` for a `mode: team` stack: this machine's identity on the team — `user` (the generated, immutable user id), `username` (the display name chosen at join) and `context` (the reserved context in tokens, `524288` or `1048576`). `vramless up --tier team` sets it and `vramless team` changes it; it is never hand-edited to change membership. The shared truth — every member, the context each reserves and what each has used — lives in the stack's DynamoDB team table; this is cached so the gateway, opencode and the team commands start with no AWS call. A `mode: team` stack without a `team` block has not joined: the next `up --tier team` joins it. `team.user` must not be empty and `team.context` must be one of the two sizes.
- `fallback` names an entry of the catalog's `fallbacks`; a stack without one takes the entry marked `default: true` (`ergo`, D23). `routing`: `auto` takes the model's profile for the stack's country when it has one, else its `us` profile, else `global`; `country` only the stack country's profile (a model without one is refused, naming those that have one); `global` the Global profile.
- Phase 10A adds `provider: bedrock` after `fallback`: `bedrock` (the default) or `openrouter`, where the catalog's frontier models are reached; `routing` applies to Bedrock only. It also adds `apis.<name>` at the top level, the person's own OpenAI-compatible endpoints: `base_url` (HTTPS), `model`, `location` (where the provider processes requests, as the person states it), `context` and `max_output`, and optional prices with a date. An API's name can't be a catalog name or `off`; `fallback` and `hybrid` may name it, whatever `provider` says.
- Phase 10A also adds `backups` after `provider`: a list of the catalog's frontier models that answer, through Bedrock, when the fallback is busy (D22). It needs `provider: bedrock` and a catalog fallback; a backup can't be the fallback, `off`, or listed twice, and the stack's `routing` must reach it (`up` and `serve` refuse it otherwise). No key, or an empty list, means none: the fallback alone, retried for a short while. `init` writes the catalog's backups that the routing reaches (`backup: <rank>`, in that order; today `deepseek-v3.2` and `minimax-m2.5`) into a new Bedrock stack; `--backups` names others or `off`. They are not in the example above, which is what a stack without `init` gets.
- Phase 10B adds `hybrid: off` after `fallback`: `off` or a frontier model, which then answers opencode's plan agent. Like `fallback`, it names an entry of the catalog's `fallbacks` (the frontier models on Bedrock) or an `apis` name. The two are independent: hybrid mode works with the fallback off, and the other way round. `up` and `serve` refuse a name that is neither, one the stack's provider doesn't offer, or one its routing can't reach; it has no backups.
- `context` and `max_output` (tokens, both optional, left out of the example above and of a saved file when unset) are for a stack with `gpu: off` only: they replace the catalog's limits for its frontier model in what opencode is told (`limit.context` and `limit.output` of the model in opencode's config). A smaller `context` makes opencode compact a session sooner, which on a model billed per token makes each request cheaper. `context` can't exceed the catalog's context for the model, `max_output` must be below `context`, and a model whose card states no `max_output` (Kimi K3.1) needs both, since opencode takes both limits or neither (without them it uses its own default). The gateway doesn't enforce them. For your own API, set them in its `apis` entry.
- `telemetry.otlp_endpoint` is the base URL of an OTLP/HTTP collector, such as `http://127.0.0.1:4318`; spans go to `<base>/v1/traces`. Empty (the default) turns tracing off.
- The file is written atomically with mode 0600, in a directory with mode 0700.

### Model catalog `models/catalog.yaml`

```yaml
models:
  # One model per tier and context: a model is a tier's variant, and its
  # instance_types are the ones it was measured on (Phase 12A, D30). A model's
  # family groups the variants of one model (qwen4-35b); its variant names the
  # context (1M, 512K). legacy_ids are the ids this variant answers as, so a
  # stack configured by an older Vramless keeps its model.
  - id: qwen4-35b-team-1m                 # selected by --tier team
    status: candidate                      # candidate | stable
    tier: team
    family: qwen4-35b
    variant: 1M
    legacy_ids: [qwen4-35b]
    instance_types: [g7e.2xlarge, g7e.4xlarge]   # one RTX PRO 6000, 96 GB
    root_gb: 150
    hf_repo: Qwen/Qwen4-35B-A3B-FP8
    revision: <commit sha>                 # always pinned
    served_name: vramless/qwen4-35b
    image: vllm/vllm-openai:qwen4@sha256:<digest>   # the engine's image; engine: vllm, the default
    # vLLM's recipe for one RTX PRO 6000, with pictures and without video (recipes.vllm.ai/Qwen/Qwen4-35B-A3B), weights from S3:
    args: [--trust-remote-code, --enable-prefix-caching, --max-model-len, <measured; auto until then>,
                --disable-flashinfer-autotune, --kv-cache-dtype, nvfp4, --attention-config.indexer_kv_dtype, fp8,
                --enable-auto-tool-choice, --tool-call-parser, qwen4, --reasoning-parser, qwen4,
                --speculative-config, '{"method":"mtp","num_speculative_tokens":3,"index_share_for_mtp_iteration":true}',
                --limit-mm-per-prompt, '{"video":0}', --load-format, runai_streamer]
    context: <measured>                    # with max_output, once bench/context has measured it
    images: true                           # its engine is started with the picture reader (D59)
    efforts: [none, low, high, xhigh]      # the values of reasoning_effort it takes (D56); a frontier model has them too, and none when its effort is fixed
    max_concurrency: 16
    fallback: ergo
  - id: qwen4-35b-budget-1m               # selected by --tier budget (Phase 9B)
    tier: budget
    family: qwen4-35b
    variant: 1M
    legacy_ids: [qwen4-35b-budget]
    instance_types: [g6.4xlarge, gr6.4xlarge]   # one L4, with an NVMe instance store
    root_gb: 120
    spot_allocation: price-capacity-optimized
    hf_repo: unsloth/Qwen4-35B-A3B-GGUF
    revision: <commit sha>
    served_name: vramless/qwen4-35b-budget
    engine: strata                         # D24; llamacpp until 2026-12-17
    image: ghcr.io/niko1221/strata:<version>-cuda13@sha256:<digest>
    files: [UD-IQ4_XS/...-00001-of-00002.gguf, UD-Q4_K_XL/...-00002-of-00002.gguf, MTP/..., UD-Q6_K_XL/...-00002-of-00002.gguf]
    args: [CONTEXT=1048576, FAMILY=qwen4-35b-a3b, MODEL=UD-IQ4_XS, DRAFTING=dflash2, 'STRATA_SET=... ple-gguf=/models/UD-Q6_K_XL/...', ...]   # the image's settings, each explained in the catalog
    context: <chosen from the sweep>
    max_concurrency: 1
  # The premium tier serves the same model at two contexts, each on the GPU
  # its RAM allows: the g7.4xlarge at 1M, the g7.2xlarge at 512K (D29, D30).
  - id: qwen4-35b-premium-1m
    tier: premium
    family: qwen4-35b
    variant: 1M
    instance_types: [g7.4xlarge]
    ...
  - id: qwen4-35b-premium-512k
    tier: premium
    family: qwen4-35b
    variant: 512K
    instance_types: [g7.2xlarge]
    ...
  # Phase 12B's models. One that waits for its live check has no image, context
  # or max_output, so it can't be deployed: today Mistral on Budget.
  - id: muse-glimmer-1.5-budget-512k       # budget: [g6.2xlarge, g6.4xlarge, gr6.4xlarge], engine: strata
    family: muse-glimmer-1.5
    variant: 512K
    hf_repo: ISTA-DASLab/Muse-Glimmer-1.5-30B-GSQ-RCO-GGUF
    ...
  - id: muse-glimmer-1.5-premium-1m        # premium: [g7.4xlarge], meta-models/Muse-Glimmer-1.5-30B-NVFP4
    family: muse-glimmer-1.5
    variant: 1M
    ...
  - id: muse-glimmer-1.5-premium-512k      # premium: [g7.2xlarge], the same weights
    family: muse-glimmer-1.5
    variant: 512K
    ...
  - id: mistral-5-nano-budget-1m           # budget: [g6.4xlarge, gr6.4xlarge], engine: strata
    family: mistral-5-nano
    variant: 1M
    hf_repo: ISTA-DASLab/NemoChonk-Nano-95B-A7B-Preview-GSQ-RCO-GGUF
    ...
  - id: mistral-5-nano-premium-1m          # premium: [g7.4xlarge], the same weights
    family: mistral-5-nano
    variant: 1M
    ...
  - id: mistral-5-nano-team-1m             # team: [g7e.2xlarge, g7e.4xlarge]
    family: mistral-5-nano
    variant: 1M
    hf_repo: mistralai/NemoChonk-Nano-95B-A7B-Preview
    ...
  - id: muse-glimmer-1.5-team-1m           # team: the same types
    family: muse-glimmer-1.5
    variant: 1M
    ...
  - id: dev-tiny                          # local development only, not a tier the CLI offers
    tier: trial
    family: dev-tiny
    variant: 32K
    instance_types: [m7i.xlarge, m6i.xlarge]
    root_gb: 40
    hf_repo: Qwen/Qwen2.5-Coder-1.5B-Instruct
    args: [--max-model-len, "32768", --enable-auto-tool-choice, --tool-call-parser, hermes, --load-format, runai_streamer]
    context: 32768                         # what clients are told; the server is started with it
    max_output: 4096                       # the most one answer may take from the context

retired:     # frontier models removed because AWS retires them from Bedrock (D36): never offered, skipped as a backup, still priced by `cost`
  kimi-k2.5: { name: Kimi K2.5, end_of_life: 2027-04-25, prices: { in: 0.6, out: 3 } }
  glm-5: { name: GLM 5, end_of_life: 2027-04-25, prices: { in: 1, out: 3.2 } }

fallbacks:   # the frontier models on Bedrock (D19) a new account calls out of the box (D23), and those marked red that need a request to AWS (D33)
  ergo:          { bedrock_model_id: amazon.ergo-1.0, open_weights: true, default: true, out_of_box_checked: 2026-12-17,
                   profiles: { us: us.amazon.ergo-1.0, global: global.amazon.ergo-1.0 }, call_in: { us: us-east-1 } }   # D23
  kimi-k3.1:     { bedrock_model_id: moonshotai.kimi-k3.1, open_weights: true, out_of_box_checked: 2026-12-17,
                   profiles: { us: us.moonshotai.kimi-k3.1, global: global.moonshotai.kimi-k3.1 } }
  deepseek-v3.2: { bedrock_model_id: deepseek.v3.2, open_weights: true, backup: 1, call_in: { us: us-east-1 }, ... }             # D23
  minimax-m2.5:  { bedrock_model_id: minimax.minimax-m2.5, open_weights: true, backup: 2, call_in: { us: us-east-1 }, ... }       # D33
  haiku:         { bedrock_model_id: anthropic.claude-haiku-5-5, profiles: { ca: ..., us: ..., global: ... }, ... }    # D33: no out_of_box_checked
  sonnet:        { bedrock_model_id: anthropic.claude-sonnet-5-5, profiles: { ca: ..., us: ..., global: ... }, ... }   # D33: no out_of_box_checked
# Every entry also has: name (as shown, "Kimi K3.1"); endpoint: converse; context and max_output from its model card
# (max_output left out when the card states none); retention: zero (the card says Bedrock keeps nothing) or required
# (the model fails under data retention mode none); no_images: true when its Bedrock card lists no image input (Ergo,
# DeepSeek V3.2, MiniMax M2.5; read 2026-12-18 and 2026-12-23), so the gateway leaves an image out of a request to it, with a note in the text,
# where Bedrock would refuse the whole request; cache_points: true when the model takes Converse's explicit
# cache points; quotas: { geo: L-..., global: L-... }, the Service Quotas codes of its tokens-per-minute quota per
# kind of profile; and per profile its prices per 1M tokens, Standard tier, from the AWS Price List or, for a model
# it lacks, the Bedrock pricing page: prices: { us: { in: <...>, out: <...>, cache_read: <...>, cache_write: <...> },
# global: {...} }, with price_date. models/catalog.yaml has the values. Profiles are keyed by the country all their
# destinations are in (ca, us), plus global:
# from ca-central-1 the ca profile routes to ca-central-1 and ca-west-1, and the us profile to ca-central-1,
# us-east-1, us-east-2 and us-west-2. The stack's `routing` picks one (config contract).
# From Phase 10A an entry also has openrouter: <OpenRouter's model id> when OpenRouter serves the model through a
# zero-retention provider with tool calls, with openrouter_checked: <YYYY-MM-DD>, the day OpenRouter's ZDR endpoint
# list was checked. The Bedrock fields stay where they are (bedrock_model_id and the fields after it): an entry needs
# openrouter, bedrock_model_id or both, and the Bedrock rules apply only to an entry that has bedrock_model_id.
# (The first draft of this contract moved them under bedrock:; keeping them flat kept every Phase 10 file valid.)
# From Phase 10A (D22, D23) an entry may have call_in: { us: us-east-1 }: the Region, in that country, Bedrock is called
# in for that country rather than the stack's. With a us profile, that profile is called there (Ergo's us profile is
# offered only from us-east-1); without one, the model is called by its ID, on demand, and runs in that one Region.
# Its geo quota is then the one in that Region, and routing treats it like that country's profile. backup: <rank>
# marks the models a new Bedrock stack gets as backups, 1 first (config contract); no two share a rank.
# out_of_box_checked: <YYYY-MM-DD> is the day a new account called the model without a quota request, a form or a
# sales contact (D23): `vramless models` marks it green, and red without it or when the account's quota is 0. The
# default and the backups must have it (D33).

# There is no gpu_profiles section any more (Phase 12A, D30): each model
# carries its own instance_types, root_gb and spot_allocation, so a tier's
# variants differ by the GPU and context they were measured on.
```

Validation rules:
- A set `revision` is the full 40-character commit SHA, and a set `image` is pinned as `name@sha256:<digest>`. Branches and bare tags are rejected.
- Every model has a `tier` (budget, premium or team; `trial` is the local-development CPU model, not a tier the CLI offers), a `family`, a `variant`, at least one `instance_types` entry (each an EC2 instance type), and a positive `root_gb`. `legacy_ids` are model ids the variant answers as.
- `engine` is `vllm` (the default), `llamacpp` or `strata`. `files` are `path.Match` patterns of the repository's paths (none means every file); a `llamacpp` model needs them, and its `args` name one of them with `--model /models/<path>`. A `strata` model needs them too, and its `args` are `NAME=value` settings of Strata's image (it reads them from the environment): `MODEL` among them, and none of those the instance sets (`MODEL_PATH`, `PORT`, `API_KEY`, `API_KEY_FILE`). Its context is the `CONTEXT` setting. A `strata` model's optional `links` give its files more names (a file name → the repository's path of one of its `files`), since Strata finds a build's files by the names it pins, which another repository's copy may lack; other engines have none.
- A model's optional `notice` is what a person must know before choosing it, such as a license with conditions: `init` and `up` show it and ask whether to go on (Phase 12B).
- A model's optional `spot_allocation` is the group's Spot allocation strategy (`price-capacity-optimized`, `capacity-optimized`, `capacity-optimized-prioritized` or `lowest-price`); left out, the Terraform module chooses.
- A model with `images: true` reads pictures as it is served, and opencode is told so. Its `args` may not turn the picture reader off (`--language-model-only`, Strata's `VISION=off`), and a Strata model's `files` hold the reader, unless Strata fetches its own at each start (Mistral 5 Nano, D102) (D59).
- A model's `speed` holds its measured output speed in tokens a second: `tokens_per_s` (one person, a short prompt), optionally `code_tokens_per_s` (writing code) and `eight_people_tokens_per_s` (each, with 8 people at once), and `source`, the `bench/results/` file whose medians they are. Every GPU model that can be deployed has one; `init`, `vramless models` and the site's models page show it.
- A model's `context` and `max_output` are set together, with `max_output` below `context`. A measured context sets both: `max_output` is a quarter of it, at most 32768 tokens, and the engine's context argument (vLLM's `--max-model-len`, llama.cpp's `--ctx-size`, Strata's `CONTEXT`) takes the same value, so that the server and opencode agree.
- Every `fallback` exists, or is `off` (no fallback; `off` can't name a fallback).
- A `fallbacks` entry has at least one profile, keyed `ca`, `us` or `global`, and exactly one entry is `default: true` (from Phase 10). From Phase 10A an entry has Bedrock profiles, an `openrouter` id, or both, and a stack's `fallback` and `hybrid` are refused when the entry lacks the fields of the stack's provider.
- `status: stable` requires a pinned revision and a passing result for that revision and the current suite. The result is `evals/results/<id>-<revision>-<date>.json`, or a result whose `covers` names the id. A result file holds `date`, `model`, `covers`, `hf_repo`, `revision`, `engine`, `image`, `args`, `suite_version`, `limits`, the conformance, coding and speed parts, and `pass`. A `covers` entry is accepted only when that model shares `hf_repo`, `revision`, `engine`, `image` and `files` with the model that was run. Either way the result's `hf_repo`, `engine`, `image` and `args` must still be those of the catalog entry that was run: a new image or new arguments need a new result.

Other rules:
- Values shown as `<…>` are left out of the file until the phase that pins or measures them.
- A model is **enabled** (deployable) once `hf_repo`, `revision` and `image` are all set. `vramless models list` shows the others as not enabled. A model that waits for its live check leaves `image` out, with the image to check in a comment; its `instance_types` are then the ones it will be measured on (Phase 12B).
- Defaults: `status: candidate`, `max_concurrency: 1`. Unknown keys are errors.
- The CLI embeds the catalog (`models/models.go`). Installed binaries have no `evals/`, so the stable-evidence rule runs in CI (`go test ./models`).

### Gateway HTTP API

- `POST /v1/chat/completions`, `POST /v1/completions`, `GET /v1/models`: OpenAI-compatible, streaming and non-streaming. `tools`, `tool_choice` and `response_format` are passed through untouched.
- `/v1/*` needs `Authorization: Bearer <key>`: in solo mode the stack's API key, `VRAMLESS_API_KEY`. A missing or wrong key gets 401 (code `invalid_api_key`, with `WWW-Authenticate: Bearer`) before anything else, `GET /v1/models` included (from Phase 3).
- A request names the stack's model by its `served_name` or its catalog `id`, or, with `hybrid` on, the hybrid model `vramless/<hybrid>` (such as `vramless/kimi-k3.1`). Any other model gets 404 (code `model_not_found`).
- Response headers: `X-Vramless-Backend: gpu|bedrock|openrouter|api` (the last two from Phase 10A) and `X-Vramless-Cold-Wait-Ms` (the time spent waiting for the GPU) on every answer; `X-Vramless-Session` on every completion response. The session is the client's own `X-Vramless-Session` when it is 1–64 letters, digits or `._:-`, else opencode's own `X-Opencode-Session` under the same rule (Phase 11F); otherwise the gateway's current session, which starts anew after `session_gap` without requests.
- Errors use the OpenAI error JSON. A 503 includes `Retry-After`; a GPU that isn't ready and has no fallback gets 503 with code `gpu_unavailable`. A request that needs AWS while the AWS sign-in has ended gets 503 with code `aws_sign_in`, `Retry-After: 5` and a message that says how to sign in again (D81). A broken stream ends with an SSE `data: {"error": ...}` event and is then closed; `[DONE]` is never sent after an error.
- A streamed request queued by `cold_policy: wait` gets an SSE comment (`: waiting for the GPU`) every 15 s. The first one sends the status line (200), so for that request `X-Vramless-Backend` and `X-Vramless-Cold-Wait-Ms` come as HTTP trailers, and a failure after it (such as `wait_timeout`) is an SSE error event.
- `GET /healthz` → `{"status": "ok", "stack": "<stack>", "version": "<version>"}`: the gateway is up and says which build runs it; it says nothing about the GPU. A gateway older than the `version` field leaves it out. A gateway that started signed out of AWS can't read its API key: until it can, its `status` is `aws_sign_in`, and every other path answers 503 as above without checking a key (D81). `vramless up` waits for it; `vramless status` reads it, and warns when the service still runs an older binary after an upgrade.
- `GET /healthz` and `GET /metrics` (Prometheus). Outside `/v1`, they need no key: Prometheus doesn't send one, and the series hold counts, never prompts or keys. The `/metrics` series are `vramless_requests_total{model,backend,status}` (`model` is `unknown` for a model the stack doesn't serve), `vramless_tokens_total{backend,type}`, `vramless_ttft_seconds{backend}` and `vramless_tokens_per_second{backend}` (histograms, streamed requests), `vramless_fallback_total{reason}` and `vramless_cold_wait_seconds` (histogram, requests that waited), plus the Go and process collectors.
- A stream is finished only by `data: [DONE]`; a backend stream that ends without it is broken. The status line waits for the backend's first event, so an answer that fails before it gets an error status instead of a 200. A non-streamed answer that breaks midway is cut off, never ended cleanly.
- The backend's 401 or 403 is answered with 502, because it refused the gateway's key, not the client's. Other backend errors keep their status, and their body if it is already an OpenAI error JSON.
- `GET /v1/models` lists the stack's model by its catalog `served_name` (its `id` when it has none), and the hybrid model when `hybrid` is on.

### Backend interface (`internal/backend`)

```go
type Backend interface {
    Chat(ctx context.Context, req *Request) (Stream, error)   // serves /chat/completions and /completions
    Health(ctx context.Context) error
}
type Request struct {
    Path   string // "/chat/completions" or "/completions", relative to the OpenAI base URL (…/v1)
    Model  string // the body's "model"
    Stream bool   // the body's "stream"
    Body   []byte // the client's JSON body, with stream_options.include_usage = true on streamed calls; a frontier model that answers in the GPU's place gets its own name in opencode's system prompt (D55), and an effort the answering model doesn't take is left out (D56)
}
type Stream interface {
    ContentType() string   // "text/event-stream" for a streamed answer
    Next() ([]byte, error) // one whole SSE event exactly as sent (its blank line included), or the next piece of any other body; io.EOF at the end
    Close() error
}
```

- `Chat` returns `*backend.HTTPError` (status, Retry-After, body) when the backend answers with an error status before any of the answer, and `backend.ErrNotImplemented` from the Bedrock stub until Phase 10. Cancelling `ctx` stops the upstream request.
- `vllm` takes the OpenAI base URL ending in `/v1` (`--backend-url`), sends `VRAMLESS_API_KEY` as the bearer key (never over plain HTTP to another host), and checks health with `GET <base>/models`. With a pinned certificate, `VerifyPeerCertificate` accepts only that certificate (`VerifyConnection` checks it again, so a resumed session can't skip it) and no CA chain is checked.

### Backend state and routing (`internal/wake`, `internal/router`)

```go
type State int // Cold, Warming, Ready, Draining
type StateSource interface {
    State() State
    Wake(ctx context.Context) error      // asks for the GPU to start; returns once asked, not once ready
    Subscribe() (<-chan State, func())   // every new state in order (oldest dropped past 16 unread); func ends it
}
```

- The router sends a request to the GPU only when the state is READY. COLD, WARMING and DRAINING follow the cold policy; only COLD triggers a `Wake`, at most once until the state leaves COLD. A `fallback` policy without a fallback backend answers like `error`.
- Retry on the fallback happens only before the first part of the answer reached the client, and only for failures the fallback can fix: no connection, a broken or empty answer, HTTP 5xx or 429. Other 4xx (including the agent refusing the gateway's key) are answered as they are.
- Overflow: with a fallback, a request that finds `max_concurrency` requests in flight on the GPU goes to the fallback. Without one, the GPU takes it (vLLM queues it).
- The frontier pool (from Phase 10A, D22, `internal/backend/pool`): the router's fallback backend is a pool of the stack's fallback and its `backups`, in that order. A request goes to the model that last answered, back to the first after a minute. When a model refuses before any of the answer (429, 408 or 5xx, which rest it for its `Retry-After` or 15 s; 401, 403 or 404, which rest it 10 minutes; or no connection), the request goes to the next one at once. Only when all have refused does it wait, 2, 4, 8 then 16 s, trying them all again after each wait, at most 30 s in all; then the last refusal goes to the router, which rests the fallback as below. Other 4xx are answered as they are. Overflow (the GPU up but full) gets one pass over the models and no wait: the GPU's queue is the better place for it. A stack without backups gets the same pool with one model, so the same short retries. The Bedrock adapter calls with the SDK's retries off: the pool retries.
- A resting fallback (from Phase 10A): when the frontier provider answers 402 or 429 before any of the answer, it rests until its `Retry-After`, or 60 s without one. Meanwhile the GPU's model is served as if `cold_policy` were `wait` and overflow stays on the GPU, so opencode gets the GPU's answer late rather than the provider's error. This holds for every provider, Bedrock included.
- An AWS sign-in that has ended (D81, `*backend.SignInError`): `Wake` and the Bedrock adapter return it, wrapped or not. The router then answers a request for a cold GPU at once, whatever the `cold_policy`, instead of waiting for `wait_timeout`, unless a fallback that doesn't need AWS answers it. The requests that wait already get it too. The pool returns it without waiting, and nothing rests, so everything answers again as soon as the person has signed in. A GPU that is ready goes on answering. Without AWS its state follows the agent alone, and it counts as COLD once the agent hasn't answered three times in a row.
- Hybrid (from Phase 10B): a request for the hybrid model goes to the frontier provider whatever the GPU's state. It never wakes the GPU, waits for it, counts towards its idle timer or `max_concurrency`, or is retried on the GPU: the provider's error is answered as it is (from Phase 10A with its cause in the message: credits used up, a new account's limit, or throttling), so a planning request is never moved to another model without the user seeing it.
  - As built: the hybrid model is a pool of its own with one member (`internal/backend/pool`), so a busy model gets the pool's short retries on the same model, never another one. A 402 or 429 that is left is answered with the provider's status and `Retry-After`, the cause as the error's `code` and a message that names it, its fix, and that the request wasn't sent to another model. Other errors are answered as for the fallback. A refusal of the hybrid model doesn't rest the fallback.

### Usage meter (`internal/meter`)

SQLite at `~/.vramless/usage.db` (mode 0600, WAL), schema version in `PRAGMA user_version`. Times are Unix milliseconds. The gateway writes one `requests` row when each completion request ends, after the answer was sent; a failure to write it is logged and never fails the request. Requests refused for their key, and other endpoints, leave no row.

- `requests`: `ts` (when the request arrived), `stack`, `model` (as the client wrote it), `backend` (`gpu`, `bedrock`, from Phase 10A `openrouter` or `api`, or `none` when no backend answered), `prompt_tokens` and `completion_tokens` (what the backend reported in its `usage`; 0 when it reported none, such as a client that cut the stream before the final usage event), `ttft_ms` (to the first generated token of a streamed answer, to the first byte of a non-streamed one; NULL when no answer started), `duration_ms`, `status`, `session_id`, `cold_wait_ms`; from Phase 10A, schema 3, `fallback_refused` (why the frontier provider refused the request, so that the GPU answered it: `credits`, `key_limit`, `busy`, `new_account`, `rate_limited` or `payment`; empty otherwise); schema 4, `frontier_model` (the catalog name of the frontier model that answered, the fallback or a backup, or the API's name; empty when the GPU answered, and in older rows).
- `status` is how the request ended: the status line, except 499 for a client that left and 502 (or 503 for `wait_timeout`) for an answer that broke after the status line went out.
- `uptime`: `stack`, `instance_id`, `type`, `az`, `start`, `end` (NULL while running), `spot_price` (USD per hour, NULL when unknown). `stack` is not in the first draft of the table: one database serves every stack, and a cost report is per stack. Written from Phase 8 by the gateway when it serves a stack's GPU: a row opens at the instance's launch time and ends at the time the group's activity gives, else when it was first seen gone. `down` ends the open rows. `spot_price` stays NULL until Spot prices are looked up (Phase 9).
- `vramless cost --json` prints a `meter.Report`; its fields are pinned by golden files in `cmd/vramless/testdata/` and `internal/meter/testdata/`. From Phase 10A the frontier fields count every frontier backend and are named `frontier_requests`, `frontier_prompt_tokens`, `frontier_completion_tokens`, `frontier_cache_read_tokens`, `frontier_cache_write_tokens` and `frontier_cost_usd` (they were `bedrock_*`), with `fallback_refusals` by cause. From Phase 10B the totals and each group also have `hybrid_requests`, `hybrid_prompt_tokens`, `hybrid_completion_tokens` and `hybrid_cost_usd`, the part of the frontier fields that was the hybrid model's: a frontier row without a `fallback_reason` (the router gives every fallback request one), priced at the hybrid model's prices, which `prices.hybrid` holds while hybrid mode is on. A price that isn't known gives a `null` cost, never 0. GPU cost covers the whole span, not each group; Phase 11 attributes it to sessions.

### Agent API (on the instance, behind TLS)

- Port 443, TLS 1.3 only, with a self-signed ECDSA certificate made at each start; its hash is in `cert-sha256` before the first request is served. The agent serves nothing until it has read the API key.
- `GET /healthz` → `{"state": "starting|ready|draining", "inflight": n, "model": "...", "uptime_s": n, "boot": {"launch":..,"agent":..,"image":..,"weights":..,"ready":..}, "mirror": {"copied": n, "total": n}, "copy": {"copied": n, "total": n}, "engine_exits": {"count": n, "status": "...", "last": "..."}}`. It needs no key. `uptime_s` counts from the instance's launch; a boot time is `null` until that step has happened. `mirror` is the weights copy in bytes (what has been read from Hugging Face, counting the files already in the bucket) and is `null` unless a copy is running; `up` draws it as a progress bar, and `status` prints it. `copy` is, for an engine that reads local files (llama.cpp), the copy of the model from the bucket to the instance's disk, `null` unless it is running; `up` draws it too. `engine_exits` is `null` until the engine has exited with a failure: `vramless-engine.service`'s `ExecStopPost` appends a line to `/run/vramless/engine-exits` and writes the unit's last 8 log lines to `/run/vramless/engine-last` after each failed exit (a clean stop writes nothing), and the agent reports the number of lines, the last status (`exited 1`, `killed 9`) and the end of those log lines (at most 800 bytes). systemd restarts the engine every 10 s, so `up` fails after 3 failed exits with the last lines and `vramless logs` / `vramless down` as the next commands, and `status` lists it as something to fix.
- `/v1/*` is proxied to vLLM after the bearer-key check (401 as in the gateway). `/agent/metrics`, with the same key, is the Prometheus endpoint: the agent's `vramless_agent_*` series followed by vLLM's.
- State: `ready` once vLLM's `/health` answers, `starting` again after three failures in a row, and `draining` after a Spot notice or once the agent has asked for the group to be 0. Unless ready, `/v1/*` answers 503 with `X-Vramless-State: starting|draining`, `Retry-After` and code `gpu_unavailable`; requests already in flight finish.
- The agent sets its group (named by the `aws:autoscaling:groupName` instance tag) to 0 on:
  - `idle_timeout`: no `POST` under `/v1` for that long and nothing in flight, counted from when vLLM was first ready. `GET`s (health checks, model lists) and refused requests don't count;
  - `max_uptime`: counted from the launch, busy or not;
  - a boot timeout: vLLM not ready 1 h after the agent started, so a boot that never finishes (such as a mirror that keeps failing) doesn't run until `max_uptime`.
- A failed call is tried again 10 s later. If the instance is still running 5 minutes after a successful one, something set the group back to 1 first, and the agent serves again. After a Spot notice it never calls: the group stays at 1 so that a replacement starts.

### AWS names and tags

- Resource names: `vramless-<stack>-<resource>`. Bucket: `vramless-<account-id>-<region>-models`. From Phase 11D, the state bucket is `vramless-<account-id>-<region>-state`, made by the CLI (not Terraform), shared by the account's stacks in that region; a stack's objects are under `<stack>/`: `terraform.tfstate`, `terraform.tfstate.tflock` and `stack.tfvars.json`.
- SSM parameters: `/vramless/<stack>/api-key` (SecureString), from Phase 10A `/vramless/<stack>/openrouter-key` and `/vramless/<stack>/api/<name>/key` (SecureString, made by the CLI with the stack's tags, like `api-key`), `/vramless/<stack>/cert-sha256` (the agent's certificate: SHA-256 of its DER encoding in lowercase hex; `--backend-cert-sha256` also accepts upper case and colons).
- Tags on every resource: `vramless:stack`, `vramless:version`, `vramless:managed=true`. IAM policies are conditioned on `aws:ResourceTag/vramless:stack` where the service supports it (Auto Scaling, SSM, EC2); S3 objects and log streams are scoped by ARN.
- Per stack, `vramless-<stack>-gpu` names the security group, launch template, Auto Scaling group, instance role and profile, and log group.
- The agent binary is at `agent/<version>/vramless-agent` in the bucket, which the instance can read and not write; mirrored weights are under `models/<repo>/<revision>/`. `models/<repo>/<revision>.complete`, a list of the files, is written after all of them: only it marks a mirror as done, and without it the next boot uploads what is missing or has another size.

### Terraform module (`deploy/terraform/solo`)

A root module: the CLI applies it with its own state, one per stack, in the account's state bucket (an empty `backend "s3" {}` that the CLI fills in at init; without a bucket it takes the block out and keeps the state in the stack's directory). It is checked by `make tf-lint` (fmt, validate, tflint, checkov) and `make tf-test` (the plan JSON, against a fake AWS).

- **Inputs, required:** `stack`, `vramless_version` (the tag), `gpu_profile`, `instance_types` (preferred first), `root_gb`, `model_repo`, `model_revision`, `served_name`, `engine_image` (pinned by digest), `engine_args`.
- **Inputs, with defaults:** `client_cidr` (a `/32`; empty, the default, makes no inbound rule: the CLI and the gateway own that rule, so that a new address needs no `terraform apply`, and the CLI passes it empty); `region`; `ami_ssm_parameters` (`cpu`: AL2023; `gpu`: the Deep Learning Base GPU AMI, for every profile but `cpu`); `agent_source` (`s3://` or `https://`; empty means `agent/<vramless_version>/vramless-agent` in the bucket) and `agent_sha256`; `idle_timeout`, `max_uptime`; `create_bucket`; `budget_usd`, `budget_email`; `enable_chaos`; `team` (adds the team's DynamoDB table, Phase 12); `engine` (`vllm`, `llamacpp` or `strata`, default `vllm`); `model_files` (the catalog's `files`, default none: every file); `spot_allocation_strategy` (the profile's `spot_allocation`; empty, the default, lets the module choose as below); `engine_links` (the catalog's `links`, default none), written to `/etc/vramless/engine.links`.
- **Outputs:** `asg_name`, `security_group_id`, `bucket`, `log_group`, `region`, `zones`.
- The subnets are in every zone of the region, up to six (Phase 11B). The group launches in those that offer at least one of `instance_types` (`aws_ec2_instance_type_offerings`); `zones` lists them. When every type is in every one of those zones, the group's overrides keep the profile's order (`capacity-optimized-prioritized`, unless `spot_allocation_strategy` names another). Otherwise it lists them as allowed types (attribute-based selection) with `price-capacity-optimized`, and each zone launches the types it offers: AWS refuses an override in a zone without its type (`InvalidFleetConfiguration`) and keeps retrying that zone. In ca-central-1, g7e is in 1a only, and g4dn and gr6 aren't in 1d. The plan fails, with the types named, if a type is in no zone.
- `engine_args` are the engine's arguments except `--host` and `--port`. For vLLM, everything after `vllm serve`: the CLI puts `--model` (the S3 prefix) and `--served-model-name` (the `served_name` and the catalog `id`) before the catalog's `args`. For llama.cpp, the CLI puts `--alias <served_name>,<id>` before them; the catalog's `args` name the model file under `/models`. For Strata, they are the catalog's settings as they are (it answers to any model name), and the instance passes them to the container as its environment.
- The bucket is shared by the stacks of one account and region: `create_bucket = false` uses the existing one. `--remove` keeping it (Phase 8) means taking it out of the state before destroying, not destroying it.
- Terraform creates the `cert-sha256` parameter (value `unset` until the agent writes it). The CLI, not Terraform, creates `api-key`, with the stack's tags, so the key never enters the state; `--remove` deletes it.
- Applying again never changes the group's desired capacity.

### On the instance

User data installs Docker if the AMI lacks it, downloads the agent to `/usr/local/bin/vramless-agent`, and writes two systemd units. If it fails, or the agent keeps crashing (5 starts in 300 s), the instance sets its own group to 0.

- `/etc/vramless/agent.env`, the agent's environment: `VRAMLESS_STACK`, `VRAMLESS_REGION`, `VRAMLESS_BUCKET`, `VRAMLESS_MODEL` (served name), `VRAMLESS_MODEL_REPO`, `VRAMLESS_MODEL_REVISION`, `VRAMLESS_IDLE_TIMEOUT`, `VRAMLESS_MAX_UPTIME`, `VRAMLESS_LOG_GROUP`, `VRAMLESS_API_KEY_PARAM`, `VRAMLESS_CERT_PARAM`, `VRAMLESS_WEIGHTS_READY`; optional, `VRAMLESS_MODEL_FILES` (the patterns, comma-separated), `VRAMLESS_MODEL_DIR` (where to copy them, for llama.cpp and Strata) and `VRAMLESS_ENGINE_KEY_FILE` (the key the engine asks for, for Strata: the agent sends it with each request it makes to the engine).
- The agent creates the file `VRAMLESS_WEIGHTS_READY` names (`/run/vramless/weights-ready`) once the weights are in S3, and, for llama.cpp and Strata on an instance with a GPU, copied to `VRAMLESS_MODEL_DIR`. Only then does `vramless-engine.service` start the engine, vLLM, llama.cpp or Strata in Docker (`/etc/vramless/boot.env` names it and its image; `/etc/vramless/engine.args` holds its arguments), published on `127.0.0.1:8000` with `/v1`, `/health` and `/metrics`, its output in the stack's log group (stream `<engine>/<instance-id>`). The agent asks `/metrics` for Prometheus' text (Strata's is JSON otherwise), and an engine is ready when `/health` answers 200 and, if its answer says, `"loaded": true` (Strata answers before its model is loaded). The service pulls the image while the agent mirrors, and then creates `image-ready` next to the weights-ready file (the `image` boot time). On a GPU stack's instance without an NVIDIA GPU it exits instead: that instance only mirrors the weights, and the agent doesn't copy them to its disk.
- For llama.cpp and Strata, the user data mounts the instance's NVMe instance store at `/opt/vramless/models` before the agent starts (the store the Deep Learning AMI mounts at `/opt/dlami/nvme` if it did; else the root volume), and the engine's container gets it read-only as `/models`. The store is wiped when the instance stops, so each boot copies the model again.
- For Strata, `vramless-engine` also: makes a key for the boot (`/run/vramless/engine-key`, root only) and gives it to the container as `API_KEY_FILE`, since Strata serves nothing without one; links the copied files into one folder, `/models/.strata-files` (Strata finds a build's files by name in `MODEL_PATH`), with the catalog's `links` as more names; and gives it `/opt/vramless/models/.strata-data` as `/data`, where it prepares the model for its engine.
- The agent logs to the journal and to the same log group, stream `agent/<instance-id>`. `vramless-agent version` prints its version; without arguments it runs.

### On the user's machine (from Phase 8)

- `~/.vramless/bin/terraform`: the pinned Terraform, installed by the CLI.
- `~/.vramless/stacks/<stack>/`: the embedded module, `stack.tfvars.json` (the variables last applied) and `account` (whose state it is: `up` and `down` refuse another account or region), both a cache of what is in the state bucket from Phase 11D (the state itself is in S3; before it, a `terraform.tfstate` here), `terraform.log` and `gateway.log`.
- The gateway service runs `vramless serve`: `~/Library/LaunchAgents/com.vramless.gateway.<stack>.plist` on macOS, `~/.config/systemd/user/vramless-gateway-<stack>.service` on Linux; on Windows a Scheduled Task, `Vramless\gateway-<stack>`, defined by `~\.vramless\stacks\<stack>\gateway-task.xml` (Phase 11C). Its file sets `VRAMLESS_STACK` and, when the shell has them, `VRAMLESS_REGION`, `AWS_PROFILE`, `AWS_CONFIG_FILE`, `AWS_SHARED_CREDENTIALS_FILE`, `AWS_CA_BUNDLE`, `PATH`, `HTTPS_PROXY` and `NO_PROXY`. Never a key: so `up` refuses AWS credentials that exist only in the shell's variables. `down` removes the service.
- On Windows the task runs `vramless serve --env-file <stack dir>\gateway.env --log-file <stack dir>\gateway.log`, because a task has neither an environment block nor a redirection: `gateway.env` holds the same variables (`KEY=VALUE` lines, never a key) and the log file gets what the other systems send to stderr. Both flags are hidden from `--help` and only `up` sets them; `serve` closes its console window when it has a log file. The task logs on with the person's own interactive token (`LogonType InteractiveToken`, `RunLevel LeastPrivilege`): a task that runs without a logon needs an administrator, and this needs none. It starts at the person's logon and restarts a minute after it fails. It isn't hidden in Task Scheduler (D96). `down` ends and deletes it, and removes both files.
- Private files (the config, the usage database, the stack's directory, the service files, the log) are readable by their owner only: mode 0700 and 0600 on macOS and Linux, and on Windows a protected access list holding the current user alone, set on `~\.vramless` and inherited by what is created in it (`internal/private`).
- The agent `up` uploads is the linux/amd64 binary next to the CLI, `linux-amd64/vramless-agent` (where `make build` puts it) or `vramless-agent-linux-amd64`; `VRAMLESS_AGENT_BINARY` names another.

### Desktop app (`internal/app`, from Phase 11F)

`vramless app` starts one local server on `127.0.0.1` (a free port), one private `opencode serve --stdio`, and a window. It ends when the window closes or on Ctrl-C, and opencode ends with it: opencode exits when its standard input closes.

```go
type GPU interface {                       // implemented in cmd/vramless
	Status(ctx context.Context) GPUStatus  // never fails: a problem is in the status
	Start(ctx context.Context) error       // returns once the start is under way
	Stop(ctx context.Context) error
	Keep(ctx context.Context) error        // on for another whole idle timeout
}
type GPUStatus struct {
	State    string   `json:"state"`               // none, not_deployed, off, starting, ready, stopping, unknown
	Place    string   `json:"place"`               // "Budget in us-east-1"; empty with none
	Model    string   `json:"model"`               // the catalog's name
	Note     string   `json:"note,omitempty"`      // one line: "busy with 1 request"
	IdleLeft *int     `json:"idle_left,omitempty"` // seconds until it turns itself off
	IdleFull int      `json:"idle_full,omitempty"` // seconds of the whole idle timeout
	TodayUSD *float64 `json:"today_usd"`           // null when unknown, never 0
	Problem  string   `json:"problem,omitempty"`
	Fix      string   `json:"fix,omitempty"`       // the command that fixes it
	SignIn   bool     `json:"sign_in,omitempty"`   // signing in to AWS fixes it
	Boot     *GPUBoot `json:"boot,omitempty"`      // while it starts
	NoGateway bool    `json:"no_gateway,omitempty"` // not in AWS yet: none of Vramless's models answers (D106)
}
type GPUBoot struct {
	Step    string `json:"step"`              // aws, copy, gpu, boot, files, load: in this order
	First   bool   `json:"first,omitempty"`   // this start copies the model into the person's account: it has the copy step
	Copied  int64  `json:"copied,omitempty"`  // bytes, in copy and files
	Total   int64  `json:"total,omitempty"`   // 0 when the size isn't known
	Seconds int    `json:"seconds,omitempty"` // how long boot, files or load has lasted
	Refused string `json:"refused,omitempty"` // in gpu, why AWS gives none yet: capacity, quota, or last: the one before is still turning off
	Crashes int    `json:"crashes,omitempty"` // how often the model's engine has failed; it is started again each time
}
type Stack interface {                     // implemented in cmd/vramless; the types are in internal/app/stack.go
	Setup(ctx context.Context) (Setup, error)               // reads files only
	Scores(ctx context.Context, fresh bool) (Scores, error) // asks AWS, or a copy at most 30 min old
	Save(ctx context.Context, c SetupChange) error          // returns once saved; a start goes on by itself
	Usage(ctx context.Context, days int) (Usage, error)     // a cost is null when a price isn't known, never 0
	Account(ctx context.Context) (Account, error)           // the last 4 digits, the AWS profiles, and how this one signs in
	Remove(ctx context.Context, weights, forget bool) error // deletes the stack, and with forget its settings; returns once it is under way
	Erase(ctx context.Context) error                        // deletes the stacks from AWS with the weights, then the settings and the usage; returns when done (D79)
	ConnectOpenRouter(ctx context.Context) error            // in the browser; the key goes to SSM
	Answered(ctx context.Context, task string) ([]Answered, error) // who answered each request of a task, from the gateway's usage
}
type Upgrade interface {                   // internal/upgrade; nil when this copy isn't the app's to replace
	Install(ctx context.Context, tag string, progress func(done, total int64)) error
	Reopen() error // opens the new version once this one has ended
}
```

- **The window** is part of the CLI on Windows (WebView2). On macOS (WKWebView) and Linux (WebKitGTK) it is `vramless-window`, a program next to the CLI (`$VRAMLESS_WINDOW_BINARY` names another), and the two talk over its standard input and output, one JSON message a line (`internal/app/window`): the app sends `{"open": "<url>"}`, `{"pick": "<title>"}` for a folder dialog `{"front": true}` or `{"error": "<text>"}`, and the window answers a `pick` with `{"folder": "<path, or empty>"}`. `vramless-window --tray` is the tray icon instead: it gets `{"tray": "<who is connected>"}` and answers `{"do": "open"}` or `{"do": "off"}`. The end of the stream is the end of the other side. The page's address holds the one-time key, so it goes only through that pipe: never on a command line, where every program can read it. On macOS the logo is alone on the screen until the app's page is loaded, and then the window comes (D77); the folder dialog is made ready when the person goes to another app. Both hold the main thread, and with the window in front of the person macOS would show the spinning cursor for that.
- **Opened without a terminal**, `vramless app --background` reads the environment of the person's login shell first (`PATH`, `AWS_PROFILE`), and writes to `~/.vramless/app.log`. On macOS `Vramless.app` starts it with `--window-pipe`: the window is there already, and the command's own standard input and output are the pipe.
- **The key.** The window opens `GET /?key=<random>`, which sets the cookie `vramless_app_<port>` (HttpOnly, SameSite=Strict) and redirects to `/`. Every other request needs the cookie, else 401. A request whose `Host` isn't `127.0.0.1:<port>`, or whose `Origin` is another one, gets 403. The server can run commands on the computer: these checks are never optional.
- `GET /` and the interface's files, embedded in the binary, with `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'`: a picture that an answer names on the web is never loaded.
- **The window opens before opencode does.** opencode is found, installed, started and restarted behind it (`internal/app/programs.go`), and `/api/oc/` answers 502 until it is there.
- **A slow answer.** A call under `/api/app/` that takes over 20 s answers 202 `{"wait":"<id>"}`, and `GET /api/app/wait?id=<id>` has the answer, or another 202: macOS's web engine gives up on a request after a minute.
- **An error** is `{"error"}`, with `"needs": "aws" | "openrouter"` when connecting that fixes it, `"quota"` when the account's Spot quota is too small for the GPU, or `"whose"` when the account has a GPU for one person under the name this one would get: the same `PUT` with `"whose": "mine"` or `"other"` answers it.
- `GET /api/app/info` → `{"version","opencode","home","copies","skills","command"}`; `skills` is `~/.vramless/skills`, where the app's own are (D87); `command` is false when `vramless` isn't on the PATH and the app can put it there; `copies` is `~/.vramless/worktrees`, where the tasks' own copies are.
- `GET /api/app/gpu` → `GPUStatus`, answered from a copy at most 10 s old; `POST /api/app/gpu/start` and `/stop` → 202, or 409 `{"error"}`. A stack that was saved and isn't in AWS yet starts too; one that was never set up doesn't. `POST /api/app/gpu/keep` → 204 restarts the agent's idle clock, with a request that has no work for the model. On a team's GPU `team` is `connected`, or `away` when this computer's gateway doesn't run: `state` is then `off` whatever the GPU does for the others, start connects and stop disconnects.
- With `no_gpu` in the prefs, `state` is `none` and the stack isn't used: opencode doesn't get its key and the app's gateway stops. Nothing changes in `config.yaml` or AWS, so it needs no sign-in, and `false` brings all of it back. A GPU that is on, starting or turning off is reported as it is, since AWS bills it, and `problem` says why a removal failed.
- `GET /api/app/answered?task=<session>` → `[{"at","until","backend","model","reason"}]`, the task's requests as the gateway counted them: opencode only knows which model was asked for. `POST /api/app/notify {"title","body"}` → 204 shows a desktop notification (at most 200 characters each; 501 where there are none). While the app's window is open, the gateway leaves "the GPU is ready" to it.
- `GET` and `PUT /api/app/prefs` → `{"projects": ["<absolute folder>"], "model": {"providerID","id"} | null, "plan": the same, for Plan (D57), "plan_at": "<the hybrid setting it was chosen under>", "access": "ask" | "commands" | "full", "effort": "medium" (or "default", or the model's own word), "inplace": false, "profile": "<AWS profile, or empty>", "quiet": false (no notifications), "limit": 0 (dollars a day; 0 for none), "limit_stop": false (stop at it, D61), "local": {"url","models"} | null (D68), "helper": {"providerID","id"} | null (D69), "no_gpu": false (work without the stack, D75), "backup": {"providerID","id"} | null (the OpenRouter model for when a plan runs out, D88), "suggest": "free" | "always" | "never" (what to write next, D100), "panel": 0 (the side panel's width in pixels; 0 as it comes), "openrouter": false (OpenRouter is connected: the server's to set, a `PUT` doesn't change it)}`, kept in `~/.vramless/app.json` (owner only). A `PUT` whose folder doesn't exist gets 400 `{"error"}`. Another `local`, `helper`, `no_gpu` or `openrouter` starts opencode again once no task works.
- `GET` and `PUT /api/app/setup` → `Setup`; the `PUT` takes a `SetupChange` and saves as the CLI does. A frontier model's `efforts` is empty when its effort is fixed, null for the person's own API. Another GPU, region or model, and the first setup, run `vramless init` (without `--yes`, so nothing is billed by it), and its first problem is the error. `start: true`, or a GPU that runs, then runs `vramless up`, and needs enough Spot quota before anything else runs. With the GPU off, a deployed stack's opencode config is written and opencode and the gateway start again with the new settings (D57). A stack that is deployed keeps its region. A model of the Team tier makes a team, with the person as its first member. On a team, `own` is the person's own GPU that waits (a `SetupChange` and `deployed`), or null, and the `PUT` moves the app to it, or to a new `solo-<login>`, after `vramless down` has left the team.
- `GET /api/app/teams` → `[Team]`, the account's teams in every region of `config.Regions`; it only reads. `Team` is `{"stack","region","city","model","name","brand","gpu","vram","on","connected": ["<username>"],"others": ["<username>"],"fits": ["1M","512K"],"member","current","context","username","problem"}`: `others` are all who have joined, `fits` is what the person can reserve now, `problem` that this version doesn't have its model. `POST /api/app/team {"stack","region","context","username","fallback","hybrid","canada","start"}` → `Setup` joins it, or changes a member's own place; it runs `vramless up` with `start` or while they are connected. A new member's frontier models are on Bedrock.
- `~/.vramless/app-stack` names the stack the app is on, when it was opened without `--stack` and `VRAMLESS_STACK` (D66).
- `GET /api/app/programs` → `[{"name": "opencode"|"gh"|"git", "state": "missing"|"installing"|"starting"|"ready"|"failed", "version", "done", "total", "error"}]`; `POST {"name","do": "install"|"start"}` → 202.
- `/api/app/aws`: `POST {"how": "console"|"create"|"company"|"again", "address"}` starts a sign-in, `GET` says where it is (`{"state": "idle"|"browser"|"choose"|"done"|"failed", "roles", "profile", "error"}`), `DELETE` drops it. `POST /api/app/aws/role {"account","role"}` answers `choose`, and `POST /api/app/aws/page` opens the page once more. The page's address is never sent to the window.
- `GET /api/app/accounts` → `[{"id","name","ways": ["login","key"],"using": ["plan"|"key"|"env"],"needs","has"}]` (D67), the services a person can connect: `claude`, `openai`, `google`, `copilot`, `openrouter` (a key only, D88), `xai`, `mistral`, `deepseek`. `using` is empty when it isn't connected (the answer waits until opencode, just started, knows its services), `needs` is `claude` or `antigravity` when that program is missing, and `has` names the providers of its models (`antigravity` for a Google account's). `/api/app/accounts/connect`: `POST {"id","how": "login"|"key","key"}`, `GET` and `DELETE` → `{"id","state": "idle"|"installing"|"working"|"browser"|"done"|"failed","code","error","done","total"}`, where `installing` is Claude Code or Antigravity on its way, in bytes (D72, D76); `POST /api/app/accounts/page` opens the sign-in's page again; `POST /api/app/accounts/disconnect {"id"}` → 204. They call opencode's `/api/integration` and `/api/credential` from Go, and the window can reach neither: `GET /api/credential` returns the secrets themselves.
- `GET /api/app/local[?url=]` → `[{"url","models": [{"id","name","context","images"}]}]` (D68, D83): the OpenAI-compatible servers on this computer, whatever their port, or the one at `url`; 502 says what is wrong with it. `context` is what the model runs with. `context_guess` and `images_guess` are true when the server doesn't say. `POST` asks the server in the prefs again, keeps what it runs now, and answers the prefs. The choice is `local` in the prefs, and opencode gets it as the provider `vramless-local`. Without `url` the list also has the servers of the paired computers, with `computer` (its id) and `computer_name` (D84); their `url` is the address on that computer.
- `/api/app/github/connect`: `POST`, `GET` and `DELETE` in the same way, with the one-time `code` to type at GitHub; it installs `gh` first when there is none. `POST /api/app/openrouter` connects OpenRouter for the stack, whose key goes to SSM.
- **OpenRouter in the app** (D88) is opencode's own `openrouter` provider, without a stack. `OPENCODE_CONFIG_CONTENT` turns it off (`disabled_providers`) until it is connected, and then sets its `baseURL` to the app's `/api/openrouter`, `options.provider` to `{"zdr": true, "data_collection": "deny"}` and the header `X-Vramless-Key` from `VRAMLESS_RELAY_KEY`, the key made at each start for opencode's calls to the app (the one for a paired computer's model, D84). `/api/openrouter/{chat/completions,responses,messages}` (`POST`) and `/api/openrouter/{models,models/user,key}` (`GET`) pass on to `https://openrouter.ai/api/v1` with `Authorization`, `Content-Type` and `Accept` only, no `User-Agent`, and set both rules in the body, whatever it said. Nothing is kept or logged.
- `GET /api/app/openrouter/models` → `{"models": [{"id","name","by","brand","in","out"}], "private": ["<model id>"]}`: the models the app proposes, the first one first, with USD per 1M tokens of the typical zero-retention provider, and every model that such a provider takes. From OpenRouter's public list, at most an hour old. Without the list the models have no prices and `private` is empty.
- `GET /api/app/plans[?fresh]` → `{"claude": {"plan","limits": [{"id": "session"|"week"|"week-opus"|"week-sonnet","used": <percent>,"resets"}]} | null}` (D89): asked of Claude Code with its `get_usage` control request, without a message, at most once a minute.
- `POST /api/app/setup/remove {"weights": bool, "forget": bool}` → 202: `vramless down --remove`, or `--purge` with the weights. With `forget` the stack leaves `config.yaml` too, once nothing is left in AWS (D80). `POST /api/app/erase` → 204, minutes later: that with the weights for every stack in `config.yaml`, then the config, the prefs, the usage, the pairings and the stacks' folders on this computer (D79). A team with other members is left, not deleted. When something can't be deleted from AWS it answers 409 and forgets nothing. It is never for a paired computer. `POST /api/app/command` installs the `vramless` command. `GET /api/app/update` → `{"version","url","install","state","done","total","problem"}` when GitHub has a newer release, asked at most every 12 hours; `install` says that the app can put it in its own place, and `state` is `downloading`, `installing`, `installed` or `failed`. `POST` → 202 does that, and `POST {"restart": true}` → 204 then closes this version and opens the new one (D60).
- `GET /api/app/scores[?fresh]` → `Scores`; `GET /api/app/usage?days=1..90` → `Usage`; `GET /api/app/account` → `Account`.
- `GET /api/app/git?dir=…&dir=…` → for each folder `{"branch","detached","default","copy","gone","add","del","copies"}`; `POST /api/app/copy {"folder","name"}` → `{"directory","from","stale"}`, a git worktree without a branch at the latest `origin/<default>`; `stale` says why it may not be the latest. `POST /api/app/fetch {"folder"}` → 204 gets that branch ahead of time.
- `GET /api/app/copies` → `[{"dir","bytes"}]`, the tasks' copies on the disk. `POST {"remove": ["<dir>"]}` → `{"removed","bytes","kept": [{"dir","why"}]}` deletes those whose work is safe in the repository, and leaves `<dir>.gone.json` with the branch and the commits; `gone` above says so. `POST {"restore": "<dir>"}` → 204 makes one again (D62).
- `DELETE /api/app/task {"id","force"}` → 204: the task, its subagents and its copy are gone (D86). `{"why"}` when work is only in the copy: nothing was deleted, and `force` deletes that too. A copy that another task is in stays. A task that works is refused with 409.
- `POST /api/app/branch {"folder","command"}` → `{"ok"}`: whether the agent may run a command that only makes the first branch of an untouched copy. With `{"folder","name"}` → `{"branch"}`: a copy with changes and no branch gets `task/<name>`. `GET /api/app/changes?dir=…` → `[{"file","patch","additions","deletions"}]`; a patch over 256 KB is empty. Both count a copy from the commit where its task started, and a project's folder from where its branch left the default one, or from its last commit on the default branch.
- A call under `/api/app/` or `/api/oc/` that takes a second or more is a line in the log, with its path and its time only.
- `GET /api/app/github[?fresh]` → `{"repos","prs","issues","problem"}`, read with the person's own `gh`; `POST /api/app/github/pr {"folder","title","body"}` → `{"n","url"}` commits the folder's changes, pushes its branch (a new one when it is on the default branch) and opens the pull request, and refuses when a new file looks like a secret; `POST /api/app/github/merge {"folder","n"}`; `POST /api/app/github/ready {"folder","n"}` marks a draft as ready for review. A pull request's `checks` are `{"name","state": "pass"|"fail"|"pending","how": "running"|"queued"|"skipped"|"cancelled","workflow","url","started","done"}`, the latest run of each. `GET /api/app/github/pull?folder=&n=` reads one pull request again, which the page does every 10 seconds while the checks on screen run. `POST /api/app/github/edit {"folder","n","title","body","was": {"title","body"}}` → 204 changes its text, or 412 when GitHub no longer has `was` (D105).
- `GET /api/app/watch` → `[{"task","n","url","merge","state","note"}]`: the pull requests that the app looks after (D95); `state` is `watching`, `working`, `asks` or `stuck`. `PUT /api/app/watch` `{"task","n","on","merge"}` turns the switches, and answers the same. The same again for one that is `stuck` tries once more. They are kept in `~/.vramless/watch.json`.
- `GET /api/app/github/pulls?dir=<project>` → `[{"n","title","url","state","draft","branch","into"}]`, the project's latest 500 pull requests, open or not, for `#` in a message (D63).
- `POST /api/app/folder` → `{"folder"}`, the system's folder dialog (501 where there is none); `POST /api/app/open {"url"}` opens a web page (`http` or `https`, without a user name in it) in the browser, and nothing else.
- `GET /api/app/rules?folder=<project>&dir=<the task's folder>[&all=1]` → `{"names","text"}`: the project's instructions that the agent won't read by itself (D93), empty without any. `all=1` is for an agent that doesn't know `CLAUDE.md`. The window sends the text to a new task as a note.
- `POST /api/app/show` `{"dir","path"[,"reveal":true]}` → `{"url","kind"}`: where the window finds a file that the agent in `dir` shows (D94); `kind` is `image`, `video` or `page`. `reveal` opens its folder instead. The address, `/api/app/shown/<signature>/<path>`, needs no cookie, and what it sends has a policy of its own: no network, and nothing of the app's.
- `POST /api/app/skills` → `{"names"}`: `{"name","description","text"}` writes a new skill in `~/.agents/skills`, `{"folder"}` copies the skill of a folder there, or those under it or under its `skills`; a name that is taken is a 409. `{"show": "<path of a SKILL.md>"}` → 204 opens the file manager at it. The list itself is opencode's (`GET /api/oc/skill`) (D64).
- **Questions** (D92) are opencode's forms: `GET /api/oc/form` lists those that wait, `POST /api/oc/session/{id}/form/{id}/reply` `{"answer": {"<field>": value}}` answers one, and `DELETE /api/oc/session/{id}/form/{id}?message=` skips it. The overview counts them as `needs-you`. Antigravity's tasks have none.
- **The app's own skills** (D87) are written to `~/.vramless/skills` at each start. opencode gets the folder as `skills.paths` in `OPENCODE_CONFIG_CONTENT`, unless the person has a skill named `delegate` in their home or in a project of the list. `GET /api/oc/agent` says whether the helper is there, and with which model, before a message with `/delegate` goes out.
- `git` and `gh` run only in the person's projects and in the copies the app made, without a shell.
- `/api/oc/<path>` → opencode's `/api/<path>`, with opencode's password added and the cookie removed. Only what the interface uses is let through (a list of methods and paths in the package); anything else gets 404. `GET /api/oc/event` is a stream (SSE) and isn't buffered.
- **The person's own commands** (D98): `POST /api/oc/session/{id}/shell` `{"command"}` → 204 once it runs, and not when it ends, as opencode's own call would. `GET /api/oc/shell/{id}/output?cursor=` is what it said so far, and `DELETE /api/oc/shell/{id}` stops it. The events are opencode's `session.shell.started` and `session.shell.ended`. Antigravity's tasks answer 409.
- **Messages sent while the agent works** (D99): `POST /api/oc/session/{id}/prompt` takes opencode's `delivery`: `"steer"` (before the agent's next step, and the default) or `"queue"` (after its work, one at a time). `GET /api/oc/session/{id}/inbox` lists what it hasn't read, `PATCH /api/oc/session/{id}/inbox/{id}` `{"delivery"}` changes when it does, and `DELETE` takes one back. The events are opencode's `session.inbox.enqueued`, `.delivery.changed`, `.delivered` and `.cancelled`.
- **What to write next** (D100): `POST /api/oc/session/{id}/generate` `{"prompt"}` → `{"data":{"text",…}}` is opencode's own call. It asks the task's model about the conversation and changes nothing in it.
- **Antigravity's tasks** (`internal/antigravity`, D76) have the same calls under `/api/oc/`, and never reach opencode. An id that starts with `agy_` is one of them, and so is a new session whose model has the provider `antigravity`. `GET /api/oc/session`, `/session/active`, `/permission/request` and `/model` answer with both agents' lists, and `/event` with both agents' events, in opencode's shapes. Two fields are new in a permission request: `scope: "task"` when "always" holds for that task only, and `choices: [{"id","name"}]` with `action: "question"`, whose reply has the id of a choice as its `decision`. A model of the other agent, `revert` and `compact` get 409.
- `~/.vramless/antigravity/` (owner only) has a file for each of these tasks, `agy_<id>.json`, with its messages, and `account.json`: whether the account is connected, and its models. No sign-in is in it.
- `agy` runs as `agy acp`, which speaks the Agent Client Protocol: JSON-RPC, a line each, over its standard input and output (`internal/acp`). It starts when it is first needed, says that its client is `vramless`, and ends with the app.
- opencode gets a random `OPENCODE_SERVER_PASSWORD`, and the environment `vramless up` would give it (the API key and the model) when the stack is deployed. Neither is ever logged, written or sent to the window. When the first start of the GPU makes them, opencode restarts with them once no task is working.
- A session the app makes carries `metadata.vramless` = `{"issue","pr","active"}`; `active` keeps a task whose pull request is merged out of the settled ones. A settled task is an archived session of opencode. opencode names its session in `X-Opencode-Session`, which the gateway counts usage by, so a task's cost is a `cost --by session` group.

### Another computer (`internal/remote`, from Phase 11H)

The window always talks to the server of its own computer. When it shows another one, that server (the guest) passes the calls on to the host's, over a line with a key on both sides (D70, D73).

- **`~/.vramless/host.json`** (owner only) is this computer's key and the computers it is paired with: `{"private","on","guests": [{"name","key","addresses","seen"}],"hosts": [the same],"active": "<id>"}`. `on` lets others in, `active` is the host that the window shows. An id is the first 8 bytes of the public key's SHA-256, in hex. A file that can't be read is an error, never replaced. The app and `vramless host` both write it: each holds `host.json.lock`, an empty file, from its read to its write.
- **The line** is TLS 1.3 with an Ed25519 key on each side. The host listens on port 47821 of this computer's private addresses only (10/8, 172.16/12, 192.168/16, IPv6's fc00::/7, and 100.64/10 on a private network's own interface), leaves out the networks that are only inside it (those of WSL, Hyper-V, Docker, VirtualBox, VMware and the like), and refuses a caller from any other.
- **Pairing**: `POST /pair` on that line. The code is 16 letters and digits, for one computer, ten minutes and five tries. Each side sends an HMAC, under the code, of both public keys and of the TLS connection's exported key (`EXPORTER-vramless-pairing`), so a computer in the middle can't pass it on.
- **A paired computer** reaches `/hello` (the name, the version, a page to open) and the calls under `/api/`, and none of these, which belong to the computer the window is on: `hosts`, `hosts/pair`, `hosts/use`, `host`, `update`, `command`, `open`, `notify`, `folder`, `window` and `end`.
- `GET /api/app/hosts[?look]` → `{"name","version","active","state": "connected"|"connecting"|"unpaired","older": "here"|"there","hosts": [{"id","name","state","version","older"}]}`; `version` is this computer's, and `older` the one that needs an update; `look` asks each host whether it is there. `DELETE {"id"}` ends a pairing. `POST /api/app/hosts/pair {"address","code"}` → `{"id","name"}`. `POST /api/app/hosts/use {"id"}` → 204 shows that computer, or this one with an empty id.
- `GET` and `PUT /api/app/host` → `{"on","name","addresses","ways": [{"address","anywhere"}],"code","until","paired": [{"id","name","seen","here"}],"problem","at_login"}`; the `PUT` is one of `{"on": bool}`, `{"at_login": bool}` (D97: only while `on`; null where the system can't), `{"code": true}` for a new code, and `{"remove": "<id>"}`, which cuts that computer's connections at once. `ways` are the addresses to give to a person: at home, or `anywhere` over Tailscale (D103).
- **A model of the host's for the guest's own tasks** (D84), whatever the window shows. The guest's opencode calls `POST /api/model/v1/chat/completions` of its own app, with a key made at each start that only this call takes (`VRAMLESS_COMPUTER_KEY`, in opencode's environment). The app passes the request on to the computer that `local` in the prefs names: `POST /api/app/models/chat?url=<the server's address there>`, without the key and with only the content type and `Accept`. `GET /api/app/models` lists the host's servers. The host answers these two for paired computers only, for a server on itself or the one its person chose, and never for one that it borrows. Errors have the OpenAI API's form, `{"error": {"message","type"}}`. The line is one of its own, and ends three minutes after the last request.
- **Every computer in one sidebar** (D85). `GET /api/app/overview` → `{"home","projects": ["<path>"],"tasks": [{"id","title","project","state": "idle"|"running"|"needs-you","updated","model"}]}`: this computer's projects and the latest 200 tasks in them that aren't settled. A paired computer may ask for it. `GET /api/app/others[?id=]` belongs to the window's own computer: the overview of a paired one with `"state": "connected"|"connecting"|"unpaired"|"older"`, or without `id` this computer's own. The window asks for each computer that it doesn't show, about every four seconds. Opening a task or a project elsewhere calls `hosts/use` and loads the page again. What was being typed, the open terminals and the sidebar outlive that in the page's `sessionStorage`.
- `GET /api/app/folders?dir=…` → `{"dir","parent","folders": [{"name","path","git"}],"drives"}`, from the person's home without `dir`.
- **A host is trusted less than the window's own server.** Its answers are data: JSON or events, anything else becomes plain text, and it sets no cookie or security header. The page refuses a path that an id of the host's would lead elsewhere. Every call of the page names the computer it was loaded for in `X-Vramless-Computer` (an id, or `here`): once the window shows another one, it gets 409 `{"error","moved": true}` and loads again.
- A call that can't reach the host answers 502 `{"error","away": true}`, and the window waits for the line.
- **A page to open**, such as a sign-in's, reaches the window's computer through `/hello`. It opens only an `https` page, and only one for each sign-in that the person started there, within 20 minutes. Signing in to AWS or OpenRouter, and an account whose sign-in comes back to a port of the host, answer 409: they are done at the host.
- **`~/.vramless/running.json`** (owner only) is `{"pid","url","key","version"}` while this computer lets others in. An app opened then shows that server, once `GET /running?ask=<random>` has proved with an HMAC that it knows the key: `GET /api/app/window` stays open as long as its window does. `POST /api/app/end` → 204 has an older server make room for a newer one, or 409 while a task works or a window shows it.
- **The tray icon** (D74) is there while this computer lets others in or watches a pull request (D95), on Windows next to the clock, on macOS in the menu bar, and on Linux in the desktop's tray. Its menu says who is connected, and has "Open Vramless" and "Turn off". Open brings the app's window to the front, or starts one: `/api/app/window` sends the line `front` to a window of another process. Turn off is the settings' switch; when a task works and there is no window, one opens first and keeps the server.
- **`vramless host`** is the server without a window. `--install` runs it from sign-in to sign-out: `com.vramless.host` in launchd, `vramless-host.service` in systemd, `Vramless\host` in Task Scheduler, with the log in `~/.vramless/host.log`.

### opencode provider block

`vramless up` merges this block into opencode's config. It backs the file up first and never writes the key itself. The model's `name` is `<catalog id> (Vramless)`, and its `limit` holds the catalog's `context` and `max_output` (`output`). Its `modalities` say whether it reads pictures (the catalog's `images`, and `no_images` for a frontier model): without that opencode leaves a picture out. A model without a `context` gets no `limit`; opencode then asks for 32,000 output tokens, which a server with less context refuses.

`vramless up` selects the model for the opencode it starts, without changing the default in any file, with `OPENCODE_CONFIG_CONTENT={"model":"vramless/<served_name>"}` in that process: opencode 2.3.2 merges it over its global and project config (merged into an `OPENCODE_CONFIG_CONTENT` the shell already has).

With `hybrid` on (Phase 10B), the block lists the hybrid model too, `vramless/<hybrid>` named `<hybrid> via <provider> (Vramless)`, the provider as `OpenRouter`, `Bedrock` or the API's name, with the `context` and `max_output` of its catalog entry (or its `apis` entry), and `OPENCODE_CONFIG_CONTENT` also sets the plan agent's model: `{"model":"vramless/<served_name>","agent":{"plan":{"model":"vramless/vramless/<hybrid>"}}}` (opencode's `<provider>/<model>`, like the default model; the first draft wrote `vramless/<hybrid>`, which names no model of the block). The default (build) agent keeps the GPU's model. Phase 10B checks this shape against opencode's published schema and records the version it was tested with; an opencode whose agents can't take their own model gets the GPU's model for every agent, and `up` says so.

Checked in Phase 10B (2026-12-16): the published schema has `model` in every agent's config under `agent`, which it marks deprecated in favour of `agents`, like `provider`, and still accepts; opencode 2.5.1 (`opencode debug agents`) resolves the plan agent's model to `vramless/<hybrid>` of the block. `internal/opencode.AgentModelsSince` is that version: an older 2.x gets neither the hybrid model in the block nor the plan agent's model, and `up` says to run `opencode upgrade`.

opencode 2.x resolves `{env:VRAMLESS_API_KEY}` in its background service, which keeps the environment it was started with. A service started without the key sends none (401): run `opencode --standalone`, or `opencode service restart` from a shell that has it. `vramless up` avoids this for the user: it reads the key from SSM and starts `opencode --standalone` with `VRAMLESS_API_KEY` set in that process only, never in a file.

Checked in Phase 5 against the published schema, https://opencode.ai/config.json (opencode 2.x): `provider` with `npm`, `options` and `models` is valid but marked deprecated. Its replacement, `providers` (`package`, `settings`), exists, but nothing says which `package` value means "OpenAI-compatible", so the block stays on the legacy shape until that is documented. A real opencode (2.3.2) loads the legacy shape and completes a tool-using task through it (docs/live-checks.md). `vramless opencode configure` writes it only for opencode 2.x (`internal/opencode.SupportedMajor`); for another major version, or a file with comments, it prints the block instead of editing the file. Re-check the schema when opencode removes `provider`.

```json
{ "provider": { "vramless": {
    "name": "Vramless (your AWS)",
    "npm": "@ai-sdk/openai-compatible",
    "options": { "baseURL": "http://127.0.0.1:4141/v1", "apiKey": "{env:VRAMLESS_API_KEY}" },
    "models": { "vramless/qwen4-35b": { "name": "qwen4-35b (Vramless)",
      "limit": { "context": "<catalog context>", "output": "<catalog max_output>" } } } } } }
```

---

## In the AWS console (the person)

These steps can't be done by an agent, and some take days:

- [x] **GPU Spot quota** in ca-central-1: Service Quotas → EC2 → *All G and VT Spot Instance Requests*. It is 32 vCPUs since December 2026. A terminating instance still counts against it, so with less than twice the largest type (g7e.4xlarge, 16 vCPUs) a wake soon after the GPU stops can't launch until the old instance is gone (Phase 9, live check 4).
- [ ] The same quota in a US region, for Phases 11B and 12B: 8 vCPUs granted in us-east-1 and us-east-2, enough for one 2xlarge at a time; 16 and 32 asked on 2026-12-24, still open.
- [ ] AWS Budget at $50/month with alerts at 50/80/100 %, and the `vramless:stack` cost allocation tag activated.
- [x] An IAM Identity Center user with MFA, and an AWS CLI profile for it.

No Bedrock request is needed for the default frontier model or its backups (D23). AWS declined one for Claude Sonnet 5.5 on 2026-12-13.

---

## Releases

| Release | Date | What it added | Phases |
|---|---|---|---|
| **v0.1** | 2026-12-18 | Solo, hybrid and frontier-only modes on macOS and Linux; Homebrew; vramless.com | up to 11 |
| **v0.2** | 2026-12-18 | Windows, with Scoop | 11C |
| **v0.3** | 2026-12-19 | One stack on several computers; then the Premium tier, the tier picker, and desktop notifications on macOS and Linux (v0.3.2) | 11D, 12A, 10C |
| **v0.5** | 2026-12-24 to 2026-12-27 | Team mode, Muse Glimmer 1.5 and one coding score (v0.5.0); the team questions (v0.5.1); a GPU of one's own (v0.5.2); US regions and `vramless scores` (v0.5.3); Kimi K2.5 and GLM 5 removed (v0.5.4); Muse Glimmer 1.5 on Team, and at 512K on Premium (v0.5.5); on Budget, and each model's measured speed (v0.5.6); a faster Glimmer for teams, and `init` asks for the region of any stack that isn't in AWS (v0.5.7); notifications on Windows (v0.5.8). v0.4 was skipped | 12, 12B, 11B, 13, 11E |
| **v0.6** | 2026-12-30 | The desktop app for macOS, Windows and Linux, with its installers (v0.6.0) | 11F |
| **v0.8** | 2026-12-30 | The app with the AI accounts a person has (Claude, OpenAI, GitHub Copilot, Google), their own hardware, and helpers; the app on another computer, with an icon in the tray; and the app without a GPU (v0.8.0); the Mac app opens with its logo, then with a window that is ready (v0.8.1, D77); a new task is written at the bottom of the window, and the settings can start over or delete everything (v0.8.2, D78, D79); a deletion from AWS asks once and forgets the GPU's settings unless they are saved (v0.8.3, D80); the gateway says when the AWS sign-in has ended and goes on by itself after the next one (v0.8.4, D81); one dark look, and the person's model server is found on any port and used with the context it runs with (v0.8.5, D82, D83); the model of a paired computer answers for the projects here (v0.8.6, D84); one sidebar has the projects of every paired computer (v0.8.7, D85). v0.7 was skipped | 11G, 11H, 11I, 11J |
| **v0.9** | 2026-12-31 | The panel shows the work of each subagent as it happens, and a settled task can be deleted (D86); with `/delegate` the task's model leads helpers and reviews what they did (D87) (v0.9.0); the gateway's Linux service works with any config folder, is tested on a real systemd and says what is missing, and `init` checks the CPU model against its own quota (v0.9.1); OpenRouter in the app, for when a plan runs out or on its own, and the Claude plan's session and weekly usage (D88, D89) (v0.9.2). | |
| **v0.10** | 2027-01-01 | For everyday work: the agent's questions are buttons (D92), a project's `CLAUDE.md` is followed in full (D93), an answer shows pictures, videos and pages (D94), and the app watches a pull request, has the agent fix it and can merge it (D95) (v0.10.0); the Windows programs say their name and version and hide no task (D96), starting at login is a switch of its own (D97), only addresses that another computer can reach are shown, each subagent has its model under its line, a message that begins with `! ` runs a command (D98), and any part of an answer can be copied while more comes in (v0.10.1); a message sent while the agent works waits, and can be steered (D99), and Tab writes a suggested next message (D100) (v0.10.2); no terminal opens on Windows when the app or the gateway starts, and a file that an antivirus holds is named (D101) (v0.10.3); a connection that fails says why (D103), typing draws only the message box (D104), a pull request is edited in the app and its checks have a box (D105), and a GPU that was never started says so (D106) (v0.10.4). Next, in v0.10.x: signed installers, and fixes from the first people who install it | 11L |
| **v1.0** | planned | The app is solid for one person or a small team (D65): someone new installs it, signs in and finishes a task without help, on each system. With faster cold starts, evals, docs generated from result files, dashboards, and the launch | 14–17 |
| **Later** | no date | Scale mode with its benchmarks | 13A, 13B |

A release is a tag `vX.Y.Z` on `main`, pushed only when the person asks. `release.yml` tests, builds, publishes the archives and updates Homebrew, Scoop and the WinGet pull request. After it, check that the release has its 20 files (13 until v0.5.8; the installers came with Phase 11F), that `checksums.txt` matches, and that the program reports the version.

---

## Phases

### Phase 0 — Repository skeleton and region check

**Goal:** a repo agents can work in, plus a script that proves the region and models are usable.

**Changes**
- `go.mod`, `cmd/vramless/main.go` (cobra root, `version`), `cmd/vramless-agent/main.go` (prints its version).
- `Makefile`: `build`, `lint`, `test`, `cloud-leaks` (lists resources tagged `vramless:managed=true` across EC2, ASG, S3, SSM and Logs), `docs` (refreshes the copies in `docs/architecture/`).
- `.golangci.yml`, `.github/workflows/ci.yml` (lint + test + build), `LICENSE` (Apache-2.0), `README.md` (pitch + "under construction"), `CODEOWNERS`.
- `docs/architecture/` holding a copy of VRAMLESS.md, PLAN.md and the diagrams (since 2026-12-24 the images are in `docs/diagrams/`, shown by its README.md); empty `docs/live-checks.md` and `docs/spend.md`.
- `scripts/preflight.sh`: in the given region, prints:
  - instance type offerings per AZ for g7e.2xlarge, g7e.4xlarge, g6.xlarge, the `budget-gpu` and `premium-gpu` profiles' types (g6.4xlarge, gr6.4xlarge, g7.4xlarge, g7.2xlarge), g5.xlarge and m7i.xlarge;
  - current Spot price history for those types;
  - the two quota values;
  - for the fallback (Claude Sonnet 5.5): its in-region model ID if the region has one, the geo and global inference profiles with the regions each routes to, its TPM quotas, and a one-token Converse test call through the configured routing (geo, preferring the profile that stays in the region's geography: `ca.*` over `us.*`). The model card says Bedrock serves Sonnet 5.5 through Converse, Messages and InvokeModel only, not the OpenAI-compatible endpoint, so the script doesn't probe that;
  - the Bedrock routes that keep requests in the region's geography (`ca-*` for ca-central-1): text models invocable in-region, and inference profiles whose every destination region is in that geography (read from the profile, not guessed from its prefix).

**Done when**
- [x] CI is green on the skeleton; `make build` produces both binaries.
- [x] `scripts/preflight.sh` passes shellcheck.

**🟠 Live check:** run `scripts/preflight.sh ca-central-1` and paste the output into `docs/live-checks.md`. If g7e has no ca-central-1 offering, or the fallback doesn't answer through the Canada geo profile, stop and ask the person before Phase 9.

**Cost cap:** $0.

---

### Phase 1 — Config and model catalog

**Goal:** typed, validated config and catalog that every later phase reads.

**Changes**
- `internal/config`: load and save `~/.vramless/config.yaml`, with defaults as in the contract and env overrides (`VRAMLESS_STACK`, `VRAMLESS_REGION`).
- `internal/catalog`: parse `models/catalog.yaml` and enforce the validation rules from the contract.
- `models/catalog.yaml` with `qwen4-35b`, `qwen4-35b-budget`, `dev-tiny`, and `fallbacks.sonnet` (IDs from the Bedrock model card and the Phase 0 live check; prices as placeholders until read from the Bedrock pricing page).
- `vramless models list` (table: id, status, profile, enabled, fallback).

**Done when**
- [x] Unit tests: valid catalog loads; each validation rule has a failing fixture; config round-trips; env overrides work.
- [x] `vramless models list` prints the catalog.

**Cost cap:** $0.

---

### Phase 2 — Gateway core: OpenAI API, SSE relay, backends

**Goal:** an OpenAI-compatible proxy that streams correctly, with a mock backend for tests.

**Changes**
- `internal/api`: the three endpoints. The SSE relay flushes every event immediately. A client disconnect cancels the upstream request. Request bodies are passed through, except that `stream_options.include_usage = true` is injected on streamed calls.
- `internal/backend`: `Backend` interface (`Chat(ctx, req) (Stream, error)`, `Health(ctx)`), with three implementations:
  - `mock`: configurable latency, token rate and "fail after N tokens";
  - `vllm`: any OpenAI-compatible URL, with an optional pinned SHA-256 certificate check through `VerifyPeerCertificate` and a bearer key;
  - `bedrock`: a stub that returns "not implemented" until Phase 10.
- `vramless serve --backend-url <url>` for manual testing.

**Done when**
- [x] Tests:
  - SSE events arrive byte-for-byte and in order;
  - the first event is flushed in under 50 ms after upstream sends it (mock);
  - client disconnect cancels upstream within 1 s;
  - non-streaming responses pass through unchanged;
  - a pinned cert mismatch is refused;
  - tool-call deltas are untouched.
- [x] `go test -race ./...` is green; `internal/api` coverage is at least 70 %.

**Cost cap:** $0.

---

### Phase 3 — Router, backend state and retry rules

**Goal:** the request logic from the flow view, fully testable without AWS.

**Changes**
- `internal/auth`, the solo key (step ① of the flow view): every `/v1/*` request needs `Authorization: Bearer <key>` matching `VRAMLESS_API_KEY`, compared in constant time. A missing or wrong key gets 401 with the OpenAI error JSON and reaches no backend, and `vramless serve` refuses to start without the key. Without the check, any program on the laptop could use the gateway, and so could a web page open in the browser: a page can POST to 127.0.0.1 without a CORS preflight, but it can't add the key.
- `internal/wake`:
  - a `StateSource` interface (`State() State`, `Wake(ctx)`, `Subscribe()`) with states COLD, WARMING, READY and DRAINING;
  - a `fake` implementation for tests.
- `internal/router`:
  - chooses the backend from the model name and the state;
  - applies the cold policy (`wait` queues requests until READY or `wait_timeout`, sending an SSE comment every 15 s on streams; `error` returns 503 + `Retry-After`; `fallback` uses the fallback backend);
  - issues exactly one `Wake` per cold period;
  - if a stream breaks **before** the first token it retries on the fallback; **after** the first token it sends an error event and closes;
  - sends overflow to the fallback when `inflight >= max_concurrency` (if enabled).
- Response headers from the contract.
- `vramless serve` refuses to start without `VRAMLESS_API_KEY`. Until Phase 8 it treats `--backend-url` as always READY (`wake.Static`), and until Phase 10 it has no fallback backend, because the Bedrock stub would turn every overflow or retry into a 501.

**Done when**
- [x] One test per branch of the flow view, listed in `docs/flow-tests.md`: missing or wrong key (401), warm path, cold+wait, cold+error, cold+fallback, draining, break before first token, break after first token, overload, and one wake for N concurrent cold requests.
- [x] Race detector is clean under 100 concurrent cold requests.

**Cost cap:** $0.

---

### Phase 4 — Usage meter, cost basics and telemetry

**Goal:** every request is recorded and the gateway is observable.

**Changes**
- `internal/meter`:
  - a SQLite store at `~/.vramless/usage.db` with table `requests` (ts, stack, model, backend, prompt_tokens, completion_tokens, ttft_ms, duration_ms, status, session_id, cold_wait_ms; from Phase 10, schema 2, also cache_read_tokens, cache_write_tokens and fallback_reason);
  - table `uptime` (instance_id, type, az, start, end, spot_price);
  - sessions computed from `session_gap` or the `X-Vramless-Session` header.
- `vramless cost` (Bedrock token cost from catalog prices; GPU cost from the `uptime` table, which stays empty until Phase 8).
- `internal/telemetry`:
  - slog JSON logs;
  - Prometheus `/metrics` (requests, TTFT histogram, tokens/s, fallback count by reason, cold-wait histogram);
  - OTel tracing with an OTLP exporter, off by default, one span per request.

**Done when**
- [x] Tests:
  - usage rows are written for streamed and non-streamed requests and for errors;
  - session grouping;
  - `vramless cost --json` output is stable (golden file).
- [x] `/metrics` exposes the listed series (test scrapes them).

**Cost cap:** $0.

---

### Phase 5 — opencode integration and local end-to-end

**Goal:** opencode works end to end against `vramless serve` with a local CPU model.

**Changes**
- `internal/opencode`: find opencode's global config (and the project `opencode.json` with `--project`); back it up; merge the provider block from the contract; idempotent. Detect the opencode version and fail with a clear message if the schema differs.
- `vramless opencode configure` (temporary; folded into `up` in Phase 8).
- `deploy/dev/docker-compose.yml`: vLLM CPU image serving `dev-tiny`. `docs/development.md` documents llama.cpp server or Ollama as a substitute on machines where vLLM CPU doesn't run; the gateway only needs an OpenAI-compatible URL.
- `make e2e-local`: starts compose and the gateway, sends a chat request that includes a tool definition, and checks for a well-formed tool call.

**Done when**
- [x] Unit tests for merge, idempotency and backup (fixtures for an empty config, a config with existing providers, and a config that already has vramless).
- [x] `make e2e-local` passes in CI (Linux runner) or is skipped there with a reason recorded in the PR.
- [x] Gateway overhead measured with the mock backend and committed to `bench/results/gateway-overhead-<date>.json`.

**🟠 Live check (laptop only):** opencode, configured only by `vramless opencode configure`, completes "read README.md and add a line" through the gateway.

**Cost cap:** $0.

---

### Phase 6 — Terraform module for solo mode

**Goal:** the complete solo stack as code, validated without deploying.

**Changes:** `deploy/terraform/solo/`
- **Network:** VPC 10.42.0.0/16; one public subnet per available AZ (up to 3); IGW; route table; S3 gateway endpoint. **No NAT gateway.**
- **Security group** `vramless-<stack>-gpu`: inbound 443 from `var.client_cidr` (Phase 8: only when it is set); outbound 443 to 0.0.0.0/0.
- **Launch template:**
  - AMI from an SSM public parameter (variable per profile: AL2023 for `cpu`, AWS Deep Learning Base GPU AMI for GPU profiles);
  - IMDSv2 required with hop limit 2; no key pair; encrypted gp3 root volume sized from the profile;
  - user data that installs the agent from a URL or S3 object and starts the vLLM container with the catalog args.
- **Auto Scaling group:** min 0, max 1, desired 0; mixed instances policy from the profile; `capacity-optimized-prioritized` Spot; capacity rebalancing on; all subnets.
- **IAM instance profile**, scoped by tag and ARN:
  - read the models prefix, and write it for the mirror;
  - `ssm:GetParameter` on `/vramless/<stack>/*` and `ssm:PutParameter` on the cert parameter;
  - write logs to its own log group;
  - `autoscaling:SetDesiredCapacity` on its own ASG only.
- **Storage and alerts:** S3 bucket (public access blocked, SSE-S3, abort-incomplete-multipart lifecycle); CloudWatch log group (7 days); optional Budget.
- **Outputs:** ASG name, SG id, bucket, log group, region.
- **Optional `chaos.tf`** (variable `enable_chaos`): an FIS experiment template with `aws:ec2:send-spot-instance-interruptions` targeting the stack tag.

**Done when**
- [x] `terraform fmt -check`, `terraform validate`, tflint and checkov pass in CI (skips justified inline).
- [x] `terraform plan` against a mock provider config, or a plan-only test, shows no NAT gateway, no load balancer and no EIP (test asserts on the plan JSON).

**🟠 Live check:** `terraform apply` with `desired=0` in ca-central-1, check the resources in the console, then `destroy`. Cost about $0.

**Cost cap:** $1.

---

### Phase 7 — vramless-agent

**Goal:** the program on the GPU instance, tested against fakes.

**Changes**
- `internal/agent` + `cmd/vramless-agent`:
  - **Boot:** generate a self-signed ECDSA cert; put its SHA-256 in SSM; read the API key from SSM; record boot timestamps.
  - **TLS reverse proxy** :443 → 127.0.0.1:8000 with the bearer check; `/healthz` per the contract; `/agent/metrics`.
  - **Idle timer:** no proxied request for `idle_timeout` and in-flight = 0 → `SetDesiredCapacity(0)` on its ASG (name read from the instance tags). Also enforces `max_uptime`.
  - **Spot watcher:** polls IMDSv2 `spot/instance-action` every 5 s → state `draining`; new requests get 503 + `X-Vramless-State: draining`; in-flight requests finish.
  - **Mirror:** if `s3://…/models/<repo>/<revision>/` is missing, download from Hugging Face and upload it, then signal ready for vLLM to start.
  - **systemd** unit and a log shipping setup (Docker `awslogs` driver for vLLM, agent logs to the same log group).
- Release artefact: a static linux/amd64 agent binary uploaded by the CLI to the models bucket at `up` time.

**Done when**
- [x] Tests with a fake IMDS server, fake ASG and fake SSM:
  - idle timer fires exactly once and not while requests are in flight;
  - `max_uptime` fires;
  - a Spot notice moves the agent to draining and in-flight requests complete;
  - bad key → 401;
  - mirror is skipped when the objects exist.

**Cost cap:** $0.

---

### Phase 8 — `vramless up / down / status` on a CPU instance

**Goal:** `vramless up` creates the stack, wakes it and opens opencode on `dev-tiny` in AWS; `vramless down`, or idleness, takes it back to zero.

**Changes**
- `internal/tf`: install pinned Terraform with hc-install into `~/.vramless/bin` if it's missing; run it through terraform-exec; keep state in `~/.vramless/stacks/<stack>/` (from Phase 11D, in the account's state bucket).
- `internal/awsx`:
  - preflight (credentials, region, quota, offerings);
  - API key → SSM SecureString;
  - SG /32 updater (IP from `https://checkip.amazonaws.com`; checked every 60 s; revoke the old rule);
  - discovery of the instance IP through the ASG.
- `internal/wake/asg`: the `StateSource` for solo mode: `SetDesiredCapacity(1)` and polling the agent's `/healthz` every 2 s.
- **Commands** (Contracts: CLI):
  - `vramless up`: preflight → cost notice → apply → upload the agent → mirror the weights to S3 if they aren't there (a short-lived CPU instance from the same ASG template; the weights are there when the revision's `.complete` lists a file for each of the model's `files`, so another quantization of a mirrored repository is copied too, and afterwards the group gets back its overrides as they were) → configure opencode → install and start the gateway as a user service (launchd on macOS, systemd user unit on Linux) → wake the GPU → open opencode. Run again, it skips what already exists. Before it applies anything, it refuses a stack whose instance group is in AWS but not in this machine's Terraform state (another machine ran `up` for a stack of the same name; applying would fail on the role, log group and parameters that exist, after creating a second network): the error says to run `up` there, or to give this machine a stack of its own with `VRAMLESS_STACK`;
  - `down [--remove] [--purge]`, `status`, and the hidden `logs`.
- A user service can't inherit the shell's environment, so `serve` reads the key from SSM when `VRAMLESS_API_KEY` is unset.
- `up` opens opencode on the Vramless model without changing the user's default model unasked. opencode 2.3.2 takes `--model` only for `opencode run`, so find the supported way.

**Done when**
- [x] Unit tests for the SG updater (IP change → authorize new + revoke old), the ASG state source (fake AWS), and the user service files (golden files).
- [x] Unit tests: `serve` takes the key from a fake SSM when the variable is unset; `up` puts it in opencode's environment and nowhere else (fake exec).
- [x] `vramless up --dry-run` prints the plan and the cost notice without applying.

**🟠 Live checks** (CPU profile, `dev-tiny`, ca-central-1):
- [x] From a clean account, `vramless up --model dev-tiny` finishes with no manual steps and opens opencode, and a streamed reply and a forced tool call (`tool_choice: required`) come back through AWS. `dev-tiny` writes tool calls out as text, so real agent tasks wait for Phase 9.
- [x] Wake from zero: the first request after idle causes exactly one scale-up and gets an answer (cold policy `wait`).
- [x] Scale to zero with the **laptop closed**: the ASG is back at 0 after `idle_timeout` (ASG activity history).
- [x] Switching networks (phone hotspot) updates the SG rule within 2 minutes.
- [x] `vramless down` leaves the ASG at 0 with the stack in place, and the next `up` reuses it.
- [x] `vramless down --remove` followed by `make cloud-leaks` shows nothing except the bucket.

**Cost cap:** $5.

---

### Phase 8B — Guided setup

**Goal:** a new user gets from install to a coding session without reading docs.

Named 8B so that the later phases keep their numbers. Branch `phase-08b-guided-setup`.

**Changes**
- `internal/ui`: prompts, step output and the headline, following Contracts: CLI output. The weights-copy progress bar that Phase 8 draws in `cmd/vramless/progress.go` (a redrawing line on a terminal, a line per ten percent elsewhere) moves here. Prompts use `github.com/charmbracelet/huh` (pure Go; the standard library has no arrow-key prompts).
- `vramless init`: the checks, then model, fallback and idle timeout, then the config file. If the GPU quota request is still pending, it says so and offers `dev-tiny` on a CPU meanwhile.
- One list of checks in `internal/awsx` (Phase 8's preflight; `scripts/preflight.sh` is the reference), used by `init`, `up` and `status`.
- Bare `vramless`, the four-command `--help`, `help --all`, and the output rules applied to `up`, `down` and `status`.
- `up` and `down` in the compact view (Contracts: CLI output), with `--verbose` for every detail. Before the first setup, `up` asks about the person's usage and shows a monthly estimate from the prices AWS gives at that moment (`internal/pricing`). `go run ./internal/ui/preview` draws the compact view with made-up steps, to see it without AWS.
- `vramless logs --follow` says a problem once instead of at every poll, and a missing log group in words (the stack isn't set up).

**Done when**
- [x] Each check has a passing and a failing unit test with fake AWS, and each failure names its fix.
- [x] Golden files for bare `vramless`, the headline's plain fallback, `--help` (four commands) and the config a flags-only `init` writes.
- [x] `init` without a terminal and without a needed flag fails and names the flag.

**🟠 Live check:** someone who isn't the author goes from install to a reply inside opencode using only what the CLI prints.

**Cost cap:** $2.

---

### Phase 9 — Qwen4 35B-A3B on a GPU Spot instance

**Goal:** the real model on a g7e Spot GPU in ca-central-1, used from opencode, with the cold start measured.

**Needs:** the GPU Spot quota.

**Changes**
- GPU profile `rtxpro6000-96g` wired end to end:
  - GPU AMI parameter; Docker with `--gpus all`;
  - the vLLM image pinned by digest (`vllm/vllm-openai:qwen4` or a nightly ≥ 0.36);
  - catalog args including `--load-format runai_streamer` reading the S3 prefix with the instance role.
  - A GPU's vLLM gets `VLLM_ENGINE_READY_TIMEOUT_S=3600`: a first start can compile kernels for longer than vLLM's 600 s (the recipe's known issues). The agent's boot timeout still applies.
- Measure the context `qwen4-35b` serves and set its `context` and `max_output` in the catalog, so opencode is told its limits.
  - The context is measured by `go run ./bench/context -stack <stack> -write` with the model up: vLLM's `--max-model-len auto` takes the largest context the GPU's cache holds and reports it in `/v1/models`; the tool writes `bench/results/context-<model>-<date>.json` and the catalog.
- Boot timeline: the agent fills `boot.launch/agent/image/weights/ready`, and the gateway logs the cold wait the user saw. The `GPU state` line of a GPU turning READY carries the instance, type and zone, and `boot_s`: each boot step in seconds after the launch; each request's line has its `cold_wait_ms`.
- Spot price lookup (`internal/pricing` from Phase 8B; `DescribeSpotPriceHistory` for the actual type and AZ), written into the `uptime` table, so `vramless cost` now includes GPU cost. A row gets the price in effect at its instance's launch, looked up once per instance; without one it stays NULL and `cost` counts its hours as unpriced.
- `bench/coldstart`: a script that runs N wake → first token → sleep cycles and writes `bench/results/coldstart-<date>.json` (instance type, AZ, Spot price, every boot timestamp). It drives the group itself and sends the first request straight to the agent, so the gateway's wait timeout doesn't cut a long start short. Each cycle also records whether the boot copied weights (`mirrored`), the launches the group's activity shows failing after the wake (`failed_launches`), the agent's `uptime_s` before it went off, the billed time from the launch to the start of the termination, and when the instance left the group (`gone_at`). A cycle wakes the group only once the group lists no instance: a terminating one still counts against the Spot quota.
- `--budget` moved to Phase 9B. No 4-bit build of Qwen4 leaves an L4 room for the cache under vLLM, which keeps every weight on the GPU: the smallest, 4-bit experts with an FP8 n-gram table, needs about 21 GiB of the L4's 24 GB before any context. The catalog keeps `qwen4-35b-budget` unpinned, so `up --budget` refuses it and says so. What Phase 9 built for it stays: `up --budget` prints the measured context before applying, or says it isn't measured (opencode is then told no limit), and `scripts/check-budget-model.sh` measures it with the stack in `VRAMLESS_STACK` (default `dev`; two stacks' gateways would share `127.0.0.1:4141`).

**Done when**
- [x] Unit tests for the Spot price lookup (fake EC2) and the uptime → cost calculation.
- [x] Catalog entry `qwen4-35b` has its revision and image digest pinned.

**🟠 Live checks**
- [x] opencode completes three real tasks on a small repo with `qwen4-35b` and tool calls working: a multi-file edit, writing tests, and a refactor.
- [ ] `bench/results/coldstart-<date>.json` has at least 5 cold starts with the full breakdown.
- [x] Scale to zero on GPU: GPU minutes billed match the agent's uptime within 2 minutes per cycle.
- [x] No Hugging Face traffic on boots after the first (agent log).

**Cost cap:** $25.

---

### Phase 9B — The budget tier: Qwen4 at 4-bit on an L4, with llama.cpp

(The flag was `--budget` then; D29 renamed the tiers and the flag to `--tier budget`. The history below keeps the old name.)

**Goal:** `vramless up --budget` serves the same model, Qwen4 35B-A3B, at 4-bit on one L4 Spot instance, a much cheaper GPU than the g7e, with a long context. Its measured speed, context and price decide whether solo mode's default moves to it (docs/decisions.md, D18).

**Why llama.cpp:** vLLM keeps every weight on the GPU, so no 4-bit Qwen4 leaves an L4 room for the cache (Phase 9). llama.cpp splits the model: the GPU keeps the dense part, the KV cache and as many experts as fit (`--fit`, with a GPU cache for the others, `--moe-cache-mib`); the CPU computes the experts left in host RAM; the n-gram table is read from disk on demand (`--lazy-mode`). It is the ggml-org project (MIT), with official server images, its own Qwen4 GGUF and Qwen4 support (`qwen4exp`, the Qwen4 chat template and tool-call parser). Strata, built on parts of llama.cpp and tuned for the same split, is not used: it is three months old and run by one person. It can become a second engine only if a committed benchmark on the same instance shows it faster, with its image pinned like any other.

**As built (2026-12-17, D24):** that benchmark is committed, and the budget tier now runs **Strata** (`engine: strata`, a third engine) with Unsloth's UD-IQ4_XS build and the Q8_0 n-gram table at 1,048,576 tokens, on the cheapest of g6.2xlarge, g6.4xlarge, gr6.4xlarge and g6.8xlarge with Spot capacity (the profile's `spot_allocation: price-capacity-optimized`); the T4 is dropped. The llama.cpp engine and everything below stays supported, and `scripts/check-budget-model.sh` and `bench/sweep` work with either (for Strata they set `CONTEXT=` and read `meta.n_ctx`). The engine's contract on the instance (its key, its folder of linked files, `/data`) is under Contracts, On the instance.

**Changes**
- **Catalog:**
  - `engine: vllm | llamacpp` (default `vllm`). `vllm_image` and `vllm_args` become `image` and `args` for both engines; the Terraform inputs (`engine_image`, `engine_args`) and the on-instance unit (`vramless-engine.service`) follow.
  - `files`: the patterns of the repository's files to mirror. The Unsloth repository holds every quantization; the budget model mirrors one, `UD-Q4_K_XL/*`: the model (23.0 GiB) and its IQ4_NL n-gram table (10.7 GiB). Unsloth builds MTP into every quantization, so there is no draft model to copy.
  - `qwen4-35b-budget`: `unsloth/Qwen4-35B-A3B-GGUF` at a pinned revision; `ghcr.io/ggml-org/llama.cpp:server-cuda` pinned by digest (build b13326, which has Qwen4, ggml-org/llama.cpp#33626). Its args, each explained in the catalog: Unsloth's command for UD-Q4_K_XL (`--load-mode mmap --lazy-mode on --override-tensor per_layer_token_embd=CPU`, which reads the n-gram table from disk; `--spec-type draft-mtp --spec-draft-n-max 2`; Qwen's thinking-mode sampling), plus `--jinja --parallel 1 --fit on --flash-attn on`, an 8-bit KV cache, `--metrics` and `--no-webui`. `--moe-cache-mib` is left out until a measurement shows it helps next to `--fit`; `--ctx-size` comes from the sweep.
- **Weights on the instance:** llama.cpp reads local files, not S3. The user data mounts the instance's NVMe instance store (every g6 has one; it is wiped when the instance stops, which suits a copy) at `/opt/vramless/models`, else a directory on the root volume. The agent copies the mirrored files there from S3 (ranges read in parallel) before it creates the weights-ready file, only on an instance with a GPU: the `weights` boot time covers the copy, and `/healthz` shows it as `copy`, apart from `mirror` (the copy from Hugging Face). The n-gram table is read from that disk.
- **On the instance:** either engine is a container that publishes `127.0.0.1:8000` with `/v1`, `/health` (llama.cpp answers 503 while it loads) and `/metrics` (llama.cpp's `--metrics`). The agent's readiness and `/agent/metrics` use them unchanged. vLLM-only settings (`VLLM_ENGINE_READY_TIMEOUT_S`, the Run:ai streamer) stay on vLLM.
- **Profile `budget-gpu`:** g6.4xlarge (16 vCPUs for the experts the CPU computes, 64 GiB of RAM, a 600 GB instance store), g6.2xlarge, gr6.4xlarge and g4dn.4xlarge (a T4 with 16 GB, 16 vCPUs, 64 GiB). Each fits the 16-vCPU G Spot quota. The T4 is there because Spot L4s were unavailable in ca-central-1 on 2026-12-15 (every L4 type had a Spot placement score of 1 in every zone, and every launch failed with `UnfulfillableCapacity`); g4dn and gr6 aren't in 1d, so the group chooses per zone (Terraform module). The sweep records the type each context ran on: a context measured on one GPU says little about the other.
- **Context is chosen, not just measured:** with llama.cpp a longer context leaves fewer experts on the GPU, so answers get slower. `scripts/check-budget-model.sh` runs `bench/sweep`: for 131,072, 262,144, 524,288 and 1,048,576 tokens it runs `vramless up --budget` with `VRAMLESS_CONTEXT` (a new instance each time), reads the context llama.cpp serves (`meta.n_ctx` in `/v1/models`), times a prefill of about 16k tokens and an answer of 512, three times each (llama.cpp's `timings` and the wall time), and writes `bench/results/budget-context-<date>.json`, then turns the GPU off. The context is chosen from that file, with the reason recorded; `go run ./bench/sweep -write <context> -from <file>` sets it in the catalog (`--ctx-size`, `context`, `max_output` by the existing rule). Until then llama.cpp chooses the context and `up --budget` says it isn't measured.
- **`up --budget`:** says it serves Qwen4 at 4-bit on one L4 or T4 through llama.cpp, with the measured context; the cost box already uses the profile's Spot prices.
- **Tool calls:** the opencode conformance checks of Phase 5 run against llama.cpp's Qwen4 parser (the gateway passes tools through untouched); the first live check does this.
- **`bench/coldstart`** names its file `coldstart-budget-<date>.json` for the budget model.

**Done when**
- [x] Catalog tests: `engine`, `image`, `args` and `files` parse and validate; a `llamacpp` model needs `files`; vLLM entries behave as before.
- [x] Mirror tests (fake Hugging Face and S3): only the files matching `files` are copied, and the `.complete` list names them.
- [x] Agent tests: the copy from S3 to the local directory (fake S3, a temp dir) with its progress, and readiness from a fake llama.cpp `/health` that answers 503, then 200.
- [x] Terraform plan tests: the engine unit for each engine, and the instance-store mount.
- [x] `up --budget --dry-run` golden output.
- [x] Strata (D24): catalog tests for its settings and `links`; agent tests with the engine's key and Strata's `"loaded"`; Terraform plan tests for the engine unit, an explicit Spot strategy and `engine_links`; `up` gives the group back attribute-based overrides after the copy, and counts weights as mirrored only when the marker lists the model's files.

**🟠 Live checks**
- **Status (2026-12-17):** L4 Spot instances launch again (gr6.4xlarge in ca-central-1b). The sweeps are committed: llama.cpp (`budget-context-2026-12-17.json`, `budget-context-1m-2026-12-17.json`) and Strata (`budget-strata-2026-12-17.json`, `budget-strata-gsq-2026-12-17.json`, `budget-strata-iq4-gemini-2026-12-17.json`). Until the decision below, solo mode's default stays on g7e. (2026-12-15: no L4 or T4 Spot instance could be launched; `bench/results/spot-budget-gpu-2026-12-15.json`.)
- **Status (2026-12-17, evening):** the code is merged with the speeds measured above. The two live checks that need a running L4 (opencode's three tasks, three cold starts) stay open: `up --budget` waited from 16:01 UTC to past 19:00 UTC and no L4 launched (every `budget-gpu` type had a Spot placement score of 1 in every zone, and every attempt failed with `UnfulfillableCapacity`). momoElbn retries once a day. A request for 8 vCPUs of On-Demand G quota is open (the quota was 0), for a speed benchmark that doesn't need Spot; a cold start and the Spot price still do.
- **Status (2026-12-20):** the live checks ran on throwaway stacks beside the running one, each on a single instance type via `VRAMLESS_INSTANCE_TYPE`. The **g7.4xlarge** (one RTX PRO 4500, 32 GB) **passes** on `0.2.33-cuda13`: model ready, the 1,048,576-token context served (`bench/results/budget-strata-g7-4xlarge-cuda13-2026-12-20.json`). The **g7.2xlarge fails at 1M context** on both the CUDA 12 and CUDA 13 images: the engine hangs loading the model (`bench/results/budget-strata-g7-2xlarge-failed-2026-12-20.json`). The budget image moved to Strata's **CUDA 13** flavor — its cuda12 flavor is for driver 575–579 — and a **gr6.4xlarge regression** on it passes at D24's speeds (`bench/results/budget-strata-gr6-4xlarge-cuda13-2026-12-20.json`). The profile is now g6.2xlarge, g6.4xlarge, gr6.4xlarge, g7.4xlarge (D28); a g7.2xlarge at a smaller context is checked before the Premium tier (D29) decides.
- [x] The budget tier's instance types, each on its own stack beside a running one (2026-12-20): g7.4xlarge loads on `0.2.33-cuda13` (ready, the catalog's context served, requests answered); the gr6.4xlarge regression on it passes at D24's speeds; the g7.2xlarge hangs loading on its 32 GiB of RAM on both images and is dropped. The running stack was untouched.
- [ ] `up --tier budget` with Qwen4: opencode completes the three Phase 9 tasks with tool calls working.
- [x] The context sweep is committed, and the catalog's context comes from it (1,048,576, `bench/results/budget-strata-gsq-2026-12-17.json`, and the default build's speed at it in `budget-strata-iq4-gemini-2026-12-17.json`; D24 gives the reason).
- [ ] At least 3 cold starts in `bench/results/coldstart-budget-<date>.json`.
- [ ] Decision, from committed files only: speed, cold start and $ per hour against `qwen4-35b` on g7e (Phase 9). docs/decisions.md (D18) records whether solo mode's default moves to the budget tier.

**Needs:** Phase 9 merged.

**Cost cap:** $10.

---

### Phase 10 — Frontier fallback and Spot reclaim

**Goal:** opencode keeps working while the GPU is cold or being reclaimed, answering from a frontier model on Bedrock (Kimi K3.1 by default, D19), proven with injected interruptions. A new user needs no Bedrock quota request.

**Changes**
- `internal/backend/bedrock`: a Converse API adapter behind the `Backend` interface that translates messages, tools and streaming, for every model of the Frontier box (none has an OpenAI-compatible Bedrock endpoint the gateway can rely on). The PR records, per model family (Kimi, Ergo, GLM, GPT, Claude, Grok), how tool calls, `tool_choice` and reasoning come through Converse, and how each is handled. Known for Claude Sonnet 5.5 from its model card:
  - `tool_choice` accepts only `auto` and `none`;
  - adaptive thinking is on by default and can't be disabled (only moved between tool calls), so thinking blocks need a defined place in the OpenAI-compatible stream.
  - Recorded (the model cards, 2026-12-15), and how the adapter handles each:
    - Every family: system and developer messages become Converse system blocks; images are taken as base64 `data:` URLs only; a `tool` message becomes a `toolResult`. Reasoning comes back as `reasoningContent` (Grok streams it as `reasoningText` too) and is streamed as `reasoning_content`, signatures dropped; it is never sent back in a later turn (Kimi's card: Converse refuses earlier-turn reasoning).
    - `tool_choice`: `auto` stays, `required` becomes `any` and a named function `tool`; `none` leaves the tools out unless the history used them (Converse wants them declared then). Claude takes only `auto` and `none`, so `required` and a named function become `auto`.
    - `reasoning_effort` goes in `additionalModelRequestFields` for Kimi and GLM, whose cards take it there; the others drop it. From Phase 11F Claude gets it too, as `output_config.effort` in the same place (Bedrock's guide to adaptive thinking, D56).
    - Prompt caching: explicit cache points only for Claude (`cache_points: true`): the system prompt, the tools and the last message. GPT, Grok and Kimi cache on their own; Kimi takes no cache point on Converse.
    - `/v1/completions` is refused on the fallback (400 `unsupported_path`): Converse is chat only.
    - Usage: `prompt_tokens` counts cache reads and writes; `prompt_tokens_details.cached_tokens` is the reads and `prompt_tokens_details.cache_write_tokens` (Vramless's own field) the writes. Bedrock's errors keep their status, with an OpenAI error body and `Retry-After`.
    - The client tests' fixtures are written by hand in Bedrock's wire format; `go test ./internal/backend/bedrock -record` (billed: one short chat per fixture) replaces them with recorded ones.
    - Live (2026-12-16, `bench/results/phase10-live-2026-12-16.json` and `spot-reclaim-2026-12-16.json`): Kimi takes no `max_tokens` below 16 (the adapter raises it). A new account's quota above 0 doesn't mean it can call the model: GLM 5.4 and GPT-6 Luna answered AccessDenied ("not available for this account"), and after about 30 fallback requests in an hour Kimi K3.1 and Kimi K3 answered ThrottlingException on the us and global profiles for over ten minutes, with nothing sent meanwhile.
- Catalog: the frontier models as in the contract, with their model-card limits, the Bedrock pricing page's prices per profile (Standard tier) and `price_date`. `kimi-k3.1` is the default.
- `bench/frontier`: reads the Artificial Analysis Intelligence Index (one version) for each frontier model and writes `bench/results/frontier-models-<date>.json`: the score or `null`, Artificial Analysis's name for the model, the index version, the URL and the date read. Vendor-reported scores are never recorded (D12).
  - It reads `GET https://artificialanalysis.ai/api/v2/language/models/free` (paginated, `x-api-key`; a free key, 100 requests a day). A model is matched by its slug (the catalog name made into one, or the `slugs` table); one it doesn't list, or lists without the index, gets `null`.
  - Why not a coding score (2026-12-15): the Coding Agent Index (`/language/agents/coding`) and the per-benchmark scores need the paid API tier, Artificial Analysis no longer publishes its Coding Index, and its Terms of Use forbid copying figures from the website or scraping it. A coding score comes back when one can be read under its terms.
  - The key is read from `AA_API_KEY` and written nowhere. The CLI embeds `bench/results/*.json` (package `bench/results`), so `vramless models` shows the newest file of its release.
- `vramless models`: the Budget, Premium, Team and Frontier boxes (CLI contract).
- Config: `routing: auto | country | global`, and `kimi-k3.1` as the default fallback (config contract). The CLI checks that the chosen model's TPM quota for its routing isn't 0, naming the quota when it is (Sonnet's output tokens count 10x against it).
- `init` and `up` name the regions the frontier model's requests may be processed in, say that Bedrock doesn't train on them or share them with the model's maker (VRAMLESS.md §6), and that `--fallback off` keeps every request on the GPU. `init` shows the region's Bedrock data retention mode and offers zero retention where the model allows it.
- Send Bedrock prompt-caching hints for the long, repeated opencode system prompt where the model supports them, and record cache reads and writes in the usage rows.
- The router uses the Bedrock backend for cold, draining and overload.
- `vramless status` shows fallback counts by reason, and the frontier model's name. The reason is a new usage column, `fallback_reason` (cold, warming, draining, overload, gpu_failed).
- `vramless up --chaos` turns on the FIS template from Phase 6 (`enable_chaos`) for that `up`, and prints the commands that find its ID and start it; an `up` without `--chaos` removes it. Starting it is left to the person: FIS bills each action.

**Done when**
- [ ] Bedrock client tests against recorded HTTP fixtures, for Kimi K3.1 and Claude Sonnet 5.5 at least: a streaming chat with a tool call, error mapping, and a SigV4 header present.
- [x] Converse adapter tests for round-tripping tools and tool results, and for each model family's `tool_choice` and reasoning cases recorded above.
- [x] Catalog tests: every frontier model has a profile and model-card limits, exactly one is the default, and prices have a date. Routing tests: `auto`, `country` and `global` pick the profiles above from ca-central-1, and `country` refuses a model without a Canada profile.
- [x] `vramless models` golden output with the three boxes: with scores, with a model Artificial Analysis hasn't scored, and without AWS credentials.
- [x] `bench/frontier` tests against a recorded Artificial Analysis response.

**🟠 Live checks**
- Dropped (D34, 2026-12-24): `go run ./bench/frontier` with a free Artificial Analysis key. The tool is removed.
- [x] With the GPU at zero and the default fallback (Kimi K3.1), the first opencode request starts streaming quickly from Bedrock, with tool calls working, and later requests move to the GPU on their own once it's ready. Timings are recorded.
- [ ] FIS Spot interruption mid-session:
  - nothing hangs;
  - requests that haven't started streaming finish on the fallback;
  - a replacement becomes ready without manual action;
  - the timeline is in `bench/results/spot-reclaim-<date>.json`.

  Run 2026-12-16 (`spot-reclaim-2026-12-16.json`): nothing hung, the replacement was ready without manual action and the timeline is recorded, but Bedrock throttled 194 of the 209 requests sent to the fallback (429), so the second point fails.
- [x] With fallback `off`, the same test gives clean 503s and explicit stream errors.

**Needs:** G Spot quota raised to 32 vCPUs (for the replacement overlap). No Bedrock quota request: Kimi K3.1's quota is above 0 by default (docs/decisions.md, 2026-12-15).

**Cost cap:** $15.

---

### Phase 10A — More frontier providers: OpenRouter and your own API

**Goal:** besides Bedrock, the default (docs/decisions.md, D21), a person can reach the frontier models through OpenRouter, connected in the browser with zero retention required on every request, or through any OpenAI-compatible endpoint; and the router waits for the GPU when the provider refuses (D20, D21).

**Changes**
- `internal/backend/openai`: any OpenAI-compatible endpoint over HTTPS, built from the `vllm` backend's HTTP and SSE code with normal certificate checks. The request's `model` becomes the provider's name and the answer's is set back; streamed requests ask for `stream_options.include_usage`; the provider's 401 or 403 is answered with 502. Two uses:
  - **OpenRouter** (`https://openrouter.ai/api/v1`). Every body gets `"provider": {"zdr": true, "data_collection": "deny", "require_parameters": true}` (a client's own `provider` field is replaced), so a request goes only to providers that keep nothing, don't collect data and take its parameters, and fails otherwise. No `HTTP-Referer`, `X-OpenRouter-Title` or `X-Title` is sent: Vramless creates no app page on OpenRouter and appears in no ranking. The PR records, from a recorded fixture of the default model, how OpenRouter streams tool calls, reasoning and usage (cached tokens, and the cost if it reports one), and maps them to the gateway's stream as the Bedrock adapter does.
  - **The person's own endpoint** (`apis.<name>`, config contract): `init` asks for the base URL and model, takes the key without echo or from standard input, checks that a free `GET <base_url>/models` lists the model, says that this provider gets the code under its own terms and where, and asks to confirm (`--yes` answers).
- `internal/openrouter`, connecting the account in `init`:
  - `init` opens `https://openrouter.ai/auth` with `callback_url=http://localhost:<free port>/callback`, a PKCE `code_challenge` (`S256`), a `state`, `key_label=vramless-<stack>` and, when the person gave one, a spending cap in `limit` (no default: the person can also set it on the authorize screen). It listens on 127.0.0.1 for one callback for 10 minutes, checks `state`, and exchanges the code at `POST https://openrouter.ai/api/v1/auth/keys` with the verifier.
  - With `--no-browser`, or without a display, it leaves out `callback_url`, and the person pastes the code OpenRouter shows.
  - The key goes to SSM as `/vramless/<stack>/openrouter-key`, never to a file, a log or opencode's config. Running `init --provider openrouter` again replaces it. `init` says where to revoke it in OpenRouter.
  - Then `GET /api/v1/key` (free) confirms the key. When `is_free_tier` says no credits were ever bought, `init` says the fallback needs credits and links `https://openrouter.ai/settings/credits`. It links `https://openrouter.ai/settings/privacy` and explains "ZDR only" and safety retention (VRAMLESS.md §6), which the API can't read or set.
- The provider question in `init` (CLI contract): Bedrock (recommended: everything in the AWS account; `init` names what a new account got in `bench/results/bedrock-agentic-2026-12-16.json`), OpenRouter, the person's own endpoint, or off. Bedrock keeps every Phase 10 check.
- Catalog: each frontier model gets its `openrouter` id, with the date it was checked, where OpenRouter serves it with zero retention and tool calls; the Bedrock fields stay flat (catalog contract).
- Config: `provider`, `hybrid` (saved by `init` from this phase, served from Phase 10B: `init` and `status` say so) and `apis.<name>` (config contract). A new stack gets `bedrock` (D21); so does a stack in a config file that predates `provider`.
- Router: the resting fallback (routing contract), for every provider. It is what the Phase 10 Spot test lacked: Bedrock's 429s reached opencode.
- `status` (CLI contract) reads `GET /api/v1/key` for `usage_monthly`, `limit` and `limit_remaining`. It tells apart "credits used up" (a 402 whose `limit_source` is `openrouter_credits` or `openrouter_key_limit`) and "limited while the account is new" (a 429 whose message starts `Rate limit reached: new accounts`), each with its fix. The account's total balance isn't shown: reading it needs a management key, which Vramless never asks for.
- `vramless cost`: frontier tokens and $ for every frontier backend. Through OpenRouter the $ uses the median zero-retention price read when the command runs, and says it is an estimate and that `status` has what the key spent; your own API's prices aren't known, so its $ is `null`, never 0. Recording the cost OpenRouter reports in each request's usage is left to Phase 11 (cost per session).
- `vramless models`: the Frontier box from Phase 10A (CLI contract): coding bars, the general score, cost levels, `--sort`.
- `bench/frontier` also reads Epoch AI's data: it downloads `https://epoch.ai/data/benchmark_data.zip` (no key), reads `mirrorcode.csv` with the score column `benchmark_metadata.csv` names for it, and matches each frontier model by Epoch's model version (`epochModels` table; of a model's settings, such as `_max` and `_high`, the highest score). The scores go in their own file, `bench/results/frontier-coding-<date>.json`, with Epoch's licence, citation and the file's date; the Artificial Analysis index stays in `frontier-models-<date>.json` and is read only when `AA_API_KEY` is set. Only Epoch's own benchmarks are read: its files marked `_external` keep their sources' licences.
- `bench/frontier` also fixes Kimi K3.1's Artificial Analysis slug: the model is "Kimi K3.1 Pro" at Bedrock, OpenRouter and Epoch. (Not done in the PR: checking the slug needs an Artificial Analysis key.)
- The default frontier model was to be chosen again among OpenRouter's models (D20). With Bedrock the default again (D21), it stays Kimi K3.1: the best-scored model a new account can call on Bedrock (`bench/results/bedrock-agentic-2026-12-16.json`).
- `bench/agentic` (added 2026-12-16, D21): replays a coding agent's session (tools, a growing context, streaming) against Bedrock through the Vramless Bedrock adapter, with backoff on throttling, an optional pool of profiles across models, and sessions at once; the result goes to `bench/results/bedrock-agentic-<date>.json`.
- `X-Vramless-Backend: openrouter|api` and the same `backend` values in usage rows (contracts).
- The frontier pool (added 2026-12-17, D22; routing contract): `internal/backend/pool` moves a refused request to the stack's next frontier model at once and waits at most 30 s once all refuse. Backups (config and catalog contracts): Kimi K2.5 and GLM 5, called on demand in us-east-1, the strongest models `bench/agentic` found that a new account reaches without the Kimi limit (`bench/results/bedrock-pool-2026-12-17.json`). `up` names each backup and the Region its requests are processed in, `vramless models` marks them, and usage rows record which model answered (`frontier_model`, meter schema 4), so `vramless cost` prices each request at that model's prices (the cost is unknown for a model the stack's prices don't cover). `bench/agentic` pool entries take a Region: `model@profile@region`.
- The out-of-the-box catalog (added 2026-12-17, D23): the catalog keeps only frontier models a new account calls on Bedrock without a quota request, a form or a sales contact, checked by calling each (`bench/results/bedrock-out-of-box-2026-12-17.json`): Amazon Ergo 1.0, the new default, through its us profile called in us-east-1 (`call_in`, catalog contract); Kimi K3.1; and the backups Kimi K2.5, GLM 5 and DeepSeek V3.2, in that order (`backup: <rank>`). The 12 others (Claude, GPT and Grok, GLM 5.4, Kimi K3) are removed: each was refused or had a quota of 0. With no Canada profile left, `init` under `routing: country` turns frontier models off and says why. The checks of a model called in another Region (its profile's Regions, its quota and `init`'s one-token call) are made in that Region (`awsx.Clients.In`).
- `vramless models` (D23): the headline first; a green circle on each Frontier row a new account can call as it is (the catalog's `out_of_box_checked`), red when it can't, when the account's quota for it is 0, or when the routing doesn't reach it (`ok` and `no` without UTF-8). The bar becomes Epoch's Capabilities Index, a general score, from 130 to the best model shown, which `bench/frontier` reads from the same Epoch zip into `bench/results/frontier-capability-<date>.json`; MirrorCode stays as a number (CODING) where Epoch ran it; the AA column shows only when it scores a model shown. `--sort score` sorts by the index. Every command's headline has a blank line above it.
- `down --remove` also deletes the provider keys from SSM, and says the OpenRouter key works until it is revoked at OpenRouter.
- The README's frontier section, and the start of the site (`site/`, which Phase 11 finishes): a page in the look of the ad drafts with a whole section on the frontier setup and what each provider needs.

**Done when**
- [x] OpenAI-compatible backend tests against a fake server: a streamed chat with a tool call, the model name swapped both ways, the key sent only to its base URL, the `provider` object added for OpenRouter and no attribution header sent, usage read, and errors mapped.
- [x] Connect tests against a fake OpenRouter: the S256 challenge and the verifier, `state` checked, the callback served only on 127.0.0.1 and only once, the pasted-code path, the key only in SSM (fake) and never in a log.
- [x] Router tests: a fallback answering 402 or 429 rests until `Retry-After` (60 s without), the GPU's requests wait for it meanwhile and none gets the provider's error. (A hybrid request getting the error with its cause moved to Phase 10B, which routes hybrid requests.)
- [x] Catalog and config tests: the `openrouter` and `bedrock` fields, a model refused for a provider it lacks, `routing` only with Bedrock, `apis` names (HTTPS only, no catalog name, no `off`), and an old Bedrock stack kept on Bedrock.
- [x] Golden files: `vramless models` with bars, "not scored", cost levels (all three, and a model without a price, in the unit test), for both providers; `status` with the month's OpenRouter spend, credits used up and a new account's limit.
- [x] `bench/frontier` tests against a small made-up Epoch zip.
- [x] `bench/agentic` tests against a scripted fake model: a session that fixes the bug after one throttle, giving up after the longest backoff, an error ending the session with the account ID left out, the made-up project's tools, and a pool moving on without waiting, then backing off once every profile has refused.
- [x] Pool tests: a refused request moves on at once and stays on the model that answered, back to the first after a minute; the wait only once all refuse, 2, 4, 8, 16 s and no more than 30 s; overflow gets one pass and no wait; `Retry-After` and a closed model's longer rest; a 400 not moved; cancel ends the wait. Router: overflow marks the request no-wait and the answering model reaches the usage row. Catalog, config and `init` tests for `call_in`, `backup` and `backups`, including `routing: country`.
- [x] Catalog, `bench/frontier` and `vramless models` tests for D23: the five models, each with a price and `out_of_box_checked`; Ergo's us profile called in us-east-1; the backups' order; `routing: country` turning frontier models off; the Capabilities Index read from a made-up Epoch zip; the circles (red for a quota of 0 or no route), the bar, `--sort score`, no AA column without AA scores, and the headline's blank line.

**🟠 Live checks**
- [ ] With a new OpenRouter account: `init` connects it in the browser and the key is only in SSM; with credits added, Phase 10's cold start answers from OpenRouter with tool calls (`X-Vramless-Backend: openrouter`), and `status` shows the month's spend.
- [ ] Phase 10's FIS Spot interruption with OpenRouter as the fallback: nothing hangs, requests that haven't started streaming finish on the fallback or wait for the GPU, and none gets a 429. In `bench/results/spot-reclaim-<date>.json`.
- [ ] A request for a model that no zero-retention provider serves fails instead of going elsewhere; the error is recorded.
- Dropped (D34, 2026-12-24): `go run ./bench/frontier` for Epoch's coding scores. The tool is removed.
- [x] `go run ./bench/agentic` against a new account's Bedrock: agent sessions on Kimi K3.1, Kimi K3 and Nova 2 Lite, a smaller `max_tokens`, the global profile, and a pool with sessions at once. In `bench/results/bedrock-agentic-2026-12-16.json`.
- [x] `go run ./bench/agentic` on the backup candidates (models on demand in us-east-1, and Ergo), then Kimi K3.1 alone and the pool with backups, three sessions at once while Kimi K3.1 is throttled. In `bench/results/bedrock-pool-2026-12-17.json`.
- [ ] With the gateway (`vramless serve`) and a stack with backups: while Kimi K3.1 is throttled, opencode's requests are answered by a backup with no 429 reaching it, and `X-Vramless-Backend: bedrock` with `frontier_model` set in the usage rows. (2026-12-17: passed with a probe script sending agent-shaped requests, not opencode itself, so still open: `bench/results/pool-live-2026-12-17.json`.)

**Needs:** an OpenRouter account with a few dollars of credits (the person's). No AWS quota.

**Cost cap:** $0 on AWS; the OpenRouter key is capped at $5.

---

### Phase 10B — Hybrid mode: the plan agent on a frontier model

**Goal:** on a solo or team stack, opencode's plan agent answers from a frontier model (the default, or any model of the Frontier box, through the stack's provider: Bedrock by default, OpenRouter or the person's own endpoint) and its build agent from the GPU, so the hardest work (architecture, design) gets a frontier model. opencode chooses by agent; the gateway never guesses (docs/decisions.md, D17, D19).

**Changes**
- Config `hybrid: off | <frontier model>` and `--hybrid` on `init` and `up`, saved like `--fallback` (see the CLI and config contracts). `init` asks for it after the fallback, offering the Frontier box with the fallback's model first; the provider's check runs when either is on.
- The gateway serves the hybrid model next to the GPU's model, through the frontier backend of the stack's provider (Phases 10 and 10A) and the routing rule in the contracts: no wake, no cold policy, no move to the GPU on an error.
- `up` writes the hybrid model into the opencode block and sets the plan agent's model in `OPENCODE_CONFIG_CONTENT` (the opencode contract). It checks the opencode version first.
- `up` says which frontier model answers the plan agent, the regions its requests may be processed in, and that it is billed per token. The cost box lists its catalog prices per 1M tokens and gives no monthly figure until a committed result measures a session's share of tokens.
- Usage rows need no new column: a hybrid request has the hybrid model in `model` and the provider in `backend`; a fallback request has the GPU's model. `status` shows today's hybrid requests, tokens and $ apart from the fallbacks, and `vramless cost --by model` splits them.
- As built:
  - `status` (CLI contract): the `Hybrid` and `Planning` rows. `cost`: the table's `FRONTIER` column becomes `FALLBACK` and `HYBRID`, and a `Hybrid` line prices the plan agent's requests; `--json` gets the `hybrid_*` fields (usage meter contract).
  - `vramless opencode configure` lists the hybrid model too; `init` no longer says hybrid isn't served, and names the opencode version it needs; `up --no-code` shows the hybrid model's name for other clients.
  - Fixed on the way: the gateway called the Bedrock fallback without its `call_in` Region, so Ergo's us profile, offered only from us-east-1 (D23), was called in the stack's Region. The fallback and the hybrid model are now called where the catalog says, as the backups were.
  - The fake Bedrock's `Converse` answers a message ("ok"), so `serve` tests can send a non-streamed request through it.

**Done when**
- [x] Router tests: with the GPU cold, a hybrid request answers from the frontier provider and wakes nothing; with the GPU ready, it still goes there; the provider's error is answered as it is, with its cause (from Phase 10A's `openrouter.Refusal`); the GPU's model behaves as before; with `hybrid: off`, the hybrid model gets 404 `model_not_found`.
- [x] Golden files for the opencode block and `OPENCODE_CONFIG_CONTENT` with hybrid on and off, and for an opencode version whose agents can't take a model.
- [x] Config and flag tests: `hybrid` is saved by `init` (done in Phase 10A) and `up`, and an unknown value is refused.
- [x] Golden files for `status` and `cost` with hybrid and fallback requests on the same day.

**🟠 Live checks**
- **Status (2026-12-17):** run on Bedrock, in ca-central-1, with `dev-tiny` on an `m7i.xlarge` CPU instance standing in for the GPU (a tier's GPU wasn't available to wake: the budget model's Spot capacity was out, `docs/live-checks.md`). That proves the routing, not a GPU's speed. The OpenRouter halves are left for after v0.1.
- [x] With the GPU at zero, a request from opencode's plan agent answers from the default frontier model through Bedrock (`X-Vramless-Backend: bedrock`) and the GPU stays off; switching to the build agent wakes the GPU and answers from it. (A build request sent while the instance was still starting went to the fallback, `fallback_reason: warming`, as the cold policy says; the next one, once it was ready, answered from the instance.)
- [ ] The same with OpenRouter: `X-Vramless-Backend: openrouter` for the plan agent. After v0.1.
- [x] `vramless cost --by model` shows the session's hybrid tokens and their cost apart from the fallback's: the `HYBRID` column, the model's own row and the `Hybrid` line.
- [ ] With OpenRouter, the hybrid tokens match OpenRouter's activity page for the key that hour. After v0.1.

**Needs:** Phase 10A (the frontier providers).

**Cost cap:** $5.

---

### Phase 10C — UI polish before v0.1

**Goal:** the commands look finished and guide a new person to a working setup with Enter alone (issue #23). Slice 1 is built; the rest is listed so the phase isn't forgotten.

**Changes (slice 1, built)**
- `internal/ui`: `Cards`, small boxes side by side that wrap on a narrow terminal and draw nothing outside the compact view.
- `up` opens with the headline on every run, then a card for the model (name, context, quantization, engine: the catalog's new `quant` field) and one for the plan agent and one for the fallback when they are on (name, catalog price per 1M tokens in and out, where it runs: Bedrock's profile geography, OpenRouter or the person's API). The Spot price range of the profile's instance types sits next to the instance step, in grey. The notes about the frontier model, its backups, retention and the budget model's context are plain-output and `--verbose` text only; a retention mode that makes the model's requests fail is still an alert.

**Changes (slice 2, built)**
- **One guided setup** for `init` and for the first plain `up` of a stack on a terminal (no `--model`, `--tier`, `--fallback`, `--hybrid`, `--yes` or `--dry-run`): "Which tier?" with a line per tier (Budget, Premium or Team; context, quantization, engine), then frontier help, then the provider, then the same cards `up` draws. The idle timeout isn't asked any more (15 minutes, `--idle-timeout` changes it). `init --tier <tier>` picks that tier's model, like `up --tier`.
- **`cost`** has a compact view: a header with the span, a card for the GPU (hours, cost, unpriced hours), the fallback and the plan agent (requests, cost, price per 1M tokens), a table with thousands separators, and a total that says what it lacks ("at least $2.50 · token costs can't be priced") instead of "unknown". The plain output and `--json` don't change.
- **`status`** has shorter rows (no instance ID, the fallback and plan agent in one line with where they run, today in one line) and a `--verbose` flag that prints the plain statement with every detail.
- **Spot capacity**: when AWS can't start the GPU and `up` is waiting for it (`--no-code`, or no fallback), `up` asks what to do: keep waiting (the default), try the regular tier, or stop and turn everything off. `--on-capacity wait|regular|stop` answers it without a terminal; without a terminal and without the flag it waits, as before. With a fallback on, opencode opens at once and the question isn't asked. (Since 2026-12-24 the choices are `wait|budget|premium|stop`, and a team's stack is asked with a fallback on too: Phase 12, "A GPU of one's own".)
- **Fallback-to-GPU notification**: when the fallback has answered a request while the GPU was cold, warming or draining, the gateway shows a desktop notification once the GPU next becomes READY: "GPU model is ready; new requests now use the GPU instead of the fallback." The gateway, not `up`, watches for it, because opencode opens before the GPU is ready. It fires only after a fallback answer, once per handover; an already-ready GPU at startup, a configured but unused fallback, and a refused fallback that made a request wait for the GPU never trigger it. The gateway log records the handover. macOS uses Notification Center, Linux `notify-send` and Windows a toast (Phase 11E), and a missing notification service is not an error. macOS uses Vramless's own helper app (`Vramless.app`, embedded in the CLI and installed in `~/.vramless`) so the notification has Vramless's name and icon, not Script Editor's. It asks macOS for notification permission the first time; a refusal or missing permission makes the helper print why and exit 1, which the gateway logs as a warning (it never fails a request). The bundle must be code-signed with its seal (`codesign --force --deep -s - -i com.vramless.notify`), embedded with `all:` so `_CodeSignature` is included, and installed by rename; macOS shows nothing from an unsigned copy. `vramless notify-test` (hidden, under `help --all`) shows both notifications without AWS or a GPU and says what is missing.
- **Spot-reclaim notification**: when AWS reclaims the GPU and the fallback starts answering for `draining`, the gateway says so once: "AWS reclaimed the GPU; new requests now use the fallback through <provider> until the replacement is ready." The provider is the one the stack uses: Amazon Bedrock, OpenRouter or the user's API. It appears only after a fallback answer, never when the request waited for the GPU, and the replacement-ready notification follows once the new GPU is ready. Both directions are in the same gateway watch.

**Changes (issue #22, built)**
- A crash-looping engine is no longer taken for a slow load: its unit records each failed exit, the agent's `/healthz` carries `engine_exits` (Contracts: agent), `up` fails after 3 with the engine's last lines and `vramless logs` / `vramless down`, and `status` lists it.
- An instance that leaves the group while it boots is named ("went away while starting (AWS took the Spot instance back): another is starting"), the wait goes on for the replacement, and the "can't start" alert says "another" after it.
- `up` doesn't discard a warming instance: a test with a warming instance shows no desired capacity of 0. What the 2026-12-17 run saw was `replaceOutdated`, which turns off an instance made from an older launch template (a build with another agent binary changes it); it says so in its step.
- The compact setup box keeps to what the GPU bills; the frontier models' prices are on the cards.

**Remaining (issue #23)**
- Built since: the Spot placement score before the first launch, in the tier picker (Phase 12A).
- The 4th mode, frontier models only with no GPU: Phase 10D (built).

**Done when**
- [x] `Cards` tests: side by side, wrapped at 40 columns, boxes of one height, silent in a pipe, without UTF-8 and with `--verbose`.
- [x] `up` golden files: the headline on every run, the cards with the budget model and the hybrid model, the Spot range on the instance step, and no note in the compact view that the plain output keeps.
- [x] `init` golden file and tests: tier question, no idle-timeout question, `--tier`, and the cards of the choice.
- [x] A first plain `up` on a terminal runs the guided setup; a flag or `--yes` skips it.
- [x] `cost` golden files: by model, with and without prices; `--json` unchanged.
- [x] `status` golden files: the shorter rows, with a plan agent.
- [x] `--on-capacity` and the question: each choice, the regular tier only for the budget model, a wrong value refused.
- [x] Fallback handover: a fallback answer while the GPU was cold, warming or draining is followed by one desktop notification when it is ready; startup readiness, repeated READY polls, an unused fallback and a refused fallback stay silent.
- [x] The macOS helper: the installed copy has its code-signature seal and `codesign --verify --deep --strict` passes on it (macOS only), a changed copy is replaced by a new file, and `notify-test` shows both texts, names a missing `notify-send` and shows a helper's failure.
- [x] Spot reclaim: the first fallback answer for a draining GPU notifies once with the provider (Bedrock, OpenRouter or the user's API); the replacement ready then notifies once. Fake-AWS tests cover both directions.
- [x] Tests for #22: a fake agent whose engine keeps exiting, an instance lost mid-boot, a warming instance kept, `status` naming the crash loop, and the agent's `engine_exits`.
- [x] The last pass over every command: `NO_COLOR` and a pipe (plain output is unchanged and tested), a narrow terminal and a non-UTF-8 one (the cards wrap and are silent).

**🟠 Live checks**
- [x] macOS: `vramless notify-test` shows both banners with Vramless's name and icon, from the copy the CLI installs in `~/.vramless` (2026-12-20, on the person's Mac, run by Claude at the person's request; the person saw them). It found that an unsigned copy is refused silently and that `go:embed` drops `_CodeSignature`; both are fixed and tested. macOS's alert style is the person's choice in System Settings > Notifications.
- [ ] A Linux desktop: `vramless notify-test` shows both banners through `notify-send`.
- [ ] A real handover with a fallback on: `vramless up`, a question while the GPU starts, and the "GPU model is ready" banner appears once when it is ready.
- [ ] On a real instance whose engine crashes at once (for example a wrong `--override-tensor`), `curl` on the agent's `/healthz` shows `engine_exits` rising and `vramless up` fails within about a minute with the engine's last lines. This also proves the `ExecStopPost` line under systemd.

---

### Phase 10D — A fourth mode: frontier models only, no GPU

**Goal:** someone who wants Vramless's gateway, key, cost report and opencode setup but no GPU of their own can run on frontier models alone: `vramless init --gpu off`. No instance, no bucket of weights, no Spot or GPU quota, and nothing that can take minutes to start. The decision is D25 in docs/decisions.md (D24 is the budget tier's engine).

**The questions it settles**
- **Name and flag.** The mode is `gpu: off` in the stack's config; `init --gpu off` and `up --gpu off` set it. The tier question gains a fourth option, "Frontier only · no GPU, billed per token", shown on the setup cards as `Frontier` with its model and price.
- **What the gateway does.** Every request goes to the stack's frontier model, with its backups; the router never wakes anything and never answers 503 while a GPU starts. `cold_policy`, `fallback` and `hybrid` don't apply: they are rejected with `gpu: off` (hybrid is the whole stack already), and `Validate` says so in words.
- **What `up` creates.** Only what the gateway needs: the API key in SSM and the user service. No Auto Scaling group, launch template, bucket, VPC or Terraform apply, so `up` takes seconds and a stack costs nothing while idle. Bedrock stays the default provider (the same account, no second bill); OpenRouter and the person's own API work as they do today.
- **`down`, `status`, `cost`.** `down` stops the gateway service and has no GPU to turn off; `status` shows the gateway and the frontier model only; `cost` shows token costs and no GPU card, and its total is exact.
- **What it does not do.** It doesn't run any model locally and doesn't choose the frontier model by task. Its quality and price are the frontier model's, so `up` shows the model's price per 1M tokens in the card, and no figure is written anywhere unless it comes from `bench/results/`.
- **Why a phase and not a flag.** The Terraform module, the preflight, the quota checks and the wake path all assume a GPU. Each needs a "no GPU" branch with its own tests, and `up`'s state machine (create, wake, wait, open) shortens to (check, start gateway, open).

**Changes**
- The decision: D25 (the fourth mode and what it leaves out); the modes list names it.
- `internal/config`: `gpu: on|off` per stack, with the validation above; the contract in this file.
- `up`, `init`, `down`, `status`, `cost`: the branches above, each with golden files.
- `internal/router`: a `frontier-only` policy that never calls the waker.
- Docs: README, the product page's modes.

**As built**
- Config: `gpu: on|off` (empty means on, so existing files are unchanged). With `off`, `fallback` names the frontier model and can't be `off`, and `hybrid` must be `off`; `Validate` says so.
- `up --gpu off [--fallback <model>] [--provider …]`, `init --gpu off`, and the tier question's fourth answer ("Frontier only"). `init` checks the credentials only (no instance types or GPU quota) and skips the question about what a frontier model is for. `up --gpu on` takes a stack back to a GPU; `up --gpu off` refuses while a GPU instance is running (`vramless down` first) and leaves the GPU's setup in place.
- `up` makes the API key, connects opencode with one model, `vramless/<fallback>`, and starts the gateway. `serve`, `down`, `status`, `cost`, `logs` and `opencode` each have a no-GPU branch: `down` stops the gateway ("no GPU to turn off"), `down --remove` deletes the keys, `status` shows Gateway, Model and Today, `cost` has one Model card, no GPU line and an exact total, `logs` has no instance log.
- Router: with no GPU the pool of the frontier model is the only backend; nothing calls the waker, and a refusal that reaches the person names the model and the provider's error.

**Done when**
- [x] D25 is recorded (the person asked for the phase after reading the proposal).
- [x] `init --gpu off` and `up --gpu off` work against the fake cloud with no AWS resource but the key, and the tests prove it (no ASG, no bucket, no Terraform call).
- [x] The router test: with `gpu: off`, no request calls the waker, and a refused request goes to a backup, then fails with the provider's error.
- [x] Golden files: `status`, `cost` (with and without `--by model`) and `down` in this mode; the setup cards are the Model card of `up`.
- [x] `make lint test` is green.

**🟠 Live checks**
- [x] `vramless up --gpu off` then a prompt through opencode answers from the frontier model with no EC2 instance in the account (`make cloud-leaks` lists nothing).

---

### Phase 11 — Cost per session and v0.1 release

**Goal:** `vramless cost` matches the AWS bill, solo mode is released, and vramless.com is a multi-page product site on S3 and CloudFront.

**Changes**
- **Cost attribution:**
  - with `--by session`, each session has a share of the GPU's time: from its first request to the end of its last, time two sessions share is split equally, and a session that woke the GPU pays for the boot even when the fallback answered it meanwhile (`internal/meter/attribute.go`). `--by day` gives each UTC day the instances' running time on it. The `--json` report has `gpu`, `total_cost_usd` per group, and `idle_tail` for `--by session`;
  - the time no session was active (mostly the idle timeout before the GPU turns off) is the **idle tail**, shown apart, in no session's share; the shares and the tail add up to the span's GPU time;
  - **fixed costs** are shown apart: the root disk and the public IPv4 address for the hours the GPU ran, and the weights in the models bucket for the span (the bucket's size and the AWS Price List's prices, read when the credentials allow; `--json` has `fixed` with `total_with_fixed_usd`). `total_cost_usd` stays the tokens plus the Spot time, so the JSON of earlier versions keeps its meaning;
  - a warning (`warnings` in the JSON) appears when the catalog's token prices are more than 90 days old.
- `scripts/reconcile.sh`: compares `vramless cost --by day` (GPU hours at the recorded Spot prices, plus fixed costs) with Cost Explorer filtered by the `vramless:stack` cost allocation tag, for whole UTC days, and writes the comparison as JSON. Bedrock tokens carry no stack tag, so they are listed but not compared.
- **Release:**
  - `.goreleaser.yaml`: macOS and Linux, arm64 and amd64, as tar.gz archives that each carry the linux/amd64 agent in `linux-amd64/` (the CLI finds it next to the binary it resolves to, so Homebrew's link works), `checksums.txt`, an SBOM per archive, and a Homebrew cask in the tap `momoElbn/homebrew-tap`: `brew install momoelbn/tap/vramless`. A bare `brew install vramless` needs Homebrew's core repository, which takes a project only once it is established (its notability rules ask for stars, forks and age) and builds from source; it is a later step, not part of v0.1. Windows is Phase 11C;
  - `release.yml`: a tag `vX.Y.Z` runs `make lint test`, builds, publishes the GitHub release and updates the tap; a pull request that touches the release setup does the same build as a dry run (`scripts/check-release.sh` checks every archive, its agent, the checksums and that the CLI runs);
  - README: what the product is, the quickstart (the install page's commands must match it), the GPUs, how it works, the cost, privacy and links; the long parts live in `docs/`. `site/tools/hero.mjs` draws its picture from a golden file;
  - tag `v0.1.0` (the person's step, with a token that can write the tap as the `HOMEBREW_TAP_TOKEN` secret).
- **Product site (vramless.com):** a multi-page, Apple-style product site of a quality people could mistake for a funded startup's, in `site/`, served from **S3 behind CloudFront** on **vramless.com** (the person is buying the domain). It follows the architecture of the person's own `website` repository: a private bucket that only CloudFront reads (Origin Access Control), Terraform with state in S3, a GitHub Actions workflow that tests and then deploys through OIDC with no AWS keys in GitHub, and a smoke test of the live site. GitHub Pages is not used.
  - **Pages (`site/pages/`, built by `site/build.mjs` into `dist/`):** Home (from 2026-12-24 with a section on Canada and the US regions instead of the measured figures: who each is for, and the output of `vramless scores` from the committed `bench/results/spot-scores-<date>.json`); Product (the five modes: solo, hybrid, frontier only, and, team, and, marked Coming, scale; the budget, premium and frontier tiers); Models (added 2026-12-24: every GPU and frontier model of the catalog; `site/check.mjs` fails when a model is missing, or its context or "Coming" mark differs from the catalog's; a coding-scores chart at the top, before the models list, from the newest `bench/results/coding-<date>.json` and, for frontier models the catalog does not serve, `aa-frontier-coding-<date>.json` — one bar per scored model, on a fixed 0–100 scale, each with its provider's logo, inlined in the page so it takes the page's color in both themes (D103); no prices, which `vramless models` shows); How it works (the three architecture diagrams, redrawn for the page); Privacy and security; Install and quickstart; Open source (the repository, the license, how to contribute). Each page has its own title, description and link preview, one `<h1>`, and is a plain HTML file (`site/<page>/index.html`) so that every URL works without JavaScript.
  - **Look:** since D82 the app's: black, white and gray, a faint blue light at the top of the page, light mode in the same grays, and a white light where this says blue. Before, the ad video's: colors sampled from `vramless-apple-v5f-draft-1080x1080.mp4`: near-white pages with a cool blue wash (`#f6fafb` to `#e7f0f7`), ink `#1a1b1f`, the accent blue of the app icon and the highlighted words (about `#1668ec`), and a near-black terminal (`#1a1a1c`). Large, tight headlines with one accent-colored phrase ("Then vramless up."), frosted white cards with soft shadows, generous space, scroll-linked reveals and the app icon and wordmark of the video. Motion: the page you go to fades in over the one you leave (cross-document view transitions, no JavaScript); blocks, cards and bars come in as they scroll into view, numbers count up, terminals print themselves; on a desktop the hero follows the pointer, the floating cards drift and the diagram's edges flow; the box under the pointer lifts and glows blue, and so does the current page in the top bar; command blocks have a Copy button. All of it stops under `prefers-reduced-motion`, and every page works without JavaScript. The top bar has no Install entry: the Get started button is that page. The page must score at least 95 on Lighthouse's performance, accessibility, best-practices and SEO on desktop and mobile.
  - **Phones:** every page works at 320 to 414 px wide with no sideways scroll. The menu is a solid sheet with thumb-sized rows that closes on Escape, a tap outside or a link; terminal windows shrink their banner to fit and scroll long lines; command blocks wrap and keep Copy on its own row; the flow diagrams keep a readable size and scroll sideways with a hint; tables become stacked cards; a tap leaves no card glowing. `site/e2e.mjs` tests the menu and that no page scrolls sideways on a phone.
  - **Screenshots:** the CLI's real output, set in a dark terminal window with a soft shadow in the page's colors: real HTML text, not images, so it is selectable and sharp. `site/build.mjs` fills each window from a golden file of the commands (`{{terminal <golden>|…}}`), and `site/check.mjs` fails when the text shown differs from its golden file. Only goldens without invented figures are used: the fixtures behind `cost`, `models` and the dev-tiny `init` and `up` have made-up numbers, so they stay off the site.
  - **Content rules:** one voice with the README; what Vramless is and isn't (VRAMLESS.md §1); the CLI's wordmark. **No cost or speed figure unless it comes from a committed file in `bench/results/` or `evals/results/`**; the figure's file is in its `data-source` attribute and in the repository, not as a link on the page (the Open source page points at `bench/results/` once). `site/check.mjs` fails on a number without its file; each number carries a `data-source` attribute with its file, and `site/check.mjs` reads them (a figure that is derived from results, such as a difference, says so with `data-derived`). The prices the CLI prints inside its terminal windows come from the catalog and are the one exception.
  - **Privacy and compliance** is the page that sells the product to a careful team, and says only what is true: where a prompt goes in each mode (the GPU in your account; Bedrock in your account, which doesn't store prompts, train on them or share them with model providers, and is in scope for SOC, ISO and CSA STAR and HIPAA eligible, each claim linked to AWS's documentation; OpenRouter or your own API leave your account), what Vramless never does (no telemetry, no prompt text in its usage database), how the GPU is locked down, and the honest limits: Vramless itself holds no certification, the default Bedrock model's US profile processes requests in US regions, so a strict Canadian residency means GPU only.
  - **Infrastructure (`deploy/terraform/site/`):** a private S3 bucket (encrypted, versioned, no public access, TLS only), a CloudFront distribution (HTTP/2 and 3, IPv6, `PriceClass_100`, managed caching policy), a response-headers policy with HSTS, a strict Content-Security-Policy (`'self'` only: fonts and scripts are self-hosted, so the page makes no third-party requests), `X-Content-Type-Options` and a referrer policy, an ACM certificate in us-east-1 for `vramless.com` and `www.vramless.com`, a Route 53 hosted zone with the A and AAAA records, a CloudFront Function that answers `www` with a 301 to the bare domain and rewrites `/about/` to `/about/index.html`, a real 404 page, and the GitHub OIDC deploy role that only the repository's `production` environment can assume and that can only write the bucket and invalidate this distribution. Every resource is tagged `vramless:site=true` and `vramless:version`, and not `vramless:stack` or `vramless:managed`: the stacks' tags mean "a GPU setup that bills until it is deleted", which `scripts/cloud-leaks.sh` lists, and the site is meant to stay up, so it has a tag of its own and `cloud-leaks` never lists it. A bootstrap stack makes the state bucket. The CLI never touches this stack and `vramless down` never deletes it.
  - **Deploy (`.github/workflows/site.yml`):** on a push to `main` that changes `site/**`: build (`site/` to `dist/`, stamping the commit in a `<meta name="build">` tag), static checks (links and anchors, size budgets, one `<h1>` per page, titles and descriptions, link previews pointing at real files, CSP-compatible resources), HTML validation, browser tests on desktop and mobile, then deploy the exact tested build to S3 (HTML cached for 5 minutes with revalidation, other files for a day), invalidate CloudFront and smoke-test the live site (it serves this commit and sends the security headers). Pull requests run everything but the deploy. Changes to `deploy/terraform/site/` run format, validate, tflint and checkov, and never apply.
  - **The person's steps** (nothing here is run by the CLI or by Claude without being asked): buy the domain; `terraform apply` the bootstrap and site stacks; set the registrar's nameservers to the zone's (the certificate can't validate before); set the repository variables the `github_variables_commands` output prints and create the `production` environment.

**Done when**
- [x] Golden-file tests for cost attribution (overlapping sessions, idle tail, fallback-only session).
- [x] The release workflow builds all artefacts on a dry-run tag: `goreleaser release --snapshot` builds the four archives with their agent and checksums, and `scripts/check-release.sh` passes on them.
- [x] A test fails when the site's quickstart commands differ from the README's.
- [x] The site's static checks and browser tests pass on every page (desktop and mobile Chromium, served with the production CSP: no runtime error, no CSP violation, no third-party request), and every number on the site has a `data-source` that names a committed result file.
- [x] A test fails when a screenshot's text differs from its command's golden file.
- [x] `terraform validate`, tflint and checkov pass for `deploy/terraform/site/`, and a plan test shows a private bucket, the Origin Access Control, the security headers and the OIDC role limited to the `production` environment and the one bucket and distribution. (All run in CI on every pull request.)
- [x] `site.yml` passes on a pull request without deploying, and deploys only from `main` (PR #27: the deploy job was skipped; the push to `main` deployed).

**🟠 Live checks**
- [ ] After at least one day of use, the daily totals from `vramless cost` are within 10 % of Cost Explorer (which lags about 24 h). Both are committed to `bench/results/cost-reconciliation-<date>.json`.
- [ ] `brew install` → `vramless init` → `vramless up` works on a second machine using only the README.
- [x] After the person bought the domain and applied `deploy/terraform/site/` (2026-12-17, by Claude at the person's request), `https://vramless.com` serves the site over TLS with the security headers, `www.vramless.com` answers 301 to it, every page loads, a missing page answers 404, and the site workflow's smoke test passed on `main`.
- [x] Lighthouse scores of at least 95 on the four categories, desktop and mobile, on every page of the live site, committed to `bench/results/site-lighthouse-<date>.json`. The first run (`bench/results/site-lighthouse-2026-12-17.json`) found two accessibility issues, a contrast problem on the current page's top-bar link and a heading level skipped on two pages, both fixed in the pull request that commits it; the second run (`bench/results/site-lighthouse-2026-12-24.json`) scores 100 in each category on all seven pages.
- [x] The release: `momoElbn/homebrew-tap` and the `HOMEBREW_TAP_TOKEN` secret exist, and the tag `v0.1.0` (2026-12-18, Claude at the person's request) ran `release.yml` to the end: the four archives, their SBOMs and checksums are on the GitHub release, `scripts/check-release.sh` passed, and the tap has `Casks/vramless.rb` at 0.1.0. Not yet shown: that `brew install` works (the box above).

**Cost cap:** $10 of AWS spend for the cost reconciliation. The site is separate and ongoing: a Route 53 zone, and S3 and CloudFront at a low traffic cost, plus the domain's yearly price.

---

### Phase 11B — US regions

**Goal:** a stack in us-east-1, us-east-2 or us-west-2 works like one in ca-central-1, with its frontier models routed through US profiles. Canada stays the default.

**Changes**
- **`vramless scores` (added 2026-12-24):** for each tier's GPU types, AWS's Spot placement score (1 to 10, of the region's best zone) and the Spot price now in each of the four regions, then the account's Spot quota for G and VT instances there: enough for which tiers, what has been asked, and the console link to ask. `--json` has the same. All regions go in one call per GPU type, as AWS limits how many different score requests an account makes in 24 hours. It reads only.
- **`init` asks where the GPU runs**, first, for a stack that isn't set up in AWS (never was, or deleted with `down --remove`; changed 2026-12-25: a stack in the config used to count as set up), with each tier's best score per region and a line when the quota there is too small for any tier. Canada stays the default. It isn't asked with `--region`, `--yes`, `--gpu off`, `VRAMLESS_REGION` or no terminal. A stack that exists in AWS can't change region: `init --region` refuses, and names the ways out.
- **Every zone:** the stack's network takes every zone of the region (up to six), not the first three, as Spot capacity for a GPU is often in one zone only. A stack made before keeps its subnets.
- `init` and `--region` accept the three US regions next to ca-central-1; any other region is refused with the list.
- The stack's country comes from its region (`ca` or `us`), so `routing: auto` and `country` take a US stack's `us` profiles, and a Canadian stack's routing is unchanged.
- The catalog's GPU profiles are the same everywhere: all six GPU types of the tiers are offered in the four regions (EC2's offerings, checked 2026-12-24). The preflight's checks and the cost box take the stack's region.
- The catalog may add Bedrock models offered only in US regions, with the regions they are in, each with its model card and a coding score like the others.
- VRAMLESS.md and the docs list the supported regions, and the regions each frontier model's requests may be processed in from each.

**Done when**
- [x] Tests of the region list, each region's country, `init`'s question and `--region`, and a stack that can't move.
- [x] `vramless scores` golden outputs, plain and JSON.
- [x] Routing tests: a US stack takes `us` profiles under `auto` and `country`.
- [x] `up --dry-run` and `vramless models` golden output for a stack in us-east-1.

**🟠 Live checks**
- [ ] `up` in a US region serves the default model and answers opencode, with the fallback through a `us` profile. Spot placement scores and launches for the region are in `bench/results/spot-<region>-<date>.json`.
- [ ] The budget tier in a US region, if its Spot placement score allows it: Phase 9B's live checks, recorded with the region.

**Needs:** a G Spot quota in the chosen US region.

**Cost cap:** $10.

---

### Phase 11C — Windows

**Goal:** `vramless init`, `up`, `down` and the gateway work on Windows 11, with a release archive and the package managers Windows developers use.

**Why it isn't in v0.1:** the CLI compiled for Windows, but the gateway ran as a launchd or systemd user service (`internal/service`), so `up` refused on any other system, and the tests did not pass there (the usage database could not be opened, and the golden files were checked out with CRLF). It is not shipped until it has run on a Windows machine.

**Changes**
- A Windows user service for the gateway (a Scheduled Task that starts at logon and restarts on failure), behind the same `service.Manager` interface, with `status`, `logs` and `down` using it (Contracts: On the user's machine). `serve` gets the hidden `--env-file` and `--log-file` flags for it.
- File permissions, paths (`%USERPROFILE%\.vramless`, opencode's config location) and the Terraform download for Windows; the secrets files keep their owner-only access through an ACL (`internal/private`). The SQLite URI for a path with a drive letter.
- The console: `ui.Detect` turns on the escape sequences and UTF-8 in a Windows console and puts both back when the command ends; `init` opens the browser with `rundll32`.
- `.gitattributes` checks every text file out with LF, whatever `core.autocrlf` says, so that the golden files compare on Windows.
- GoReleaser builds windows/amd64 and arm64 as zip archives with the agent in `linux-amd64\`; `check-release.sh` checks them, and the Scoop and WinGet manifests against `checksums.txt`; a Scoop bucket (`momoElbn/scoop-bucket`).
- **One-line installs**, like Homebrew's, each from a manifest the release workflow publishes:
  ```powershell
  winget install vramless                                                        # WinGet (a manifest pull request to microsoft/winget-pkgs; the ID is momoelbn.vramless, the moniker vramless)
  scoop bucket add vramless https://github.com/momoElbn/scoop-bucket; scoop install vramless   # Scoop (GoReleaser writes the bucket)
  choco install vramless                                                        # Chocolatey (the community repository moderates each package, so it comes last)
  ```
  The README and the install page show WinGet first, then Scoop, with the `vramless init` and `vramless up` lines after; the quickstart check covers them.

**Done when**
- [x] Unit tests for the service manager's Windows commands against a fake, and path and permission tests that run on Windows (`internal/service`, `internal/private`, `cmd/vramless`); the CI job `test-windows` runs them on `windows-latest`.
- [x] `go test ./...` passes on Windows 11 (run by Claude on the person's machine, 2026-12-18). `go test -race ./...` passed on the `windows-latest` runner in the pull request's CI (#30), and the release dry run built both zips and passed `check-release.sh`. `vramless-agent`'s tests skip themselves there: the agent runs only on Linux.
- [x] `goreleaser release --snapshot` builds both Windows zips and the Scoop and WinGet manifests, and `scripts/check-release.sh` passes on them and fails on a wrong checksum or a zip without the agent.

**Before the tag (the person)**
- [x] The public repository `momoElbn/scoop-bucket` exists (2026-12-18, by Claude at the person's request).
- [x] The secret `SCOOP_BUCKET_TOKEN` in this repository: a token that can write `momoElbn/scoop-bucket`.
- [x] `momoElbn/winget-pkgs`, a fork of `microsoft/winget-pkgs`, exists (2026-12-18, by Claude at the person's request).
- [x] The secret `WINGET_PKGS_TOKEN`: a token that can push to the fork and open a pull request from it. The first WinGet submission is reviewed by a person at Microsoft, so `winget install` works days after the release, not on the day.
- [x] The install page of the site has the Windows commands. The site deploys when this merges, so tag v0.2.0 straight after: until WinGet's reviewer merges the manifest, `winget install vramless` finds nothing, while Scoop works at once; the page shows both.

**🟠 Live checks**
- [ ] On a Windows 11 machine: install from the package, `vramless init`, `up`, one opencode request, `down`. Ends with `schtasks /Query /TN Vramless\gateway-<stack>` finding nothing.
- [ ] The task survives a sign-out and sign-in (the gateway answers again on `127.0.0.1:4141`) and is replaced, not duplicated, by a second `up`.
- [ ] `scoop install vramless` and `winget install momoelbn.vramless` each put a working `vramless` on the PATH, with the agent next to it (`vramless up --dry-run` doesn't say the agent is missing).

**Needs:** a Windows 11 machine.

**Cost cap:** $5.

---

### Phase 11D — One stack on every computer: the Terraform state in S3

**Goal:** a person with more than one computer (a MacBook and a Windows desktop, say) signed in to the same AWS account runs `vramless up`, `down` and `status` for the same stack from any of them, with nothing to copy between them.

**Why:** the Terraform state of a GPU stack was a file in `~/.vramless/stacks/<stack>/`, so only the computer that ran `up` could update or delete the stack. On a second computer, `up` for the same stack name tried to create it again, built a second network, and failed on the IAM role, log group and parameters that exist (found when a second computer was used, 2026-12-19; v0.2.3 made `up` refuse it). A frontier-only stack (`gpu: off`, D25) has no Terraform, so it already works from any computer.

**How it works (D27)**
- The state is an object in a **state bucket** of the account and region, `vramless-<account-id>-<region>-state`, which the CLI makes with the SDK, not Terraform: Terraform needs it before it can run, and it has to outlive the stacks it describes. The module has an empty `backend "s3" {}`; the CLI fills it in at `terraform init` (`-reconfigure`, `bucket`, `key=<stack>/terraform.tfstate`, `region`, `encrypt`, `use_lockfile`). The S3 backend locks the state with an object next to it (`use_lockfile`), so there is no DynamoDB table.
- Next to the state, the CLI keeps `<stack>/stack.tfvars.json`: the variables last applied, which Terraform's state doesn't hold and which `down` and `status` need. `up` writes it before each apply, so that a stack that is half applied can be deleted from any computer.
- A computer's stack directory keeps `stack.tfvars.json` and `account` as a cache. `up`, `down --remove` and `status` bring the cache up to date from S3 first; S3 wins. A stack that S3 doesn't know, with no old state file here, was removed from another computer, and this one forgets it.
- A first `up` in an account and region plans from nothing, asks the usual question, and makes the state bucket only after the answer is yes. `up --dry-run` makes and moves nothing: it plans without the state lock (the lock is an object written to the bucket), and a state from before this phase stays in the directory and is planned from there.
- **A state from before this phase** (`terraform.tfstate` in the stack's directory) moves to S3 on the next `up` or `down --remove`, which says so. The variables go first, the state is read back from S3, and only then is the old file renamed `terraform.tfstate.moved-to-s3`. It is not moved when S3 already has a state for the stack (the two are never merged: the error names both), and `up` does not move one that lacks the instance group while the group is in AWS: that is the leftover of a failed attempt, not the stack's state. `down --remove` moves it anyway, because destroying it is how it goes away.
- A stack set up by an older Vramless on a computer that hasn't moved its state yet has no state in S3: `up` and `down --remove` on another computer refuse, and say to run `up` on the first one with this version.
- The bucket is versioned (a state can be put back), encrypted, closed to the public and to plain HTTP, and tagged (`vramless:stack=shared`, `vramless:version`, `vramless:managed=true`, so `make cloud-leaks` lists it). `down --remove` deletes the stack's objects and keeps the bucket. `down --remove --purge` also deletes the bucket, with its earlier versions, when no stack has a state in it.
- The region comes from each computer's config, as before: every computer has to use the same one. A stack remembered in another region is refused, as before.

**Changes**
- `internal/awsx`: `StateBucketName`, `EnsureStateBucket` (made once and finished if a run stopped halfway: the tags are set last and mark it done), the objects of a stack (`StateKey`, `VarsKey`, `StackKeys`), and the S3 calls it needs, with the fake.
- `internal/tf`: `Remote`, passed to `Open`; the module's S3 backend is taken out when there is none; `Apply` hands the variables to `Remote.SaveVars` before it applies; a lock timeout on plan, apply, destroy and state rm; `Deployed` reads a stack as set up from its recorded variables or an old state file.
- `internal/stackstate` (new): `Prepare`, `Pull`, `Store.Remote`, `Store.Remove`, `Store.DeleteBucketIfUnused`, and the move of an old state with its guards.
- `up`, `down` and `status` use it; `up`'s check of the instance group against the state (v0.2.3) now says what an old state on another computer means.
- `docs/multiple-computers.md`, and PLAN.md and the decision (D27).

**Not in this phase**
- The usage database (`vramless cost`, the session report) stays on each computer: a person's report covers the sessions of the computer it is run on.
- Each computer's `config.yaml`, gateway service and opencode config are its own. A second computer that runs `vramless init` and `up` with a different model or limits than the first sees the usual plan and question, and changes the stack for both.

**Done when**
- [x] Unit tests, against the fake AWS, for the state bucket (made, finished, left alone), the stack's objects, the move of an old state and each way it is refused, and the pull. `internal/awsx`, `internal/stackstate`, `internal/tf`.
- [x] Command tests with two computers on one fake account: the second `up` makes nothing new, `down --remove` from the second deletes what the first made and the first then reads it as gone, `status` shows it, an old state moves on `up` and on `down --remove`, `--purge` deletes the state bucket with the last stack and not before, a dry run changes nothing, and the bucket is made after the question.
- [x] `terraform fmt` and `validate` pass with the backend block, and Terraform 1.17.3's `init` takes the flags the CLI passes (`use_lockfile` and the rest) and rejects an unknown one.
- [x] `make lint test` green and CI green (the pull request's CI, 2026-12-19: lint, terraform, test with `-race`, test-windows, release dry run).

**🟠 Live checks**
- [ ] On the computer that set up a stack with an older version (the MacBook): update, then `vramless up`. It says the state moved to S3, `aws s3 ls s3://vramless-<account>-<region>-state/<stack>/` lists the state and the variables, and the old file is renamed.
- [ ] On a second computer (the Windows PC), signed in to the same account: `vramless init`, then `vramless up` makes nothing new (no second network, no error), `vramless status` shows the stack, a request goes through, and `vramless down` there turns the GPU off for both.
- [ ] `vramless down --remove` from the second computer deletes the stack, and `vramless up` on the first sets it up again from nothing.
- [ ] Two `up`s at the same time: the second waits for the lock or stops with Terraform's lock message, and neither damages the state.
- [ ] `vramless down --remove --purge` ends with `make cloud-leaks` showing nothing, the state bucket included.
- [ ] On a computer with no stack in the account and region, `vramless up` makes the state bucket only after the question, and `aws s3api get-bucket-versioning`, `get-bucket-encryption`, `get-public-access-block` and `get-bucket-policy` on it show the settings (AWS accepted the policy next to the public-access block).

**Needs:** two computers signed in to one AWS account, and one stack set up by an older version.

**Cost cap:** $5.

---

### Phase 11E — Desktop notifications on Windows

**Status:** built and released in v0.5.8 (2026-12-27, pull request #80). Two live checks are open: a real handover, and Do Not Disturb.

**Goal:** the two gateway notifications (the GPU is ready; AWS reclaimed the GPU) appear on Windows 11 as toast notifications with Vramless's name and icon, as they do on macOS and Linux, and `vramless notify-test` works there.

**Why it is separate:** Phase 11C makes the gateway run on Windows; until then there is nothing to notify from. Toasts need an identity (macOS needed a signed app for the same reason), so they are their own piece of work, built and checked on a real Windows machine.

**Needs:** Phase 11C merged. `internal/notify` (the Notifier interface, `Handover`, `notify-test`) is unchanged; this phase adds a Windows notifier behind `notify.New("windows", …)`, which returned "unavailable" before it. `notify.RunFunc` gets the variables to add to the program's environment, which the toast's text needs.

**Changes**
- **A toast through PowerShell, no CGO and no new dependency for the toast itself.** The notifier runs `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand <script>`, a fixed script that builds a `Windows.UI.Notifications.ToastNotification` from the title and body passed in the environment (`VRAMLESS_TOAST_TITLE`, `VRAMLESS_TOAST_BODY`), never spliced into the script, so no notification text is ever parsed as PowerShell. The script is a constant in the package and a test pins it. It calls no cmdlet, because a `PSModulePath` inherited from PowerShell 7 can keep Windows PowerShell from loading its modules. PowerShell gets 20 s, not the 5 s of the other systems, and no console window: the gateway has given up its own, and Windows would open one for each toast.
- **An identity.** Before each notification, the notifier registers an AppUserModelID, `Vramless.Gateway`, under `HKCU\Software\Classes\AppUserModelId` with `DisplayName` "Vramless" and `IconUri` pointing at an icon the CLI writes to `%USERPROFILE%\.vramless\vramless.png` (embedded, written by rename like the macOS helper). Without it a toast shows as "Windows PowerShell". The registration is per user and needs no administrator rights; `golang.org/x/sys/windows/registry` is the only addition.
- **It must run in the user's session.** The Scheduled Task of Phase 11C runs "only when the user is logged on", which is what lets a toast show; the notifier checks nothing else. A task that runs without a session, a machine in Focus assist and a user who turned Vramless off in Settings all make the toast go to the Action Center or nowhere: PowerShell's exit status and error text come back to the gateway, which logs a warning and never fails a request, as on macOS and Linux. Windows reports no error for a toast it doesn't show, so the script reads the notifier's `Setting` afterwards and fails when notifications are turned off for Vramless or for the person.
- **`vramless notify-test`** shows both toasts on Windows, says when PowerShell is missing or blocked, and names Settings > System > Notifications as the place to turn Vramless on.
- **Docs:** `docs/frontier-models.md` and the site's "How it works" page say "macOS, Linux and Windows", `docs/install.md` says how to remove the registration, and Phase 10C no longer says Windows has none. The choice is D40.

**Done when**
- [x] Tests on every OS with a fake runner: the PowerShell command line (the fixed script, the text only in the environment, a title or body full of quotes, `$(...)`, backticks and newlines arrives unchanged), a missing `powershell.exe` is "unavailable", a failing one is a returned error, and the Windows notifier is chosen for `goos == "windows"`.
- [x] Tests that run on `windows-latest` in CI: the AppUserModelID registration writes and reads back the right keys under a test key, and the icon is written once and replaced by rename.
- [x] `notify-test` golden output for the three cases (sent, unavailable, failed) on Windows.
- [x] `make lint test` passes, and the CI job `test-windows` runs the new tests. (CI of pull request #80, 2026-12-27.)

**🟠 Live checks**
- [x] On a Windows 11 machine: `vramless notify-test` shows two toasts headed "Vramless" with the Vramless icon, and both stay in the Action Center (2026-12-27, on the person's PC, run by Claude; the person saw them: docs/live-checks.md).
- [ ] A real handover on Windows with a fallback on (`vramless up`, a question while the GPU starts): the "GPU model is ready" toast appears once when it is ready, from the gateway's Scheduled Task, not from an interactive shell.
- [ ] With Focus assist on, the gateway keeps answering and the log has no error for the missing toast.

**Cost cap:** $0 for the notifier itself; the real handover check is a normal `up` (a few dollars at most, against Phase 11C's cap).

---

### Phase 11F — Desktop app, the main way in

**Status:** built and released in v0.6.0 (2026-12-30, pull requests #82 and #89). Every live check is open.

**Goal:** a person downloads Vramless as an app and does everything in its window, without a terminal: connect AWS, install opencode, set up the GPU, add a folder, describe a change, watch the agent work, approve its commands, read the diff, and start or stop the GPU. The design is `mockup/` (`mockup/DESIGN.md`).

**Why it is separate:** the CLI and the gateway don't change. The app is one more client of opencode and of the stack.

**Needs:** Phase 11E merged, and opencode 2.x.

**Changes**
- `internal/app`: the contract above. The interface is plain HTML, CSS and JavaScript in `internal/app/ui`, with no build step and one dependency, the terminal.
- `vramless app`, the first of the everyday commands. It opens a native window of its own, never a browser (D41): on Windows with WebView2, which is part of Windows 11, through `github.com/jchv/go-webview2` (pure Go, MIT). Its profile is `~/.vramless/app-window`.
- **It is what people download** (D44). `packaging/` makes `Vramless-macOS.dmg` (one `Vramless.app` for both processors, with the CLI and the agent inside), `Vramless-Windows-x64-Setup.exe` and `-arm64-` (NSIS, for one person, no administrator rights), and GoReleaser makes `Vramless-Linux-<amd64|arm64>.deb` and `.rpm`. All are on the release and in `checksums.txt`, and CI installs, opens and removes them. The Homebrew cask installs the app and the command, and the site gives it first on a Mac (D71); WinGet the setup program, and Scoop and the archives stay. On Windows `vramless-app.exe` starts `vramless app --background` without a console window, with the log in `~/.vramless/app.log`. With the secrets `MACOS_CERTIFICATE`, `MACOS_CERTIFICATE_PASSWORD`, `APPLE_ID`, `APPLE_TEAM_ID` and `APPLE_APP_PASSWORD` the macOS app is signed and notarized; without them it is signed ad hoc.
- **It needs nothing first.** The window opens at once. The first run is guided (D49): a welcome, then the tools (opencode and `gh`, and git when it is missing, each with an Install button), and then what the answer needs: the accounts, OpenRouter (D88), AWS, GitHub and the GPU. Every step can be skipped, and someone who has a GPU setting or a project never sees it. Later, without opencode, a pop-up installs it (D45). AWS is a sign-in in the browser (D46), in the first run and whenever a sign-in has ended; an action that needs one goes on by itself afterwards. OpenRouter is connected the same way. Settings also delete everything from AWS, install the `vramless` command (macOS, from the disk image) and say when there is a new version.
- **Every model has its maker's logo**: Qwen, Muse, Amazon, Claude, DeepSeek, Kimi and MiniMax (`internal/app/ui/logos`, with their sources).
- `python packaging/icon.py <Chrome>` draws the icons from the logo, every size from the vector: `Vramless.icns` for macOS, on Apple's grid, the 256 px `vramless.png` for Windows and Linux, and the Windows setup program's `vramless.ico`.
- The icon and the Windows manifest are in `cmd/vramless/rsrc_windows_*.syso`, made with `go run github.com/tc-hib/go-winres@v0.3.3 simply --icon internal/notify/windows/vramless.png --manifest gui --arch amd64,arm64 --product-name Vramless --file-description Vramless --out cmd/vramless/rsrc`. A release makes them again with its version (`packaging/windows/details.sh`, D96).
- **macOS and Linux** (D43): `cmd/vramless-window`, built without CGO through `github.com/ebitengine/purego` (Apache 2.0), with WKWebView on macOS 12 and later and WebKitGTK 4.1 (or 4.0) on Linux. The archives and the Homebrew cask carry it next to `vramless`. On macOS the first `vramless app` puts `Vramless.app` in `~/Applications`: the window with Vramless's name and icon, signed on the spot with `codesign`, which the Dock and Spotlight can open. Next to the whole app from the disk image or Homebrew there is only one Vramless: that bundle goes to `~/.vramless/window` instead, and the whole app deletes the one that was made in `~/Applications` before it. On Linux it adds Vramless to the applications menu (`~/.local/share/applications/vramless.desktop` and its icon). Without WebKitGTK the command says which package to install; it never opens a browser instead.
- **It looks like `mockup/`**, with real data behind every part. `tokens.css`, `app.css`, `views.css`, the icons and logos are the mockup's own files, with the computer's fonts instead of the mockup's (D58); `ui.css` holds what only the real app has: among others the faint light behind a conversation and the main buttons outlined in white (D82).
- **Projects and tasks.** A project is a folder the person added; a task is an opencode session in it. By default a task works in its own copy of the repository (a git worktree) at the latest default branch of `origin`, so that two tasks don't meet and the project's folder stays as it was. The agent makes and names the branch, and the task shows it (D52). A task is settled with its check button or by the merge of its pull request, and waits under "Settled" to be taken up again (D53) or deleted (D86). Without a commit, or when the person turns it off, it works in the folder.
- **A task.** The conversation as it is written, the person's messages on the right and the agent's on the left, each tool call as one line that opens, the approval of a command, Build or Plan, each with its own model (with hybrid on, the frontier model plans unless another is chosen, D57), who answers while the GPU isn't ready, a menu with Vramless's models and opencode's apart and only the catalog's from Bedrock (D48), the efforts that model takes (D56), the permissions, the branch, the cost, Stop, the changes, and the pull request. A new task is written at the bottom of the window, where a task has its text box (D78), and is on the screen as soon as it is sent, with the step it is on, and it never starts by itself on a model that opencode hosts (D51). While the agent works, one sentence of what it thinks; at the top right, a box with the branch, the changes, the pull request and the subagents (D47).
- **Permissions** are opencode's rules, set on the session: ask for everything, ask before commands (the default), full access. "Always allow" says the pattern opencode saves. The agent asks its questions with opencode's question tool, and the window shows them with a button for each answer (D92). A task started from an issue asks before commands even where new tasks have full access, since the issue is someone else's text.
- **Setup.** One screen: a GPU and a region by AWS's score and price, Canada only, the model, and the frontier model. It opens the first time and from the settings, on a GPU and a context that the account's Spot quota allows; what needs more is grey, and a line says the quota, the one recommended (what every GPU here fits in) and links to AWS's page. Save keeps the choice without starting it, and the GPU card then starts it in one click. Start, here or on that card, is the only thing in the app that creates resources in AWS, and the screen says so. "Delete from AWS" asks once more, and keeps the model's files unless the person says otherwise.
- **GPU card.** The state, Start, Stop, the idle time and what today cost. Start and Stop are for the GPU alone: the gateway starts with the app and stops when its window closes, so the frontier models always answer (D54). The app runs `up` and `down` with the hidden `--keep-gateway`, and the stack's directory holds `gpu-off` (the gateway may not wake the GPU) and `gateway-app` (`open` or `closed`: the gateway is the app's; missing: a terminal's). A start is a bar that fills, with the step it is on and the bytes copied, from what AWS and the agent report (D50). A message for the GPU's model starts a GPU that is off.
- **GitHub, usage, settings and the terminal** as in the mockup. The terminal is a shell of opencode in the project's folder, also for a task that works in a copy, drawn by xterm.js 6.0.0 and its fit add-on 0.11.0 (MIT), whose files and licence are in `internal/app/ui/vendor/xterm`.

- **For everyday work.** Undo back to any of the person's messages, pictures, `@` for a file, `#` for a pull request, comments on a line of the changes, answers with colored code and tables, the model that gave each answer, how full the context is, and "Start building" after a plan (D63). Notifications while the person is elsewhere, "Keep it on" before the GPU turns off, a start that waits for the last GPU when the quota fits one, a daily limit (D61), the disk space of settled tasks (D62), and updates in one click (D60).
- **Skills** (D64): opencode's own, listed and written on a page of the app, and asked for with `/` in a message. One comes with the app, `delegate`: the task's model leads helpers and reviews their work (D87).
- **The GPU models read pictures** (D59).

- **Teams** (D66). The app looks for a team as soon as AWS is connected, so the setup's GPU step offers it at once, next to a GPU of one's own. Joining asks the context, a name, and the frontier model: fallback, hybrid, both or neither. The settings offer it later, and move between the two.

**Not in this version:** answering a review, cloning a repository, and changing the GPU that a team shares.

**Done when**
- [x] Tests: no cookie, a wrong key, another `Host` and another `Origin` are refused; the proxy adds the password, lets only its list through and streams events without waiting; preferences are written for their owner only; opencode ends when the app ends; the GPU's states come from a fake AWS; Start refuses a stack that isn't set up; a copy, a pull request (with a local repository in GitHub's place) and the setup's saves.
- [x] A task on a real opencode and a local model, in the interface: a prompt, an edit, a command that asks, its approval, and the diff.
- [x] The first run on a computer with nothing: the window opens, installs the real opencode 2.6.7, signs in to a pretend AWS, sets up and does a task. Tests: both AWS sign-ins against a pretend AWS, the files they write, a changed download refused, opencode missing, too old, failing and restarted.
- [x] The installers, in CI: `Vramless.app` from the disk image and from the cask, the Windows setup and its removal, and the Linux package each open the app with nothing else installed.
- [x] The window's program opens a page, sees the end of the app and ends, on a real macOS and on Linux with a virtual screen (CI, `cmd/vramless-window`).
- [x] The app updates itself in CI on a real macOS and Windows: the release's own installer over the open app, which then opens again (`TestRealInstaller`).
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] A picture is read by each GPU model that is offered (Glimmer on the g7.2xlarge and the g7.4xlarge first, where memory is short), next to its drafter and its whole context, at about the speed in the catalog (D59).
- [ ] "Keep it on" gives a real GPU its whole idle time again, and a Start right after a Stop waits for the last GPU on a quota that fits one.
- [ ] macOS: a notification while another program is in front, none while the app is; and from a release, the update to the next one.
- [ ] A second person's app finds a real team after the AWS sign-in, joins it, gets an answer from its GPU, disconnects, and moves to a GPU of their own and back (D66).
- [ ] The setup screen on a real account: the scores, Start, and a wrong AWS profile says what to do.
- [ ] A pull request from a task, and Merge.
- [ ] With a deployed stack: Start from the app, a task answered by the GPU, the idle time counts down, Stop.
- [ ] Sign in with AWS, and through a company, on a real account; "Delete from AWS" leaves nothing (`make cloud-leaks`).
- [ ] Connect GitHub from the app on a computer without `gh`.
- [ ] Windows: the setup program, then the app from the Start menu, with its name and icon; closing it leaves no process running; uninstalling removes it.
- [ ] macOS, on a MacBook: the disk image, dragged to Applications, opens the app with its name and icon in the Dock; copy, paste, the folder dialog and the terminal work; closing it leaves no process running; it opens the same way from Spotlight.
- [ ] Linux, on a desktop: the same with the `.deb` or `.rpm`, from the applications menu.

**Cost cap:** $0 to build; the live check is a normal `up`.

---

### Phase 11G — The models you already have

**Status:** built and released in v0.8.0 (2026-12-30; D67, D68, D69, D72).

**Goal:** the app is useful without a GPU in AWS. A person connects the Claude, ChatGPT, Gemini or GitHub Copilot account they pay for, or the model server on their own computer, and one model can lead while others do the work: Claude plans and hands jobs to a local Qwen.

**Why it is separate:** nothing in AWS, the gateway or the catalog changes. opencode already reaches all of these. This phase puts them in the window.

**Needs:** Phase 11F. For Claude, opencode 2.2.3 or later; Claude Code must be 2.1.248 or later when it is there already.

**Changes**
- **Accounts** (D67). Settings, and a step of the first run, list Claude, OpenAI, Google and GitHub Copilot, each with Connect and Disconnect:

  | Account | How it connects | What it uses |
  |---|---|---|
  | Claude | Anthropic's own program, which the app installs when it is missing (D72): `claude auth login`, then opencode's `claude-agent` | The person's Claude plan |
  | OpenAI | opencode's "Sign in with ChatGPT", in the browser | The person's ChatGPT plan |
  | GitHub Copilot | opencode's device code, typed at GitHub | The person's Copilot plan |
  | Google | An API key from Google AI Studio (Phase 11J adds the account itself) | Billed per token |

  An API key for Claude and OpenAI works the same way as Google's, and xAI, Mistral and DeepSeek take a key under "Another service". An account that opencode has already is there from the start.
- **Your own hardware** (D68). The first run's Models step and the settings have "Find it". It looks for an OpenAI-compatible server on this computer, whatever the engine and the port, or takes an address. It reads the models and the context they run with from the server, and uses the only one there is without asking (D83, 2026-12-31). It needs no AWS account. A server that wants a key isn't supported yet.
- **Contract.** Both are in [the app's contract](#contracts), with `local` and `helper` in the prefs: they belong to this computer and work without a stack, so they aren't in `config.yaml`.
- **Helpers** (D69). "Helpers" in the settings names the model that they run on: none (the default), or any model in the menu. The app adds one subagent, `helper`, with that model and a description that tells the lead to give it well-defined work, with the files, the limits and how to check it. The description asks for two at most at once. The box at the top right, the panel and the conversation show every subagent with its model under its line.
- **The model menu** has a heading for Vramless, for "Your computer" and for each account (Claude, OpenAI, Google, GitHub Copilot), then opencode's hosted models. An account's heading says where the code goes, and its models say what pays: "Your Claude plan". It shows the newest of each line first, and the rest on request.
- **The GPU card** without AWS shows the model on the person's own hardware instead. A daily limit (D61) counts only what AWS bills.
- `docs/own-models.md`, and a line on the site's Privacy page.

**Not in this version:** starting or stopping the local model server, downloading models, and Claude Code, Codex, Gemini CLI or Copilot CLI as agents of their own.

**Done when**
- [x] Tests, with a pretend opencode: connect, cancel, a refused sign-in and disconnect for each account; a key is in no log, no file of Vramless and no answer to the window; `/api/oc/credential` and `/api/oc/integration` answer 404.
- [x] A local server is found, saved, gone and back again; one that isn't OpenAI-compatible says what is wrong.
- [x] On the real opencode, a task led by one model gives a job to `helper` on another, and the answer comes back (scripted models).
- [x] The first run ends in a working task with no AWS account.
- [x] Claude connects only through the unmodified Claude Code and its own sign-in (D72). On a computer without it, one button installs it and goes on to the sign-in.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] Each account, on a real one: connect, a task, disconnect.
- [ ] Claude leads and a Qwen4 on the person's own graphics card does the edits, in a real repository.

**Cost cap:** $0 on AWS.

---

### Phase 11H — The app on another computer

**Status:** built and released in v0.8.0 (2026-12-30; D70, D73, D74). The live checks are open.

**Goal:** the window is on a laptop, and everything it works with is on the desktop at home: projects, agents, terminal, git and the local models.

**Why it is separate:** 11G is useful on one computer. This opens a door into a computer that can run any command, so it gets a review of its own.

**Needs:** Phase 11G.

**Changes**
- **A server without a window.** `vramless host` starts what `vramless app` does, without a window, and `vramless host --install` keeps it running from sign-in to sign-out with `internal/service`, as the gateway is (launchd, systemd, Windows' Task Scheduler). Settings has the same as two switches, "Let my other computers use this one" and, under it, "Start Vramless when I log in to this computer" (D97). Both are off by default. An app opened on that computer joins the running server, so both windows show the same tasks.
- **Pairing.** The host shows its address and a code of 16 letters and digits, good for one computer and ten minutes, and gone after five wrong tries. The other computer enters both. Each side proves that it knows the code over that very TLS connection (`ExportKeyingMaterial`), so a computer in the middle is found out. Then they keep each other's public key, and the code is never used again.
- **The connection** is TLS 1.3 with a key on both sides, checked against the paired one. The laptop's own local server speaks to the host and the window only to its own server, so every check of the app's contract (key, cookie, `Host`, `Origin`) stays as it is.
- **Where it listens.** Only on private addresses: the home network's and a private network's such as Tailscale. It refuses a public address, and there is no setting to change that. It never opens a port in the router.
- **What stays on the laptop:** the window, notifications, links that open in the browser, updates and the menu. **What moves to the host:** everything else. Signing in to AWS, GitHub or an account opens the page on the laptop when the service allows it, and else says to do it at the host.
- **A switcher** at the top of the sidebar lists this computer and the paired ones, with their state. (Since D85 the sidebar has the projects of all of them instead.) A project belongs to one computer. "Add a project" on a host lists the host's folders in the window, from the person's home folder, since the system's dialog would open on the wrong screen.
- **When the line drops,** the agents go on. The window says "Connecting to <computer>", then shows what happened meanwhile. A task that waits for an approval waits.
- **Removing a computer,** on either side, ends its connections at once. The host lists the paired computers with the time each was last there.
- **Contract.** [Another computer](#contracts), with `~/.vramless/host.json` for its owner only. Changing `host` needs a window on that computer: a paired one can't let others in.
- Both sides compare versions, and the older one says that it needs an update.
- **An icon in the tray** while others may use the computer (D74), since the app then goes on without a window.

**Not in this version:** a phone or a browser as the window, waking a computer that sleeps, a relay of ours, and more than one person on a host.

**Done when**
- [x] Tests: no key, another key, a removed key, a wrong, used or old code, a computer in the middle, a public address, and a paired computer that asks to pair another are all refused.
- [x] Two servers on one machine: pair, a task with an edit and an approval, the terminal, the line cut and back, remove.
- [x] `vramless host --install` starts after a sign-in and is gone after `--uninstall`, in CI on macOS, Windows and Linux.
- [x] A security review of the change (`/security-review`), with its findings in the pull request.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] A MacBook works on a Windows desktop at home, and over a private network from elsewhere: a task, its terminal, a folder, a pull request.
- [ ] The laptop sleeps during a task and shows its result after waking.
- [ ] The desktop's screen is locked, and the laptop goes on. Its tray icon names the laptop, opens the window and turns it off.

**Cost cap:** $0.

---

### Phase 11I — Without a GPU, from the first screen or later

**Status:** built and released in v0.8.0 (2026-12-30; D75). The live checks are open.

**Goal:** the app fits a person with an AI account, a person with their own hardware and a person with a GPU in AWS equally well, and one who changes from one to another. Someone who relied on a GPU in AWS and bought better hardware switches in the settings.

**Why it is separate:** 11G made the other models work. This makes them a first choice, without AWS in the way.

**Needs:** Phase 11G.

**Changes**
- **The welcome** asks what should answer the tasks: an AI account, your own hardware or a GPU in AWS. The steps follow from it: AWS and the GPU are steps only for the third.
- **Settings, GPU, "Use no GPU".** The GPU turns off, and new tasks go to the person's own hardware first, else to their AI account. A task that had the GPU's model moves with its next message. Without either, the app asks to connect one first, and also offers a frontier model alone (Phase 10D).
- **What is in AWS** is kept, for a way back with one button, or deleted. Keeping it needs no AWS sign-in.
- **"Use it again"** in the same place brings the GPU's model and the frontier models back.
- **The GPU card** shows the model that answers and how it is paid for, and doesn't ask for a GPU.
- **Contract.** `no_gpu` in [the app's prefs](#contracts): it belongs to this computer, not to the stack.

**Not in this version:** the same choice for the `vramless` command, which is about the stack.

**Done when**
- [x] Tests: with `no_gpu` opencode has no key of the stack, the gateway stops, the status is `none` also when signed out of AWS, a GPU that is on is still shown, and `false` brings the gateway and the key back.
- [x] Tests: which model answers next, a task that had the GPU's model, and the steps of each way through the first run.
- [x] In a browser, with a pretend server: each way through the first run, keep, delete, a refused delete, nothing connected yet, and back to the GPU.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] A person with a GPU in AWS switches to a local model while signed out of AWS, does a task, and goes back.
- [ ] "Delete it from AWS" in the same dialog: `make cloud-leaks` lists nothing afterwards.

**Cost cap:** $1 on AWS.

---

### Phase 11J — A Google account, through Antigravity

**Status:** built and released in v0.8.0 (2026-12-30; D76). The live checks are open.

**Goal:** a person with a Google account uses its Gemini plan in the app, as others use their Claude or ChatGPT plan, instead of paying for an API key.

**Why it is separate:** Google allows it only through Antigravity, its own agent (D67). The other accounts go through opencode, so this is a second agent behind the same window.

**Needs:** Phase 11G.

**Changes**
- **Settings, AI accounts, Google, "Connect".** The app installs Antigravity when it is missing, from Google and checked against Google's list. Antigravity then opens its own sign-in on Google's page. An API key still works as before, and both can be connected.
- **The dialog says** that Google may use what is sent to improve its products and that people there may read it, with a link to Google's terms.
- **The model menu** lists the account's models under "Google", with "Your Google account" as what pays.
- **A task of theirs** looks like any other: the conversation, the changed files, the commands to approve, Build and Plan, the effort, skills, pictures, a copy of its own and a pull request.
- **A task stays with its agent.** In a task the menu has only the models of the agent that runs it, and says that others need a new task.
- **What it asks.** The task's permissions answer for the person where they can. "Always allow" is for that exact command in that task, and never changes Antigravity's own settings. A question with choices shows them.
- **Contract.** [The app's API](#contracts): Antigravity's tasks are beside opencode's.

**Not in this version:** in Antigravity's tasks undo, "Compact" and helpers; and what is left of the account's limits.

**Done when**
- [x] Tests, with a pretend `agy`: connect with and without the program, an old one, a refused sign-in, disconnect; the sign-in's page is not in the log.
- [x] Tests: a task with text, edits, commands, approvals, a question, a message while it works, stop, an error, and the same conversation after the app was closed.
- [x] Tests: both agents' tasks, models, approvals and events arrive in one list and one stream, and no call for one reaches the other.
- [x] In a browser, with the real server and a pretend `agy`: connect, a task from the first message to the last, and the menus.
- [x] The real Antigravity 1.6.6, not signed in: it is installed, starts, says that it needs a sign-in, and ends with the app.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] Connect a real Google account from the settings, on a computer without Antigravity.
- [ ] A real task: an edit, a command to approve, and a second message after the app was closed and opened.
- [ ] Disconnect: the models leave the menu, and `agy` in a terminal is still signed in.

**Cost cap:** $0 on AWS.

---

### Phase 11K — OpenRouter for when a plan runs out

**Status:** built and released in v0.9.2 (2026-12-31; D88, D89). The live checks are open.

**Goal:** a person with a subscription and no graphics card goes on with a cheap open model when the plan reaches its limit, and sees how much of the plan is used.

**Needs:** Phase 11G.

**Changes**
- **The first run** asks what answers: a subscription, OpenRouter, one's own hardware or a private GPU in AWS. The first two have a step that takes an OpenRouter key and shows the proposed models with their prices.
- **AI accounts** has OpenRouter, and the model menu its models, with prices.
- **A task at a plan's limit** says when the plan is back, and offers to go on with an OpenRouter model, to choose another one, or to wait.
- **The Claude plan's usage**, session and week, on the Usage page and on the card at the bottom left.
- **Contract.** [The app's API](#contracts): `openrouter` among the accounts, `backup` and `openrouter` in the prefs, `/api/openrouter/`, `/api/app/openrouter/models` and `/api/app/plans`.

**Not in this version:** the usage of a ChatGPT, Copilot or Google plan; OpenRouter for Antigravity's tasks.

**Done when**
- [x] Tests: the relay sets both rules and passes on no other header; settings with and without a key; prices and their cache.
- [x] Tests, with the real opencode and a pretend OpenRouter (`VRAMLESS_OPENCODE_TEST`): every request has both rules and no app header, also with a project that asks for something else.
- [x] Tests: the steps, the proposed models, and which task stopped at a plan's limit.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] A real OpenRouter key in the first run: a task with an edit, and OpenRouter's activity shows the request.
- [ ] A real plan limit: the card, its reset time, and the task going on with an OpenRouter model.

**Cost cap:** $0 on AWS.

---

### Phase 11L — For everyday work

**Status:** built, and released in v0.10.0 (2027-01-01). One PR for each part. The live checks are open.

**Goal:** a person can use the app as their main coding tool: an agent asks, shows what it made, follows the project's rules, and looks after a pull request by itself.

**Needs:** Phase 11G.

**Changes**
- **Questions with buttons** (D92). The agent's question stands above the message box, with a button for each answer.
- **The project's instructions** (D93): a `CLAUDE.md` that isn't committed, what it imports, and `CLAUDE.md` for a Google account's tasks.
- **Pictures, videos and pages in an answer** (D94). The agent writes `![what it is](path)`, and the answer shows the file.
- **Watch this pull request** (D95). A switch on the pull request: the agent gets failed checks, conflicts and what reviewers write, and fixes them, also while the window is closed. Merging is a switch of its own, off by default.

**Done when**
- [x] Tests: a question of a task and of a subagent, several questions, one that depends on another, more than one answer, an answer in the person's words, and a task from before.
- [x] Tests: each place the instructions can be, imports of imports, in a circle and out of the project, secrets, and a file that is too large.
- [x] Tests: what may be shown and what may not, a link out of the project, a part of a video, an address that was changed, what another computer's agent shows, and the agent's settings next to the person's own.
- [x] Tests: a failed check with its log, a fix that wasn't pushed, three tries, whose comments count, bots, conflicts, what may be merged, Plan mode, the daily limit, and each way the watching ends. The app goes on without its window while it watches.
- [x] `make lint test` passes.

**🟠 Live checks**
- [ ] A question from Claude and one from a model on the person's own hardware, answered with a button and in words.
- [ ] "Show me a chart of …" in the Mac's window: a picture, and a page that can be clicked.
- [ ] A real pull request with a check that fails: the switch is on, the window is closed, and the agent fixes it. The menu bar names the pull request.

**Cost cap:** $0 on AWS.

---

### Phase 12 — Team mode on one shared GPU (Auto Scaling group, no Kubernetes)

**Goal:** a team shares one scale-to-zero GPU, seamlessly: `vramless up --tier team` creates, joins or resumes the team, and joining or leaving is one command. There are **no admins, no IAM roles or groups and no approvals** — the AWS account is the trust boundary, and every member uses their own existing credentials. There's no EKS control plane and no load balancer, so the idle cost stays at the solo level. A group too big for one GPU is Scale mode (Phase 13A).

**How it works:** the solo stack, shared by several people.
- Every member runs the normal local gateway on their laptop, and the agent on the GPU is **unchanged**: it keeps checking the one shared stack API key and forwarding to vLLM. Per-member usage is attributed at each member's own gateway, not by the agent.
- The team's shared state — who has joined, the context each reserves and what each has used — lives in a DynamoDB table the stack's Terraform makes (`team = true`), so every computer signed in to the account sees the same team. There is no per-member IAM: a member's access is their own account access.
- **One server, reserved contexts.** The vLLM server runs at the Team model's measured maximum context. A member's 512K or 1M is *not* a separate server: it is the limit opencode is told and the admission slot the member holds. A 512K session takes one context unit, a 1M session two; admission counts units against the GPU's budget. `WithContext` is never used for a member (it would rewrite `--max-model-len`); `up` sets only the model's `Context` and `MaxOutput` so opencode plans around the member's limit while the server keeps running at the maximum.
- **Capacity is measured, not guessed.** How many units the GPU holds comes from the newest committed `team-capacity` result **of the model the team shares** (Phase 13; `bench/results/team-capacity-<model id>-<date>.json`, and the first one, without a model in its name, is Qwen4's). A model without one has no budget: nothing is enforced and no number is claimed. With Qwen4 it is **10 units** (`bench/results/team-capacity-2026-12-24.json`): 5 people at 1M or 10 at 512K, or a mix. That is with every context full and everyone asking at the same moment; 12 sessions passed at 512K, but the budget has to hold for both sizes. With no result nothing would be enforced and every join admitted. The repo's rule is that a number appears only with a committed result behind it.
- A member's gateway sends a heartbeat (~every 30 s) so `status` and admission count it active; a member whose gateway stops reads as offline after the window and releases its reservation. Usage rows survive a `leave`, so the reports keep history.
- **The security group is the team's too.** Each member's gateway writes its computer's public address to its member item, and port 443 is open to exactly the addresses of the members heard from in the last 24 hours. Every gateway checks the rules each minute, so a rule someone else removed comes back, and a member who moves, leaves or is away for longer loses the old one. A gateway writes its address before it changes a rule, and reads the rules before the members, so two members joining at once don't remove each other.
- **The GPU's settings are the team's.** The recorded variables in S3 say what the team runs: the model and its revision, the instance types, `idle_timeout`, `max_uptime`, the Vramless version and the agent. `up` on an existing team plans with those, so joining or coming back never changes or replaces the GPU, whatever this computer's config, version or agent. `up --team-update` is the one way to change them; it is refused while another member's gateway is connected, and its question says it changes the GPU for every member. A plan that still makes the instance group or the team table finishes a first `up` that stopped halfway, and needs no flag.
- One GPU per stack (ASG max 1). The 96 GB GPU is meant to hold several people coding at once, each with a long context. With ordinary conversations, which start at 100,000 tokens and grow, 32 at the same moment (the most tried) kept every session at 44 tokens/s or more, and the first token within 5.7 s at p95 (`bench/results/team-everyday-2026-12-24.json`). A team that needs more than one GPU uses Scale mode (Phase 13A); hybrid mode, which moves planning to a frontier model, also takes load off the GPU.

**Changes**
- `deploy/terraform/solo` gains a `team = true` variable that adds one on-demand DynamoDB table (`vramless-<stack>-team`, hash key `pk`, tagged, destroyed with the stack). **No per-member IAM is made:** the account is the trust boundary. The API keys stay in SSM, so no secret enters Terraform state.
- `internal/team`: the `Store` — `Join`, `ChangeContext`, `Leave`, `GetMember`, `ListMembers`, `Heartbeat`, `SetAddress`, `RecordUsage`, `Usage`, `Close` — with admission in context units, an in-memory reference (`Memory`) and the shared `Dynamo` store. A join or context change checks the capacity and reserves it in one step; a refused change keeps the old context and reports which sizes fit; admission excludes the changing member's own reservation.
- `internal/awsx`: a `DynamoDB` client and the team-table helpers (`TeamTableName`, `TeamTableKey`); `AllowAll`, which opens the security group to a set of addresses (`AllowOnly` is the set of one), and `Updater.Allowed`, which gives the gateway's updater the team's set; the fake gains an in-memory DynamoDB.
- `internal/config`: the `team:` block (Contracts: Config) — this machine's `user`, `username` and reserved `context`.
- `internal/tf`: `Vars.Team`, so a stack's recorded variables say it is a team and another computer can find it.
- **Commands:**
  - **The team questions** (`cmd/vramless/team_pick.go`), asked by `init` once the Team tier is chosen, and by `up` before anything is made in AWS when this person has no place yet. With no team in the account: which model the team shares (each team model by family and quantization, without a context), then which context this person reserves, 1M or 512K, then their username. With a team: whether to join it, naming its model and who is connected, then the context. Only the contexts that fit are offered; when only 512K does, a grey line says why. When none fits, the question is whether to move to Budget or Premium instead, and a grey line says that Scale mode is coming in v1.0. A team counts as existing while it is set up, also with its GPU off, as an account and region has one team. A team under another stack name moves the person to that stack; a person who takes their own GPU while the stack they asked for is a team's gets the stack `solo-<login>` (then `solo-<login>-2`, …). A new stack made this way listens on the next free gateway port. A solo stack on a team model is shared only after a question whose default is no.
  - **A GPU of one's own** (2026-12-24). A stack has one GPU, so people who each want their own use a stack each, in the same account.
    - When AWS has no Spot capacity for the team's GPU, `up` also offers Budget and Premium: `--on-capacity budget|premium` without a terminal. It looks for the refusal for up to 45 seconds when a fallback answers meanwhile, on a terminal or with the flag. Choosing one stops this computer's gateway for the team, turns the team's GPU off unless a teammate is connected, and starts `up` for the person's own stack. They stay a member.
    - Their stack is `solo-<login>` (a `solo` stack from v0.5.1 in their config is kept). It takes over the frontier models of the stack they came from on Bedrock; an OpenRouter or own-API key is kept per stack, so with those it starts with no frontier model, and `up` says so.
    - When the account has a one-person stack of the name asked for and this computer's config doesn't, `init` and `up` ask on a terminal whether it is theirs. If not, they get `solo-<login>`, or `team-<login>` for a new team. With `--yes` or no terminal nothing is asked, and the stack is used as before.
    - The offers say when the G and VT Spot quota has no room for the tier's smallest instance, from the quota and the Spot instances running now (`awsx.GPUSpotRoom`). It is a note, not a refusal.
  - `up --tier team`: makes the table, then joins or resumes — a new member chooses a username and reserves a 512K or 1M context, and a returning member keeps theirs. A returning member who was away takes their place again only if it still fits. Without a terminal, or with `--yes`, nothing is asked: a new member takes the login name and 1M, what doesn't fit is refused, and a team under another name is refused, naming the exact `--stack` command that joins it, rather than making a second team. opencode is told the member's context.
  - `team context <512k|1m>`, `team leave`, `team usage [--since <dur>] [--json]` (hidden, like the rest): change the reservation, give up the place, and see each member's usage. `--since` takes days (`7d`) or a Go duration and counts whole UTC days. `leave` revokes the membership, removes the member's address from the security group and keeps the usage history; the team and its GPU are untouched.
  - `status` lists every member, active and offline, with the context each reserves and today's usage.
  - The gateway, on a team stack, sends the heartbeat, records this member's tokens to the team table, and — on a stack that is not itself the team — notifies once, on the desktop, when a team GPU appears in the account; the person joins with the next `up`.
  - `down` on a team stack disconnects the caller only (the shared GPU stays for teammates); `down --remove` deletes the whole team and says so first.

**Done when**
- [x] Team store tests: admission counts context units and refuses when the budget is full; a context change excludes the member's own reservation and keeps the old one when refused; `leave` removes the member but keeps usage rows; an offline member releases its reservation; the memory and Dynamo stores agree.
- [x] `up --tier team` tests: the stack's mode becomes team, the member joins with a username and context, the config records the `team:` block, and an existing team under another name is refused naming the join command.
- [x] Team question tests: a new team asks the model, the context and the username; an existing one asks to join, then the context; only 512K is offered when 1M doesn't fit; a full GPU offers Budget and Premium; back and "not now" change nothing; joining a team under another name uses its stack and another port; a member whose place was taken is asked again.
- [x] `status` and `team usage` tests show every member and their usage; `team context` and `team leave` change the reservation and the config.
- [x] Gateway tests: the usage recorder writes to the team table without failing a request, the heartbeat keeps a member active, and the invitation notifies once per team.
- [x] Two-computer tests on the fake AWS: members on two networks are both let in, and a removed rule comes back; joining with other settings, another version or another agent leaves the GPU as it is; `--team-update` is refused while a teammate is connected; another tier, `--gpu off` or a solo config is refused on a team's stack; `down` never turns off a team's GPU, also after `leave`, and `--remove` always says it deletes the team; one person's stack on the team tier's model stays solo.
- [x] Terraform validates and plans with `team = true` (the table, no per-member IAM); `make lint test` green.

**🟠 Live check**
- [x] Two laptops on different networks join the same stack with `up --tier team` and code at the same time. `vramless status` and `team usage` show both. The GPU turns off only after both are idle. `team leave` on one frees its context for the next member. (2026-12-24, a MacBook and a Linux machine in another region: docs/live-checks.md)

**Cost cap:** $10.

---

### Phase 12A — The tier picker: tier → model → context (D30)

**Goal:** `init` and the first `up` of a stack guide the person from a tier to a concrete model and context, and the catalog is shaped so adding a model later is a catalog change, not a code change. Released with Phase 12 in v0.5.0.

**Why:** the catalog had one model per tier with one context shared by every instance type, which could not express the Premium tier's two GPUs (the g7.4xlarge serves 1M, the g7.2xlarge's 32 GiB of RAM hangs at more than 512K), and the tier question listed models rather than tiers.

**Changes**
- **Catalog:** every model carries a `tier`, a `family` (the model it is a variant of), a `variant` (its context, as shown), `instance_types` (the types it was measured on), `root_gb`, an optional `spot_allocation`, and `legacy_ids` (the ids it answers as, so a stack configured by an older Vramless keeps its model). The `gpu_profiles` section is gone: the hardware is per model. `qwen4-35b` becomes `qwen4-35b-team-1m` (legacy id `qwen4-35b`), `qwen4-35b-budget` becomes `qwen4-35b-budget-1m`, and the Premium tier gains `qwen4-35b-premium-1m` (g7.4xlarge) and `qwen4-35b-premium-512k` (g7.2xlarge).
- **CLI:** `--tier budget|premium|team` on `init` and `up` selects a tier's model (the largest-context variant unless `--model` names one). The tier question offers Budget, Premium, Team and Frontier only. After the tier, the picker asks the model family (skipped when the tier has one family), then the context variant — asked even with a single variant, so every tier is chosen the same way (the Team tier has its own questions, Phase 12); `← back` is the last option of every question after the tier. Every model suggestion names the model (`qwen4-35b`), its context, engine and quantization — no model id, which would repeat the tier and the context already shown; the alternatives list adds the tier, since it spans tiers. Spot prices and placement scores are read once before the questions (`pricing.SpotNow`, `awsx.SpotPlacement`); the highlighted variant's price and placement score show in grey beneath it (`ui.Prompter.SelectWithDescription`).
- **Availability:** when the chosen variant's Spot placement score is 5 or less, `init` says availability looks low and offers the combinations whose score is 5 or more, best first, each named by its model id with its price and score in grey, or to keep the selection; with none it says so and keeps the selection. The score is a recommendation read at run time, never stored.
- **`vramless models`:** a box per tier (Budget, Premium, Team) plus the Frontier box; `models list` shows each model's tier. The trial model (`dev-tiny`) is not a tier the CLI offers: it is the CPU backend of local development and the tests.

**Done when**
- [x] Catalog tests: every model has a tier, family, variant, instance types and root volume; legacy ids resolve; the Premium tier's two variants are pinned to their GPUs.
- [x] `init` tests: the tier question offers Budget, Premium, Team and Frontier only; the picker goes tier → family → context and back; `--tier` and `--model` select a variant; the availability prompt fires at a score of 5 or less and offers the alternatives.
- [x] `up --tier` resolves the largest-context variant; `--model` names one; the gateway serves the variant's served name and id, and a legacy id resolves to its variant.
- [x] `make lint test`, `make tf-test` and the site checks pass.

**🟠 Live checks**
- [x] On a terminal: `vramless init` on a fresh stack walks tier → model → context, shows the grey Spot price and placement score, goes back with the back option, and warns at a low placement score. (No GPU is launched: the picker reads prices and scores only.)

**Cost cap:** $0 — the picker reads Spot prices and placement scores, which are free; no instance is created.

**Needs:** nothing; it is a catalog and CLI change. Phase 12 builds on the tier names.

---

### Phase 12B — A second model family per tier: Muse Glimmer 1.5 and Mistral 5 Nano

**Goal:** each tier offers a choice besides Qwen4 35B-A3B, and each new model is offered only once Vramless has run it. Qwen4 stays every tier's default.

**Why these:** both are open-weight models whose makers publish higher agentic-coding scores than Qwen4's, and each has a vLLM recipe for a GPU like its tier's. Those scores are the makers' own pages'; none is quoted here, because no committed result has them. The evals (Phase 16) decide.

| Model id | Tier | GPU | Weights | Context to check |
|---|---|---|---|---|
| `muse-glimmer-1.5-budget-512k` | Budget | g6.2xlarge, g6.4xlarge, gr6.4xlarge (one L4, 24 GB) | Muse Glimmer 1.5 30B, 3-bit GSQ-RCO IQ3_S (changed 2026-12-25, D38) | 524,288 |
| `muse-glimmer-1.5-premium-1m` | Premium | g7.4xlarge (one RTX PRO 4500, 32 GB) | Muse Glimmer 1.5 30B, 4-bit NVFP4 | 1,048,576 |
| `muse-glimmer-1.5-premium-512k` (added 2026-12-25) | Premium | g7.2xlarge (the same GPU, less RAM) | the same | 524,288 |
| `mistral-5-nano-team-1m` | Team | g7e.2xlarge, g7e.4xlarge (one RTX PRO 6000, 96 GB) | Mistral 5 Nano Preview (NemoChonk Nano), MXFP4 | 1,048,576 |
| `mistral-5-nano-budget-1m` (added 2027-01-01, D102) | Budget | g6.4xlarge, gr6.4xlarge (one L4, 24 GB) | Mistral 5 Nano Preview, 3-bit GSQ-RCO IQ3_S | 1,048,576 |
| `mistral-5-nano-premium-1m` (added 2027-01-01, D102) | Premium | g7.4xlarge (one RTX PRO 4500, 32 GB) | the same | 1,048,576 |
| `muse-glimmer-1.5-team-1m` (added 2026-12-24) | Team | the same | Muse Glimmer 1.5 30B, 4-bit NVFP4 | 1,048,576 |

**Changes**
- **Catalog:** the three entries, with weights, arguments and hardware set, and `image`, `context` and `max_output` left out. They are therefore not enabled: `init`, `up --tier` and the picker don't offer them, and `vramless models` shows them as not enabled. Each comes after its tier's Qwen4 entries, so it never becomes the default by its place in the file.
- **Engine:** vLLM for all three. Glimmer is a dense model, so Strata's split of experts between the GPU and RAM brings it nothing, and vLLM documents it at 512K on a 24 GB card of the L4's generation. Changed 2026-12-25 for Budget (D38): Strata 0.2.38 added an engine for Glimmer that runs the drafter next to a 512K context on 24 GB, so the Budget entry uses Strata.
- **Mistral 5 Nano on Budget and Premium (added 2027-01-01, D102):** two entries on Strata, whose engine for this model splits its experts between the GPU and RAM. They carry the same `notice` as the Team one. Premium and Team passed their live checks on 2027-01-01; Budget waits for its own.
- **When a live check passes:** set the entry's `image` to the digest that was checked, set `context` and `max_output` from the committed result, and record the decision in docs/decisions.md (D32). From then on the picker asks the family question in that tier.
- **Frontier models (added 2026-12-24, D33):** the catalog adds MiniMax M2.5, the fourth backup, and Claude Haiku 5.5 and Claude Sonnet 5.5, which need a request to AWS: red in `vramless models`, marked in `init`'s question, never the default or a backup. They have a Canada profile, so `routing: country` from Canada works with `--fallback haiku` or `sonnet` once AWS raises the quota; with no model named, frontier models still go off.
- **Coding scores (added 2026-12-24, D34):** every box of `vramless models` has one score, for coding, in the column `Terminal-Bench 4.1 (AA)`: as run by Artificial Analysis (CLI contract). It replaces the Capabilities Index, MirrorCode and the Artificial Analysis index, and `bench/frontier`, which read them, is removed; the result files it wrote stay, as the evidence of earlier decisions.
- **Mistral's license:** a model may carry a `notice` (Contracts: Model catalog). `mistral-5-nano-team-1m` has one: a company that made more than $1B in revenue over 12 months, or that sells access to models, needs an agreement with Mistral. When the model is chosen, `init` and `up` show it after a ⚠️ and ask "Do you still want to proceed?", with no highlighted. No goes back to the first question ("Which tier?") in `init` and in a stack's first `up`; `up --model` on a stack that exists stops and changes nothing. With no one to ask (`--yes`, `--dry-run`, no terminal), the notice is printed. Muse Glimmer 1.5 is Apache 2.0 and has none.

**Open questions, for the live checks**
- **Glimmer on an L4 (answered 2026-12-25, D38: yes, with Strata):** whether 512K fits (an L4 has a little less usable memory than the recipe's RTX 4090), and whether a dense model is fast enough there to code with. If it isn't, the entry is removed rather than shipped at a shorter context nobody asked for.
- **Glimmer on Premium (answered 2026-12-24):** 1M fits next to the drafter, and vLLM starts with the drafter's pinned `revision`.
- **Mistral 5 Nano on Premium (answered 2027-01-01: yes to each):** whether Strata, given the weights, fetches its own drafter, picture reader and tokenizer at a start; whether 1,048,576 tokens fit; whether it reads a picture.
- **Mistral 5 Nano on Budget:** whether 1,048,576 tokens fit an L4, and whether it reads long prompts fast enough to work with.
- **Mistral 5 Nano on Team (answered 2027-01-01: yes, with pictures on, and it holds 3 people at 1M):** whether the GPU AMI's NVIDIA driver is R595 or newer, which the vLLM nightly needs on Blackwell; whether vLLM reads the Mistral-format weights and tokenizer from S3 with `runai_streamer`; and what is left for the team's contexts. Capacity is measured by `team-capacity` (Phase 13) for each model: Qwen4's result says nothing about this one.

**Done when**
- [x] Catalog tests: the three models are in their tiers on their instance types, with pinned weights, not enabled and without a context until their live check; Qwen4 comes first in each tier.
- [x] The `vramless models` golden outputs show them as not enabled.
- [x] The license notice for `mistral-5-nano-team-1m`: tests that `init` and a first `up` ask, that no goes back to the tier question, that no on an existing stack changes nothing, and that `--yes` prints it.
- [x] Coding score tests (D34): the boxes with a score, without one and without a score file; `--sort coding`; the committed file has an entry for each model shown.
- [x] Frontier tests (D33): the backups' order with MiniMax M2.5; Haiku and Sonnet red, with a Canada route; `routing: country` still turning frontier models off when none is named.
- [x] `make lint test` green.

**🟠 Live checks** (each on a throwaway stack, with `image` set on the branch; Premium first, as the g7.4xlarge had the best Spot placement score of the three on 2026-12-23)
- [x] `muse-glimmer-1.5-premium-1m`: ready, 1,048,576 tokens served, opencode completes the three Phase 9 tasks with tool calls; prefill and decode speed in `bench/results/` (2026-12-24, `premium-glimmer-g7-4xlarge-2026-12-24.json`; docs/live-checks.md).
- [x] `muse-glimmer-1.5-budget-512k`: the same at 524,288 tokens, on an L4 (2026-12-25, `budget-glimmer-g6-2xlarge-512k-2026-12-25.json`; docs/live-checks.md).
- [x] `mistral-5-nano-premium-1m`: the same at 1,048,576 tokens, and a picture read (2027-01-01, `premium-mistral-5-nano-g7-4xlarge-2027-01-01.json`; docs/live-checks.md).
- [ ] `mistral-5-nano-budget-1m`: the same, on an L4.
- [x] `mistral-5-nano-team-1m`: the same at 1,048,576 tokens, then `team-capacity` with this model (2027-01-01, `team-capacity-`, `team-everyday-` and `team-opencode-mistral-5-nano-team-1m-2027-01-01.json`; docs/live-checks.md).
- [x] `muse-glimmer-1.5-team-1m`: the same (2026-12-25, `team-capacity-`, `team-everyday-` and `team-opencode-muse-glimmer-1.5-team-1m-2026-12-25.json`; docs/live-checks.md).
- [x] `muse-glimmer-1.5-premium-512k`: the checks of the 1M entry, at 524,288 tokens (2026-12-25, `premium-glimmer-g7-2xlarge-512k-2026-12-25.json`; docs/live-checks.md).

**Cost cap:** $15.

**Needs:** Phase 12A. The team check needs g7e Spot capacity, which ca-central-1 didn't have on 2026-12-23.

---

### Phase 13 — Benchmarks of the solo and team tiers

**Goal:** every speed and capacity Vramless shows was measured, on the GPU it is shown for, and anyone can read the file or run it again.

**The tools** are Go programs in `bench/`, run from the repository against a stack that is up:

| Program | Measures |
|---|---|
| `bench/overhead` | what the gateway adds to a request, against a mock model (`make bench-overhead`) |
| `bench/coldstart` | wake → first token → off, each boot step timed |
| `bench/context` | the largest context the engine serves |
| `bench/sweep` | reading and writing speed at several contexts |
| `bench/team` | how many people one GPU holds with full contexts, and with ordinary conversations (`-scenario everyday`) |
| `bench/agentic` | a coding agent's session replayed on Bedrock's frontier models |

**What was run** (files in `bench/results/`). A speed is the median of one session writing; *code* is its speed writing code, where that was measured apart.

| Tier | Model and context | GPU | Tokens/s | File |
|---|---|---|---|---|
| Budget | Qwen4 35B-A3B, 1M | gr6.4xlarge | 102.6 | `budget-strata-iq4-gemini-2026-12-17.json` |
| Budget | Muse Glimmer 1.5, 512K | g6.2xlarge | 30.6, code 59.2 | `budget-glimmer-g6-2xlarge-512k-2026-12-25.json` |
| Premium | Qwen4 35B-A3B, 1M | g7.4xlarge | 242.9 | `budget-strata-g7-4xlarge-cuda13-2026-12-20.json` |
| Premium | Qwen4 35B-A3B, 512K | g7.2xlarge | 245.7 | `budget-strata-g7-2xlarge-512k-2026-12-20.json` |
| Premium | Muse Glimmer 1.5, 1M | g7.4xlarge | 94.4, code 244.4 | `premium-glimmer-g7-4xlarge-2026-12-24.json` |
| Premium | Muse Glimmer 1.5, 512K | g7.2xlarge | 88.8, code 224.8 | `premium-glimmer-g7-2xlarge-512k-2026-12-25.json` |
| Team | Qwen4 35B-A3B, 1M | g7e.2xlarge | 183.7; 96.7 each for 8 people | `team-everyday-2026-12-24.json` |
| Team | Muse Glimmer 1.5, 1M | g7e.2xlarge | 214.6; 123.5 each for 8 people | `team-everyday-muse-glimmer-1.5-team-1m-2026-12-25.json` |
| Premium | Mistral 5 Nano, 1M | g7.4xlarge | 176.1, code 203.3 | `premium-mistral-5-nano-g7-4xlarge-2027-01-01.json` |
| Team | Mistral 5 Nano, 1M | g7e.2xlarge | 105.0; 73.6 each for 8 people | `team-everyday-mistral-5-nano-team-1m-2027-01-01.json` |

- **How many people a team's GPU holds**, every context full: Qwen4, 5 at 1M or 10 at 512K (`team-capacity-2026-12-24.json`); Muse Glimmer 1.5, 4 or 8 (`team-capacity-muse-glimmer-1.5-team-1m-2026-12-25.json`); Mistral 5 Nano, 3 or 6 (`team-capacity-mistral-5-nano-team-1m-2027-01-01.json`). A run passes when the first token comes within 10 s at p95, the slowest session writes at 30 tokens/s or more, and 95 % of the prompt comes from the cache. The limits are in each file and don't change to fit a result.
- **A teammate who opens a very long conversation** slows the others while it loads. With Qwen4, four others wrote at 11 tokens/s instead of 132 for the 49 s a 1M context took (`team-everyday-2026-12-24.json`). With Muse Glimmer 1.5 they fell from 103.6 to 8.0 while 489,575 tokens loaded. Not solved ([#70](https://github.com/momoElbn/vramless/issues/70)).
- **Settings compared:** llama.cpp against Strata on the Budget tier (`budget-context-*`, `budget-strata-*`; D24), six settings of Glimmer there (`budget-glimmer-g6-2xlarge-512k-settings-2026-12-25.json`; D38), and the first Team settings of Glimmer against the ones now in the catalog (`glimmer-team-first-settings-*`; D39).
- **Coding tasks:** opencode's three tasks on each Muse Glimmer entry, in its tier's files.
- **Cold starts:** `coldstart-2026-12-15.json` and `team-coldstart-2026-12-24.json`. The five that Phase 9 asks for are still open.
- **Around the GPU:** the gateway's overhead (`gateway-overhead-2026-12-13.json`), a Spot GPU taken back (`spot-reclaim-2026-12-16.json`), Bedrock on a new account (`bedrock-*`), Spot scores (`spot-scores-2026-12-24.json`) and a month's estimated cost (`cost-month-2026-12-23.json`).

**Dropped from the first plan:** wrapping `vllm bench serve` and a `vramless bench` command (the programs above replaced them), and runs with prefix caching off or other `--max-num-seqs` values, which no decision needs. The share of a hybrid session that the frontier model answers wasn't measured, so `up` gives no monthly figure for it.

**Done when**
- [x] Each enabled GPU model has a measured speed in the catalog, and a test fails when it isn't the one in its file (`TestSpeedsAreMeasured`).
- [x] Each enabled Team model has a `team-capacity` result; `up` and `team context` enforce it.
- [x] Each program that drives a GPU has unit tests, the pass limits of `bench/team` included.
- [x] The site's checks fail on a number without a result file.

**🟠 Live check**
- [x] The runs above, on real Spot GPUs, with their results committed (docs/live-checks.md).

**Cost cap:** $40.

---

### Phase 13A — Scale mode: a pool of GPUs behind a load balancer

**Goal:** a department or a large team shares a pool of GPUs that grows and shrinks with traffic, and each person's requests land on a GPU that can hold their context. Team mode (Phase 12) is one GPU; this is the fifth way to run Vramless (D26). There is still no Kubernetes.

**Needs:** Phase 12 (the team's members, reserved contexts and usage in DynamoDB, and the security group that follows the members' addresses). As in team mode there are no admins and no per-person IAM: the AWS account is the trust boundary.

**How it works**
- **Context classes.** The stack's config lists the context sizes it serves, for example `scale.classes: [512k, 1M]`. Each class is its own Auto Scaling group (min 0, max `scale.max` per class) whose launch template sets the engine's `max-model-len` and sequence limit for that class, on the same instance type and weights. A person's class is the context they reserve when they join (Phase 12), so a 1M session is never placed on a GPU configured for many short ones.
- **Load balancer.** One Application Load Balancer in the stack's VPC (the first always-on cost; nothing else bills while the pool is at zero). Its listener forwards on the header `X-Vramless-Class`, which the gateway sets, to the class's target group, with cookie stickiness per session so the prefix cache stays warm. The listener's certificate is the stack's self-signed one imported into ACM, so the laptop keeps pinning its SHA-256 fingerprint as in solo mode. The ALB's security group allows only the addresses of the members, as in Phase 12.
- **Scaling.** Each agent publishes its KV-cache use and queue depth as CloudWatch metrics; a target-tracking policy per class scales out on them and scales in only after a cool-down. A scale-in is graceful: the agent stops accepting new streams (the target group's deregistration delay), finishes the ones running, and then lets the instance go. Spot reclaim keeps Phase 10's behaviour per instance.
- **From zero.** A request to a class with no instance gets the ALB's 503; the gateway sets that class's desired capacity to 1 and answers from the fallback meanwhile, exactly as in solo mode. The idle timer is per class: the last instance of a class turns off after the idle timeout without a request.
- **How many people an instance takes** is the `team-capacity` result of its model (Phase 13), counted in context units as in team mode.
- **Cost.** `up`'s cost box and `vramless cost` show the load balancer's hourly price from the AWS Price List at run time (no number is written in the repository), the GPU hours per class, and the split per member from Phase 12. `vramless status` shows each class's instances, KV-cache use and queue.

**Changes**
- `deploy/terraform/solo` gains `scale = true` (requires `team = true`) with the ALB, listener rules, one target group and ASG per class, the metric policies and the imported certificate.
- `internal/agent`: publishes the capacity metrics, drains on scale-in, reports its class on `/healthz`.
- `internal/wake`: wakes a class's ASG; `internal/router`: picks the class from the session's context.
- Commands: `vramless scale enable` (turns a team stack into a scale stack, for every member, and says so first), `scale classes`, `scale status`; `team join` works unchanged.

**Done when**
- [ ] Pure unit tests of the scaling decision (scale out on KV-cache use and queue, scale in only after the cool-down, never below the class's minimum), of the class choice from a context size, and of the drain (a stream running at scale-in finishes, a new one is refused).
- [ ] Fake-AWS tests: a request for a class with no instance wakes exactly that class's ASG once under concurrent requests; the members' reservations hold across the instances of a class.
- [ ] A plan test of `scale = true`: the ALB, the listener rule on `X-Vramless-Class` for every class, one ASG and target group per class, no NAT gateway, the ALB's security group limited to the members' addresses, tags on everything.
- [ ] `terraform validate`, tflint and checkov pass with `scale = true`.
- [ ] The website's Scale card changes from "Later" to what is released, and the site's checks pass.

**🟠 Live check:** with two laptops, a load generator drives a class from zero to two instances and back. A 1M-context session and a short-context session land on different classes; a scale-in drops no stream; the cost report names the load balancer separately. The run is recorded in Phase 13B's `scale-*.json`.

**Cost cap:** $40.

---

### Phase 13B — Benchmarks of scale mode

**Goal:** the numbers scale mode needs before any document gives one: how fast and how cheaply a pool grows and shrinks. How many people one GPU holds is Phase 13's `team-capacity`.

**Needs:** Phase 13A. The rules, limits and file format are Phase 13's.

**Scenarios**, in a new `bench/scale`:
- `scale-out`: a pool with two context classes under a ramp of sessions from zero: the time to add a GPU (cold, and with the weights already in S3), the wait for the first token during the ramp, whether each session landed on its class, and how many requests the fallback answered while a class had no instance.
- `scale-in`: sessions end and the pool shrinks: the number of streams cut off (must be zero), and the time until the last GPU is gone.
- `scale-cost`: dollars per active session-hour at 1, 5, 10 and 20 sessions, with the load balancer's hours counted, against the same load on separate solo stacks.

**Done when**
- [ ] The scenarios are in `bench/scale`, with unit tests of the pass limits and the cost calculation.

**🟠 Live check**
- [ ] Each scenario run once on a real pool, with its result committed (`bench/results/scale-<scenario>-<date>.json`).

**Cost cap:** $50.

---

### Phase 14 — Pre-baked AMI for faster cold starts

**Goal:** a shorter cold start, measured the same way as in Phase 9.

**Changes**
- `vramless image build`: an EC2 Image Builder pipeline (or Packer) in the user's account that bakes the pinned engine image and the agent into an AMI; the stack uses it when it is there.
- Documentation of why ASG warm pools aren't used (they don't support Spot).

**Done when**
- [ ] Image Builder Terraform validates, and the choice of the AMI for a model is tested.

**🟠 Live check:** at least 5 cold starts with the baked AMI, compared with the Phase 9 file in `bench/results/coldstart-ami-<date>.json`.

**Cost cap:** $10.

---

### Phase 15 — Observability

**Goal:** dashboards for latency, throughput, GPU use and cost, and traces from the gateway to vLLM.

**Changes**
- Trace propagation gateway → agent → vLLM (using vLLM's OTel support if the pinned version has it; otherwise spans end at the agent).
- `deploy/observability/docker-compose.yml` (OTel Collector, Prometheus, Tempo, Grafana) for solo mode, scraping the gateway and `/agent/metrics` through it.
- Dashboards as JSON: Requests, GPU, Cost, Scale. Alert rules: GPU running with zero requests for more than 30 min; fallback share above 50 % for 15 min; hybrid Bedrock $ today above a set amount; members refused because the GPU is full.

**Done when**
- [ ] Dashboards JSON lint (`grafana-dashboard-linter` or a schema check) and promtool checks on the alert rules pass.

**🟠 Live check:** screenshots of the four dashboards with real data, and one trace each for a GPU request, a fallback request and a hybrid request, in `docs/observability.md`.

**Cost cap:** $5.

---

### Phase 16 — Evals and model promotion

**Status:** built in part. The runner, the promotion check and the local smoke run are in. The public coding subset is still to do. The smoke workflow ran on PR #127: the broken parser failed all ten cases. `eval-gpu.yml` is written and untested. No catalog model is `stable`.

**Goal:** a model becomes `stable` only after passing evals.

**Changes**
- `evals/`:
  - **tool-call conformance:** 50 opencode-style requests with real tool schemas (valid JSON args, correct tool, parallel calls, no call when none is needed);
  - **coding:** 10 hand-written repo-edit tasks with tests. Each has other right answers and usual mistakes, as scripts that `go test` checks pass and fail. A public executable subset is still to do;
  - **speed:** the wait for the first token and the writing speed, with Phase 13's limits.
- The runner writes `evals/results/<model>-<revision>-<date>.json`. `-stack` names the catalog id. A server in trouble is never scored: the runner waits for it, then stops, and `-resume` goes on from a file of the same build (D90).
- A new model joins a tier only by passing the gate and then doing better than the tier's best build, or as well and faster, with the same suite version and on the same GPU type (D91). Mistral 5 Nano joins with a passed live check (D102).
- The coding and conformance suites also run against the frontier models through the gateway (billed per token by their provider, within the cap), so `vramless models` can show Vramless's own score next to Terminal-Bench 4.1 (D34), on the same scale for the GPU models and the frontier models (D12). That scoring is later.
- CI:
  - `make eval-smoke` runs a conformance subset of `dev-tiny` through the gateway, then the same model with the wrong tool-call parser, which has to fail;
  - `eval-gpu.yml` is a manual workflow that uses GitHub OIDC into the account, brings a stack up, runs the suites and tears it down. Each long step has a time limit, together under the job's, and the job signs in again before the teardown. It is untested: it needs a role (with a maximum session of at least 4 hours) and repository settings only the maintainer has;
  - `status: stable` needs a passing result for the build the catalog names (revision, image and arguments) and the current suite, or a passing result whose `covers` names the id and whose build matches (Contracts: Model catalog).

**Done when**
- [x] A deliberately broken candidate (wrong tool parser) fails conformance in CI.
- [x] The promotion check is tested with fixtures.

**🟠 Live check:** `qwen4-35b` is promoted to `stable` through the GPU workflow.

**Cost cap:** $20.

---

### Phase 17 — Launch

**Goal:** people can find, trust and try Vramless.

**Changes**
- Grow the Phase 11 page in `site/` into the docs site (vramless.com): quickstart, how it works (the three diagrams), security and privacy, costs (generated from result files), team and hybrid guides, FAQ.
- A GIF of a real session in the README.
- Ads #2 "Scale to zero" and #3 "Spot node reclaimed", built only from result files.
- **Issues for what's coming** (done 2026-12-25): one for each phase still to build and each open contribution, linked from the README's roadmap, with `CONTRIBUTING.md`, `SECURITY.md`, a code of conduct and templates. Left: the same links on the site.

**Done when**
- [ ] The docs-source CI check passes on the site.
- [ ] The quickstart has been tested by someone who isn't the author, and their notes are in `docs/live-checks.md`.

**Cost cap:** $0.

---

## Money caps

| Phase | Cap |
|---|---|
| 0–5, 7, 17 | $0 |
| 6 Terraform | $1 |
| 8 CPU end-to-end | $5 |
| 8B Guided setup | $2 |
| 9 GPU | $25 |
| 9B Budget on llama.cpp | $10 |
| 10 Fallback + chaos | $15 |
| 10A OpenRouter | $0 on AWS (the key is capped at $5 of OpenRouter credits) |
| 10B Hybrid | $5 |
| 11 Cost + release | $10 |
| 11B US regions | $10 |
| 11C Windows | $5 |
| 11D State in S3 | $5 |
| 12 Team on ASG | $10 |
| 12B More models per tier | $15 |
| 13 Solo and team benchmarks | $40 |
| 13A Scale mode | $40 |
| 13B Scale benchmarks | $50 |
| 14 Baked AMI | $10 |
| 15 Observability | $5 |
| 16 Evals | $20 |
| **Total** | **$283** |

AWS credits can cover these. A Budget alert is the backstop.
