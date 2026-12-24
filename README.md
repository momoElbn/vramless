<p align="center">
  <img src="docs/assets/hero.png" alt="The Vramless banner and the plan that `vramless up --dry-run` prints: the model, the plan agent and the fallback, ready to start." width="900">
</p>

<h1 align="center">Big models. Your cloud.<br>Zero idle cost.</h1>

<p align="center">
  <b>Vramless runs the best open coding models on a GPU in your own AWS account,<br>turns it off the minute you stop, and keeps your code where it belongs: with you.</b>
</p>

<p align="center">
  <a href="https://github.com/momoElbn/vramless/releases"><img alt="Release" src="https://img.shields.io/github/v/release/momoElbn/vramless?color=1668ec&style=flat-square"></a>
  <a href="https://github.com/momoElbn/vramless/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/momoElbn/vramless/ci.yml?branch=main&label=ci&style=flat-square"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-1668ec?style=flat-square"></a>
  <img alt="macOS, Linux and Windows 11" src="https://img.shields.io/badge/macOS%20%C2%B7%20Linux%20%C2%B7%20Windows%2011-supported-1a1b1f?style=flat-square">
  <img alt="No telemetry" src="https://img.shields.io/badge/telemetry-none-3ecf8e?style=flat-square">
</p>

<p align="center">
  <a href="https://vramless.com"><b>vramless.com</b></a> &nbsp;·&nbsp;
  <a href="#quickstart">Quickstart</a> &nbsp;·&nbsp;
  <a href="#how-it-works">How it works</a> &nbsp;·&nbsp;
  <a href="#ways-to-run-it">Modes</a> &nbsp;·&nbsp;
  <a href="#private-by-design">Privacy</a> &nbsp;·&nbsp;
  <a href="#documentation">Docs</a>
</p>

<br>

```sh
brew install momoelbn/tap/vramless && vramless init && vramless up
```

On Windows 11, in PowerShell:

```powershell
scoop bucket add vramless https://github.com/momoElbn/scoop-bucket; scoop install vramless; vramless init; vramless up
```

Coding agents write the code now. The good ones need a big GPU, and you have two bad choices: rent one all month and pay for the hours you sleep, or send your code to a hosted API and hope. Vramless is the third way. It builds a small private stack in **your** AWS account, serves an open model from a **Spot GPU that scales between zero and one**, and gives [opencode](https://opencode.ai) an OpenAI-compatible endpoint on your laptop. When you stop, so does the bill.

<br>

## Why Vramless

<table>
  <tr>
    <td width="25%" valign="top"><h4>Zero idle cost</h4>The GPU is off until your first request. Fifteen minutes without one turns it off again, even if your laptop is asleep.</td>
    <td width="25%" valign="top"><h4>Your account, your data</h4>Prompts go to a GPU in your AWS account. There is no Vramless server, no sign-up and no telemetry.</td>
    <td width="25%" valign="top"><h4>Never stuck waiting</h4>While the GPU starts, or when AWS takes the Spot machine back, a frontier model answers, so the agent keeps working.</td>
    <td width="25%" valign="top"><h4>One command</h4><code>vramless up</code> builds the stack, starts the gateway, points opencode at it and opens it.</td>
  </tr>
</table>

<br>

## Tested on a real AWS account

Every figure below was measured on the maintainer's own account in `ca-central-1`, December 15 to 16, 2026. The raw result files are in this repository; nothing here is an estimate.

| | | |
|---|---|---|
| **1,048,576** tokens of context | measured on one RTX PRO 6000 with 96 GB | [`context-qwen4-35b-2026-12-15.json`](bench/results/context-qwen4-35b-2026-12-15.json) |
| **232–249** tokens a second | in opencode, Qwen4 35B-A3B FP8, four real coding tasks | [`phase9-live-2026-12-15.json`](bench/results/phase9-live-2026-12-15.json) |
| **1.4 s** to the first token with the GPU off | answered by the frontier fallback while the GPU wakes | [`phase10-live-2026-12-16.json`](bench/results/phase10-live-2026-12-16.json) |
| **13 s** between billed time and uptime | 562 s billed for 549 s of uptime | [`coldstart-2026-12-15.json`](bench/results/coldstart-2026-12-15.json) |

A cold GPU takes minutes to boot (about 9 minutes on its first boot, from [`phase9-live-2026-12-15.json`](bench/results/phase9-live-2026-12-15.json)), which is exactly what the frontier fallback is for.

<br>

## Quickstart

You need an AWS account with credentials on your laptop (`aws sso login` or `aws configure`) and [opencode](https://opencode.ai) 2.x. A GPU stack also needs a Spot GPU quota, which `vramless init` checks and links to; `vramless init --gpu off` serves a frontier model with no GPU and needs none.

```sh
brew install momoelbn/tap/vramless
vramless init
vramless up
```

`vramless init` runs once: it checks your account, tells you how to fix anything missing and asks a few questions. `vramless up` is what you run for each coding session. `vramless down` turns the GPU off at once, and `vramless down --remove` deletes everything Vramless created.

<details>
<summary><b>No Homebrew, or on Linux?</b> Install from the release archive.</summary>

<br>

Every release has archives for macOS and Linux (arm64 and amd64) on the [releases page](https://github.com/momoElbn/vramless/releases). Each one holds the `vramless` program and the `linux-amd64` folder with the program the CLI installs on the GPU instance, so keep them together:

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

The gateway runs as a user service, so Linux needs a systemd user session.

</details>

### On Windows 11

From v0.2, in PowerShell. Install [opencode](https://opencode.ai) 2.x first, then:

```powershell
scoop bucket add vramless https://github.com/momoElbn/scoop-bucket
scoop install vramless
vramless init
vramless up
```

Scoop needs the bucket added once, which is the first line. Open a new terminal after installing so that `vramless` is on your PATH. WinGet is on its way: `winget install vramless` works once Microsoft has approved the package (its ID is `momoelbn.vramless`).

The gateway runs as a Scheduled Task of your own account (`Vramless\gateway-<stack>`), which starts when you sign in, restarts if it stops and needs no administrator rights. `vramless down` removes it. Everything else, including `init`, `up`, `down` and the opencode setup, is the same as on macOS and Linux, and the opencode setup is written to `~\.config\opencode\opencode.json`.

<details>
<summary><b>No Scoop?</b> Install from the release zip.</summary>

<br>

The release has a `windows_amd64` and a `windows_arm64` zip. Check it against `checksums.txt`, unzip it into a folder of its own, keep the `linux-amd64` folder next to `vramless.exe` (it holds the program the CLI installs on the GPU instance), and put that folder on your PATH.

```powershell
$V = "0.2.0"
Invoke-WebRequest "https://github.com/momoElbn/vramless/releases/download/v$V/vramless_${V}_windows_amd64.zip" -OutFile vramless.zip
Invoke-WebRequest "https://github.com/momoElbn/vramless/releases/download/v$V/checksums.txt" -OutFile checksums.txt
(Get-FileHash vramless.zip -Algorithm SHA256).Hash.ToLower()   # must match the vramless_${V}_windows_amd64.zip line in checksums.txt
Expand-Archive vramless.zip -DestinationPath "$HOME\vramless"
[Environment]::SetEnvironmentVariable("Path", "$([Environment]::GetEnvironmentVariable('Path', 'User'));$HOME\vramless", "User")
```

</details>

<br>

## How it works

```mermaid
flowchart LR
    A["opencode<br/>your coding agent"] --> G["Gateway<br/>127.0.0.1:4141 on your laptop"]
    G -- "GPU ready" --> P[("Spot GPU<br/>in your AWS account")]
    G -- "GPU off, waking<br/>or reclaimed" --> F["Frontier model<br/>Amazon Bedrock, your account"]
    G -. "wakes it" .-> P
    S[("Model weights<br/>in your S3 bucket")] --> P
```

1. **`vramless init`** checks your AWS account and region and asks how you want to run.
2. **`vramless up`** creates a small, private, tagged stack in your account: a network, a bucket for the weights and a Spot GPU machine that stays off. It starts the gateway, adds a `vramless` provider to opencode's config and opens opencode.
3. **The first request wakes the GPU.** For every request the gateway decides whether the GPU can answer. If it can't yet, a frontier model answers, and the next request goes to the GPU once it is ready.
4. **Fifteen minutes without a request turns the GPU off.** You pay for the minutes it ran, a little for the weights in S3, and the frontier model per token when it answers.

Always know where you stand:

```text
  vramless  dev  ·  ergo, no GPU  ·  ca-central-1

  Gateway     running on http://127.0.0.1:4141/v1
  Model       Amazon Ergo 1.0 · Bedrock · US
  Today       0 requests · 0 tokens in, 0 out · $0.00
```

`vramless status` shows what is running and what to fix, and `vramless cost` shows what each session, day and model cost. `vramless up --dry-run` shows the plan and what AWS would bill before it creates anything. After an upgrade it also says when the gateway is still running an older version; `vramless up` restarts it.

<br>

## Ways to run it

| Mode | What runs | Command |
|---|---|---|
| **Solo** (default) | A Spot GPU in your account, a frontier model as fallback while it wakes | `vramless up` |
| **Hybrid** | As Solo, and opencode's *plan* agent uses a frontier model while the *build* agent stays on your GPU | `vramless up --hybrid ergo` |
| **Frontier only** | No GPU at all: every request goes to a frontier model, and nothing runs or bills while you're idle | `vramless up --gpu off` |
| **Team** | One GPU shared by a group: 5 people at 1M context or 10 at 512K, all with full contexts ([measured](bench/results/team-capacity-2026-12-24.json)) | `vramless up --tier team` |
| **Scale** | A pool of GPUs behind a load balancer for a department | *Coming* |

The default model is Qwen4 35B-A3B at FP8. `--tier budget` serves the same model at 4-bit on a cheaper GPU, `--tier premium` on a faster one, `--tier team` on the 96 GB GPU. `vramless models` lists the GPU models and the frontier models, with their prices and benchmark scores. `vramless scores` compares Canada and three US regions: how likely AWS is to have each GPU, its price, and your quota. Frontier models run on Amazon Bedrock in your account by default, with OpenRouter or your own OpenAI-compatible API as options: see [Frontier models](docs/frontier-models.md).

<br>

## Private by design

- **Your GPU's prompts go only to machines in your AWS account.** One port is open, to your address only. There is no SSH, the root disk is encrypted, and your laptop pins the machine's certificate.
- **Frontier models run where you choose:** Amazon Bedrock in your account (the default, which doesn't train on prompts or share them with the model's maker), [OpenRouter](https://openrouter.ai) (every request requires zero data retention and fails rather than go elsewhere), or your own endpoint. Only the last two leave your AWS account.
- **Secrets never go in files.** API keys live in AWS Systems Manager and an environment variable, never in a file, a log or opencode's config.
- **No telemetry, no hosted service.** Vramless holds no certification itself; it configures AWS services that have their own. The [privacy page](https://vramless.com/privacy/) says what is true and what is not.
- **Every resource is tagged** `vramless:stack`, `vramless:version` and `vramless:managed=true`, so you can see all of it, and `vramless down --remove` deletes all of it.

<br>

## What it costs

Vramless is free and open source. You pay AWS for what you use:

| Item | When you pay |
|---|---|
| GPU Spot instance | Only while it runs, by the minute. Off after 15 minutes idle, or at once with `vramless down`. |
| Disk and public IPv4 address | Only while the instance runs. |
| Model weights in S3 | Always, a small monthly storage cost. `vramless down --purge` deletes them. |
| Frontier model | Per token, only when the fallback answers or hybrid mode is on. |

<br>

## FAQ

<details>
<summary><b>Do I need a GPU quota from AWS?</b></summary>
For a GPU stack, yes: a Spot quota for G instances, which a new account starts without. <code>vramless init</code> checks it and links to the request. <code>vramless init --gpu off</code> serves a frontier model on Bedrock and needs no quota.
</details>

<details>
<summary><b>What happens when AWS takes the Spot machine back?</b></summary>
The agent on the GPU hears the interruption notice and tells the gateway, which stops sending it new requests. The frontier fallback answers at once, and Auto Scaling launches a replacement.
</details>

<details>
<summary><b>Can I use it with something other than opencode?</b></summary>
<code>vramless up</code> configures and opens opencode. The gateway is a plain OpenAI-compatible API on <code>127.0.0.1:4141</code>, so any client that speaks it can use it, with the key in <code>VRAMLESS_API_KEY</code> as the bearer token.
</details>

<details>
<summary><b>How do I remove everything?</b></summary>
<code>vramless down --remove</code> deletes the stack and the keys it created and keeps the weights bucket; add <code>--purge</code> to delete the bucket too. <code>make cloud-leaks</code> in the repository lists anything still tagged <code>vramless:managed=true</code>.
</details>

<details>
<summary><b>How do I upgrade?</b></summary>
<code>brew upgrade vramless</code> (or the Scoop / WinGet / archive equivalent) replaces the command, but a gateway that is already running keeps the old version. Run <code>vramless up</code> afterwards to restart it; <code>vramless status</code> warns when it hasn't.
</details>

<details>
<summary><b>Is it production-ready?</b></summary>
It is v0.5: early software, tested on a real account (see the live checks in <a href="docs/live-checks.md">docs/live-checks.md</a>) and used by its maintainer. Treat it as you would any new tool that creates cloud resources: read <code>vramless up --dry-run</code> first.
</details>

<br>

## Roadmap

| Release | Adds |
|---|---|
| **v0.1** | Solo, Hybrid and Frontier only, on macOS and Linux |
| **v0.2** | Windows, with Scoop and WinGet |
| **v0.3** | US regions |
| **v0.5** (now) | Team mode, and more models |
| v1.0 | Scale mode and the official launch, with every figure on the site tied to a benchmark file |

The detail is in [PLAN.md](PLAN.md), one phase per pull request.

<br>

## Documentation

- [Frontier models](docs/frontier-models.md): fallback and hybrid, Bedrock, OpenRouter and your own API, and the backups.
- [Regions](docs/regions.md): Canada or the US, how to compare them with `vramless scores`, and keeping data in Canada.
- [More than one computer](docs/multiple-computers.md): use one stack from a MacBook and a Windows PC, or any computers signed in to the same AWS account.
- [Development](docs/development.md): building, testing and trying a build on AWS, or on a laptop with no cloud account.
- [VRAMLESS.md](VRAMLESS.md): what the product is, who it is for, and why it is designed this way.
- [PLAN.md](PLAN.md): the build plan, phase by phase.
- [docs/architecture/](docs/architecture/): diagrams of the network and the request flow.
- [bench/results/](bench/results/): every benchmark figure Vramless quotes comes from a file here.

## Contributing

Something broke, or you have an idea? [Open an issue](https://github.com/momoElbn/vramless/issues). Pull requests are welcome: [docs/development.md](docs/development.md) has what you need to build and test.

<br>

<p align="center">
  <b>If Vramless saves you a GPU bill, a ⭐ helps others find it.</b><br>
  <sub>Apache-2.0 · <a href="https://vramless.com">vramless.com</a></sub>
</p>
