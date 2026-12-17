# Vramless

> Big models, your cloud, zero idle cost.

> [!WARNING]
> **Under construction.** The build follows [PLAN.md](PLAN.md), one phase per pull request. Each phase is tested against fakes first; the live checks against a real AWS account, and from Phase 10A a real OpenRouter account, are listed in PLAN.md with the ones already run ticked.

Vramless runs open coding models such as Qwen4 35B-A3B on a GPU in **your own AWS account**, and you pay only while you use it. Coding agents like [opencode](https://opencode.ai) talk to it through an OpenAI-compatible API.

One command, `vramless up`:

1. creates a small, private stack in your AWS account: a network, a bucket for the model weights, and a Spot GPU machine that stays **off** until you need it;
2. starts a local gateway on your laptop that speaks the OpenAI API;
3. points opencode at that gateway.

The first request wakes the GPU. When you stop coding, the GPU turns itself off, even if your laptop is asleep. While the GPU is starting, or when AWS reclaims the Spot machine, a **frontier model** can answer instead, so opencode keeps working (see [Frontier models](#frontier-models-fallback-and-hybrid) below). Without one, requests wait for the GPU.

Your GPU's prompts and code go only to machines in your own AWS account. The frontier model, if you turn it on, is the one exception, and you choose where it runs. Vramless is not a hosted service and sends no telemetry.

## Quickstart

You need an AWS account with credentials on your laptop (`aws sso login` or `aws configure`) and [opencode](https://opencode.ai) 2.x. A GPU stack also needs a Spot GPU quota, which `vramless init` checks and links to; `vramless init --gpu off` serves a frontier model with no GPU and needs none.

```sh
brew install momoelbn/tap/vramless
vramless init
vramless up
```

No Homebrew (or on Linux)? Download the archive for your system from the [releases page](https://github.com/momoElbn/vramless/releases), check it against `checksums.txt`, unpack it and put `vramless` on your PATH, with the `linux-amd64` folder next to it: it holds the program the CLI installs on the GPU instance. Windows isn't supported yet (Phase 11C).

`vramless down` turns the GPU off at once; `vramless down --remove` deletes everything it created.

## Frontier models: fallback and hybrid

`vramless init` asks, with arrow keys, whether a frontier model should help your GPU model:

- **Fallback** (recommended): a frontier model answers while the GPU starts, when AWS reclaims the Spot machine, and when the GPU is full.
- **Fallback and hybrid**: hybrid also sends opencode's *plan* agent to a frontier model, while the *build* agent stays on your GPU. Planning never wakes the GPU, is billed per token, and `vramless status` and `vramless cost` show it apart from the fallback. It needs opencode 2.5.1 or later; `vramless up --hybrid <model>` or `--hybrid off` changes it.
- **Hybrid only**, or **neither** (every request waits for your GPU).

Then it asks where frontier models run:

| | Amazon Bedrock (recommended) | OpenRouter | Your own API |
|---|---|---|---|
| **What you need** | The AWS account Vramless already uses, with nothing to request from AWS: every model listed works on a new account. The default model is Amazon Ergo 1.0, with Kimi K2.5, GLM 5 and DeepSeek V3.2 as backups | An [OpenRouter](https://openrouter.ai) account with credits | Any OpenAI-compatible endpoint (HTTPS) and its key |
| **Setup** | `init` checks the quota and, if you agree, makes one billed one-token call | `init` opens your browser: sign in, click *Authorize*. No key to copy. | `init` asks for the URL, the model, where it runs requests, and the key (not shown as you type) |
| **Limits** | A new account's limits run out under steady use; the backups have their own and take over at once ([Kimi K3.1 alone](bench/results/bedrock-agentic-2026-12-16.json), [with backups](bench/results/bedrock-pool-2026-12-17.json)) | OpenRouter's, for each model; new accounts are limited for their first days | Your provider's |
| **Who bills you** | AWS, on the same bill | OpenRouter, from prepaid credits: a second bill next to AWS | Your provider |
| **Where requests go** | Bedrock in your account, which doesn't train on them or share them with the model's maker; Ergo runs in US Regions, the backups in us-east-1 only; no listed model has a Canada route, so `routing: country` from Canada turns frontier models off | Only to providers that keep nothing (zero data retention) and don't collect data: every request requires it, and fails rather than going elsewhere | Wherever your provider runs them, under its terms |
| **Spending limits** | AWS Budgets | You can set a cap for the Vramless key on the authorize page (or prefill one: `init --spending-cap <USD>`) | Your provider's |

**Backups (Bedrock).** When the frontier model refuses a request (its limit, or throttling), the gateway sends it at once to the next model in the stack's `backups`, Kimi K2.5, then GLM 5, then DeepSeek V3.2, and stays on the one that answered for a minute. Only when all of them refuse does it wait, at most 30 s, before the request waits for the GPU. `init --backups off` turns them off; `init --backups <models>` names others from `vramless models`, where backups are marked. Kimi K2.5 and GLM 5 are on Bedrock's Legacy list, with end of life on 2027-04-25.

**`vramless models`** shows each frontier model with a green circle when your account can call it as it is (red when it needs a request to AWS, such as a quota of 0), a bar for Epoch AI's Capabilities Index (a general score, not coding alone), Epoch's MirrorCode coding score where Epoch has run the model, a cost level and the price per 1M tokens.

Bedrock with its backups suits a developer's fallback. For a team, or hybrid mode all day, OpenRouter, your own API, or higher Bedrock limits from AWS may suit better.

The keys are stored only in SSM in your AWS account (`/vramless/<stack>/openrouter-key`, `/vramless/<stack>/api/<name>/key`), never in a file, a log or opencode's config. `vramless down --remove` deletes them; an OpenRouter key also has to be revoked at [openrouter.ai/settings/keys](https://openrouter.ai/settings/keys).

On OpenRouter, also turn on **ZDR endpoints only** at [openrouter.ai/settings/privacy](https://openrouter.ai/settings/privacy): Vramless already asks for zero retention on every request, and this makes it the account's rule.

Choose a model with `vramless models`. Its Frontier box shows, for each model:
- a coding bar: [Epoch AI](https://epoch.ai/benchmarks)'s MirrorCode score, 0–100 (CC BY 4.0);
- the Artificial Analysis Intelligence Index, a general score;
- a cost level, low, medium or high: the model's price for a typical request as a multiple of the cheapest model listed (low under 2×, medium under 5×, high from 5×), weighed by your own last 30 days of use;
- the price per 1M tokens.

`--sort coding` and `--sort cost` reorder it, and `--provider` shows the other provider's box. The scores come from the committed files in [bench/results/](bench/results/).

When the frontier provider still refuses a request after the backups and the short retry (credits used up, the key's cap reached, a new account's limit, throttling), the request waits for the GPU instead of failing, and the provider gets a rest of up to its `Retry-After`. `vramless status` shows the month's OpenRouter spend, the key's cap, and each refusal with its fix.

```sh
bin/vramless init                         # the questions; Bedrock is the default
bin/vramless init --provider openrouter --no-browser   # over SSH: open the link elsewhere, paste the code
pbpaste | bin/vramless init --yes --provider api --api-name my-model --api-url https://api.example.com/v1 \
  --api-model their-model-name --api-location "where it runs" --fallback my-model --key-stdin
bin/vramless models --sort coding
bin/vramless status
```

## Documents

- [VRAMLESS.md](VRAMLESS.md): what the product is, who it is for, and why it is designed this way.
- [PLAN.md](PLAN.md): the build plan, phase by phase.
- [docs/architecture/](docs/architecture/): diagrams.

## Try it on AWS (CPU test model)

This creates resources that AWS bills. Sign in to AWS with a profile (`aws sso login` or `aws configure`), have [opencode](https://opencode.ai) 2.x installed, and run on macOS or Linux (on Windows, inside WSL with systemd).

```sh
make build                              # bin/vramless, and the agent it uploads
bin/vramless up --model dev-tiny --dry-run   # checks the account, shows the plan and what is billed; changes nothing
bin/vramless up --model dev-tiny        # creates what is missing, wakes the instance, opens opencode
bin/vramless status                     # the instance, the gateway, what to fix
bin/vramless down                       # turns the instance off now; the setup stays
bin/vramless down --remove              # deletes the setup, keeps the weights bucket (--purge deletes it too)
```

The instance turns itself off after 15 minutes without a request (`idle_timeout`), also when your laptop is closed. The gateway runs as a user service on 127.0.0.1:4141 and reads the API key from SSM; `up` gives the key to the opencode it starts and to nothing else. The first run installs a pinned Terraform into `~/.vramless/bin`.

## On a GPU (qwen4-35b)

Needs the Spot quota for G instances ("All G and VT Spot Instance Requests") at 8 vCPUs or more in the region; `vramless init` checks it.

```sh
bin/vramless up --model qwen4-35b --dry-run   # the plan, the estimate; changes nothing
bin/vramless up --model qwen4-35b             # the first run copies the weights from Hugging Face into your bucket, then starts the GPU
```

Later starts read the weights from the bucket. `--budget` serves the same model at 4-bit (UD-IQ4_XS, with the 8-bit n-gram table) on a much cheaper GPU (one L4) through [Strata](https://github.com/Niko1221/Strata), with 1,048,576 tokens of context. Its measured speed is in `bench/results/budget-strata-iq4-gemini-2026-12-17.json`.

## Development

Needs Go (the version in `go.mod`), `make` and `shellcheck`. The scripts also need AWS CLI v2.

```sh
make build        # bin/vramless, bin/vramless-agent, and the agent that `up` uploads
make agent        # the static linux/amd64 agent that runs on the GPU instance (bin/linux-amd64/)
make lint         # golangci-lint (installed into bin/tools on first run), shellcheck, docs copies
make test         # go test -race ./...
make tf-lint      # terraform fmt and validate, tflint, checkov (needs Terraform, tflint and checkov)
make tf-test      # plans the Terraform module against a fake AWS; no account needed
make cloud-leaks  # lists AWS resources tagged vramless:managed=true (read-only)
make e2e-local    # gateway + opencode config against a local CPU model (Docker; see below)
make bench-overhead  # what the gateway adds, measured with the mock backend
export VRAMLESS_API_KEY=$(openssl rand -hex 32)            # clients send it as a bearer key; serve won't start without it
bin/vramless serve --backend-url http://127.0.0.1:8000/v1   # the gateway in front of any OpenAI-compatible server
scripts/preflight.sh ca-central-1   # can this account and region run Vramless?
```

### Local end-to-end

Everything except AWS can be tried on a laptop, with no cloud account and at no cost.

```sh
docker compose -f deploy/dev/docker-compose.yml up -d    # vLLM on the CPU, serving the catalog's dev-tiny on 127.0.0.1:8000
export VRAMLESS_API_KEY=$(openssl rand -hex 32)
bin/vramless serve --backend-url http://127.0.0.1:8000/v1 &
bin/vramless opencode configure                          # adds the "vramless" provider to opencode's config
opencode --standalone                                    # its own server, so it sees this shell's VRAMLESS_API_KEY
```

Plain `opencode` talks to a background service that keeps the environment it was started with. If that service was started without the key, the gateway answers 401 (`missing API key`): use `--standalone` as above, or run `opencode service restart` from the shell that has the key.

`dev-tiny` proves the connection, not the agent: a 1.5B model tends to write a tool call out as text instead of making it. For real work, serve a larger tool-capable model under the same name (see below).

`vramless opencode configure` edits opencode's global config (`~/.config/opencode/opencode.json`; `--project` edits the `opencode.json` in the current directory instead). It copies an existing file to `<file>.vramless-backup-<time>` first, keeps your other settings, and does nothing when run twice. The file holds `{env:VRAMLESS_API_KEY}`, never the key, and the model's token limits from the catalog. It supports opencode 2.x and stops with the block to paste for another major version, or for a `.jsonc` file with comments (rewriting it would drop them). The first start downloads the model weights into a Docker volume.

`make e2e-local` does the same without opencode: it starts the compose file, configures a throwaway home directory, starts the gateway, sends a chat request that includes a tool definition (streamed and not) and checks that a well-formed tool call comes back. `go test ./test/e2e` runs the same checks against a fake backend, without Docker, as part of `make test`.

**If vLLM CPU doesn't run on your machine**, the gateway only needs an OpenAI-compatible URL ending in `/v1`. Use [llama.cpp's server](https://github.com/ggml-org/llama.cpp) or [Ollama](https://ollama.com), and give the model the name the gateway forwards, `dev-tiny` (the gateway sends the client's `model` as written):

```sh
llama-server -m <model.gguf> --alias dev-tiny --jinja -c 32768 --port 8000   # llama.cpp
ollama cp <model> dev-tiny                                                    # Ollama (serves http://127.0.0.1:11434/v1)
E2E_BACKEND_URL=http://127.0.0.1:8000/v1 make e2e-local                       # starts nothing, tests your server
```

Give the server at least 32768 tokens of context, which is what opencode is told `dev-tiny` has. Ollama's default can be much smaller: set `OLLAMA_CONTEXT_LENGTH=32768` for `ollama serve`, or `num_ctx` in the model's Modelfile. The model must support tool calls. `make e2e-local` asks for one with `tool_choice: required`; set `E2E_TOOL_CHOICE=auto` to leave the choice to the model.

## License

[Apache-2.0](LICENSE)
