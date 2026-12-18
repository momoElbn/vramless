# Vramless

> Big models, your cloud, zero idle cost.

[![Release](https://img.shields.io/github/v/release/momoElbn/vramless?color=1668ec)](https://github.com/momoElbn/vramless/releases)
[![CI](https://github.com/momoElbn/vramless/actions/workflows/ci.yml/badge.svg)](https://github.com/momoElbn/vramless/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-1668ec)](LICENSE)

**[vramless.com](https://vramless.com)** · [Install](#quickstart) · [How it works](#how-it-works) · [Privacy](#privacy) · [Docs](#documentation)

Coding agents write the code now. Vramless runs the best open models on a GPU in **your own AWS account**, turns it off the minute you stop, and keeps your code where it belongs: with you. Agents like [opencode](https://opencode.ai) talk to it through an OpenAI-compatible API on your laptop.

- **Zero idle cost.** The GPU is a Spot instance that scales between zero and one. After 15 minutes without a request it turns itself off, even if your laptop is asleep.
- **Your account, your data.** Prompts go to a GPU in your AWS account. There is no Vramless server, no sign-up and no telemetry.
- **Never stuck waiting.** While the GPU starts, or when AWS reclaims the Spot machine, a frontier model can answer instead, so the agent keeps working.
- **One command.** `vramless up` builds the stack, starts the gateway, points opencode at it and opens it.

## Quickstart

You need an AWS account with credentials on your laptop (`aws sso login` or `aws configure`) and [opencode](https://opencode.ai) 2.x. A GPU stack also needs a Spot GPU quota, which `vramless init` checks and links to; `vramless init --gpu off` serves a frontier model with no GPU and needs none.

```sh
brew install momoelbn/tap/vramless
vramless init
vramless up
```

`vramless init` runs once: it checks your account, tells you how to fix anything missing and asks a few questions. `vramless up` is what you run for each coding session. `vramless down` turns the GPU off at once, and `vramless down --remove` deletes everything Vramless created.

**No Homebrew, or on Linux?** Every release has archives for macOS and Linux (arm64 and amd64) on the [releases page](https://github.com/momoElbn/vramless/releases). Each one holds the `vramless` program and the `linux-amd64` folder with the program the CLI installs on the GPU instance, so keep them together:

```sh
# Linux amd64 shown; use linux_arm64, darwin_arm64 or darwin_amd64 for the others
V=0.1.0
curl -fsSLO https://github.com/momoElbn/vramless/releases/download/v$V/vramless_${V}_linux_amd64.tar.gz
curl -fsSLO https://github.com/momoElbn/vramless/releases/download/v$V/checksums.txt
sha256sum --ignore-missing -c checksums.txt        # on macOS: shasum -a 256 --ignore-missing -c checksums.txt
mkdir -p ~/.local/share/vramless ~/.local/bin
tar -xzf vramless_${V}_linux_amd64.tar.gz -C ~/.local/share/vramless
ln -sf ~/.local/share/vramless/vramless ~/.local/bin/vramless   # ~/.local/bin must be on your PATH
vramless --version
```

macOS and Linux are supported. Windows is planned (see the [roadmap](#status-and-roadmap)).

## How it works

```
opencode ──▶ gateway on your laptop ──▶ GPU in your AWS account (off when idle)
                   │
                   └──▶ frontier model (Amazon Bedrock, your account) while the GPU starts
```

1. **`vramless init`** checks your AWS account and region and asks how you want to run.
2. **`vramless up`** creates a small, private, tagged stack in your account: a network, a bucket for the model weights, and a Spot GPU machine that stays off. It starts a gateway on `127.0.0.1:4141`, adds a `vramless` provider to opencode's config and opens opencode.
3. **The first request wakes the GPU.** The gateway decides, for every request, whether the GPU can answer. If it can't yet, a frontier model answers and the next request goes to the GPU once it is ready.
4. **15 minutes without a request turns the GPU off.** You pay for the minutes it ran, a little for the weights in S3, and the frontier model per token when it answers.

`vramless status` shows what is running and what to fix, and `vramless cost` shows what each session, day and model cost.

### Ways to run it

| Mode | What runs | Command |
|---|---|---|
| **Solo** (default) | A Spot GPU in your account, a frontier model as fallback while it wakes | `vramless up` |
| **Hybrid** | As Solo, and opencode's *plan* agent uses a frontier model while the *build* agent stays on your GPU | `vramless up --hybrid ergo` |
| **Frontier only** | No GPU at all: every request goes to a frontier model, nothing runs or bills while idle | `vramless up --gpu off` |
| **Team** | One GPU shared by a group, with a key and a quota for each person | Coming |
| **Scale** | A pool of GPUs behind a load balancer for a department | Coming |

The default model is Qwen4 35B-A3B at FP8. `--budget` serves the same model at 4-bit on a cheaper GPU. `vramless models` lists the GPU models and the frontier models, with their prices and benchmark scores.

## Privacy

- **Your GPU's prompts go only to machines in your AWS account.** One port is open, to your address only. There is no SSH, the root disk is encrypted, and your laptop pins the machine's certificate.
- **Frontier models run where you choose:** Amazon Bedrock in your account (the default, which doesn't train on prompts or share them with the model's maker), [OpenRouter](https://openrouter.ai) (every request requires zero data retention and fails rather than go elsewhere), or your own OpenAI-compatible endpoint. Only the last two leave your AWS account.
- **Secrets never go in files.** API keys live in AWS Systems Manager and in an environment variable, never in a file, a log or opencode's config.
- **No telemetry, no hosted service.** Vramless holds no certification itself; it configures AWS services that have their own. The [privacy page](https://vramless.com/privacy/) lists what is true and what is not.

## Status and roadmap

**v0.1** is out: Solo, Hybrid and Frontier-only modes on macOS and Linux, in `ca-central-1`. It is early software: the live checks that ran against a real AWS account are in [docs/live-checks.md](docs/live-checks.md), and the ones still open are listed in [PLAN.md](PLAN.md).

| Release | Adds |
|---|---|
| **v0.1** (now) | Solo, Hybrid and Frontier only, on macOS and Linux |
| v0.2 | Windows, with WinGet and Scoop |
| v0.3 | US regions |
| v0.4 | Team mode |
| v0.5 | Scale mode |
| v1.0 | The official launch, with every figure on the site tied to a benchmark file |

Something broke, or you have an idea? [Open an issue](https://github.com/momoElbn/vramless/issues). Contributions are welcome: start with [docs/development.md](docs/development.md).

## Documentation

- [Frontier models](docs/frontier-models.md): fallback and hybrid, Bedrock, OpenRouter and your own API, and the backups.
- [Development](docs/development.md): building, testing and trying a build on AWS or on a laptop with no cloud account.
- [VRAMLESS.md](VRAMLESS.md): what the product is, who it is for, and why it is designed this way.
- [PLAN.md](PLAN.md): the build plan, phase by phase.
- [docs/architecture/](docs/architecture/): diagrams of the network and the request flow.
- [bench/results/](bench/results/): every benchmark figure Vramless quotes comes from a file here.

## License

[Apache-2.0](LICENSE)
