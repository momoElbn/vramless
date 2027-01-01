<p align="center">
  <img src="site/assets/logo.svg" alt="" width="88">
</p>

<h1 align="center">Vramless</h1>

<p align="center">
  <b>Big models. Your cloud. Zero idle cost.</b><br>
  A desktop app for coding agents. They run on a GPU in your own AWS account, on your own hardware,<br>or with the AI accounts you already pay for.
</p>

<p align="center">
  <a href="https://github.com/momoElbn/vramless/releases"><img alt="Release" src="https://img.shields.io/github/v/release/momoElbn/vramless?color=3a3a3a&style=flat-square"></a>
  <a href="https://github.com/momoElbn/vramless/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/momoElbn/vramless/ci.yml?branch=main&label=ci&style=flat-square"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-3a3a3a?style=flat-square"></a>
  <img alt="macOS, Linux and Windows 11" src="https://img.shields.io/badge/macOS%20%C2%B7%20Linux%20%C2%B7%20Windows%2011-supported-1a1b1f?style=flat-square">
  <img alt="No telemetry" src="https://img.shields.io/badge/telemetry-none-3ecf8e?style=flat-square">
</p>

<p align="center">
  <a href="https://vramless.com"><b>Website</b></a> ·
  <a href="#quickstart">Quickstart</a> ·
  <a href="#the-app">The app</a> ·
  <a href="#pick-a-gpu">GPUs and models</a> ·
  <a href="#what-it-costs">Cost</a> ·
  <a href="#privacy">Privacy</a> ·
  <a href="#documentation">Docs</a>
</p>

<p align="center">
  <img src="docs/assets/app.png" alt="The Vramless app with sample projects: a task that waits for the approval of a command, its branch, pull request and changes, and the GPU, which is ready." width="900">
</p>

Describe a change, and an agent makes it in its own copy of your project. You approve its commands, read the diff and merge. **You choose what answers,** and you can use several side by side:

| | What it is | What you need | What it costs |
|---|---|---|---|
| **A GPU in AWS** | An open model on a private GPU. It wakes when you code, and turns itself off after 15 minutes without a request | An AWS account | [What AWS bills](#what-it-costs) while it's on, and a little storage |
| **Your own hardware** | The model server that runs on your computer or in your network. The app finds it, with its model and context | Any server with the OpenAI API, such as llama.cpp, Ollama, LM Studio or vLLM | Nothing |
| **An AI account** | Your Claude, ChatGPT, GitHub Copilot or Google plan, or an API key | An account | The plan you pay for |
| **OpenRouter** | Models of many companies with one key, on their own or for [when your plan runs out](docs/desktop.md#your-plans) | An OpenRouter key | What you use, per token |

There is no Vramless server, no sign-up and no telemetry.

## Quickstart

**1. Install the app**

| macOS | Windows 11 | Linux |
|---|---|---|
| `brew install momoelbn/tap/vramless` | [**Download for Windows**](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Windows-x64-Setup.exe) | [`.deb`](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-amd64.deb) or [`.rpm`](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Linux-amd64.rpm) |
| With [Homebrew](https://brew.sh). [Without it](docs/install.md#the-app) | [For Arm](https://github.com/momoElbn/vramless/releases/latest/download/Vramless-Windows-arm64-Setup.exe) | [For Arm, and the rest](docs/install.md) |

**2. Open it, and choose what answers:** an AI account, your own hardware or a GPU in AWS. The app goes through the steps that needs, and installs [opencode](https://opencode.ai), its agent, if you don't have it. You can add the others later.

**3. Add a project and describe a change.**

<p align="center">
  <img src="docs/assets/welcome.webp" alt="The welcome screen of the Vramless app, which asks what should answer your tasks: an AI account, your own hardware or a GPU in AWS." width="760">
</p>

Windows may warn about an app it doesn't know yet: [what to press](docs/install.md#the-app).

> [!NOTE]
> For a GPU in AWS: a new account has no GPU quota. The setup checks yours and links to the request, which takes AWS minutes to days. Meanwhile, you can work with an AI account, your own hardware, or a frontier model on Amazon Bedrock.

## The app

<p align="center">
  <img src="site/assets/app-review.webp" alt="A task in the Vramless app, with its changes next to it and a comment for the agent on one line of the diff." width="900">
</p>

- **Several tasks at once.** Each works in its own copy of the repository, on its own branch, so your folder stays as it was.
- **From an issue to a merged change.** Start from a GitHub issue, comment on the diff, open the pull request and merge it, without leaving the window.
- **It looks after your pull request.** [Turn on a switch](docs/desktop.md#have-a-pull-request-looked-after), and the agent fixes failed checks and works on reviews, also while the window is closed.
- **You stay in control.** Approve each command, or choose how much the agent may do alone. **Undo** takes a task and its files back.
- **Plan with one model, build with another.** Plan and Build each have their own. A strong model can also [hand work to a helper](docs/own-models.md#let-one-model-lead-and-another-work), such as the one on your graphics card.
- **See what it made.** An answer shows charts, pictures, videos and pages you can try. Questions come with buttons.
- **Your rules and skills work here.** Agents follow your `AGENTS.md` or `CLAUDE.md`, and the skills you made for Claude Code, Codex or opencode are there already. Type `/` to use one, `@` to name a file and `#` to name a pull request.
- **Your GPU in the corner.** Start, stop, today's cost, and a limit for each day.
- **Work with two computers.** One sidebar has the projects of [all your computers](docs/other-computers.md), and each task runs where its project is. Or use the model on your desktop for the projects on your laptop. No account needed.
- **Share a GPU.** One holds up to [10 people](bench/results/team-capacity-2026-12-24.json), and the app finds your team when you sign in to AWS.

[The desktop app](docs/desktop.md) explains all of it.

## In your own editor

Prefer a terminal, or opencode in your own editor? The `vramless` command comes with the app and uses the same GPU in AWS.

```sh
brew install momoelbn/tap/vramless
vramless init
vramless up
```

<p align="center">
  <img src="docs/assets/hero.png" alt="The plan that vramless up --dry-run prints: the model, the plan agent and the fallback, ready to start." width="760">
</p>

On Windows, install it with the setup program above, or with [Scoop](docs/install.md#windows-11-with-scoop), which also installs the app. The command needs AWS credentials on your computer, from the app's sign-in or `aws login`.

`init` checks your account, then asks for the region, the GPU tier and the model, once. `up` shows what AWS will bill and asks before it creates anything, then opens opencode.

## Everyday commands

| Command | What it does |
|---|---|
| `vramless app` | Opens the desktop app |
| `vramless host --install` | Lets your other computers use this one, without a window |
| `vramless up` | Creates what is missing, wakes the GPU and opens opencode |
| `vramless status` | Shows what is running, what today cost and what to fix |
| `vramless down` | Turns the GPU off now |
| `vramless cost` | Shows what each session, day or model cost |
| `vramless models` | Lists the models, with a coding score and today's prices |
| `vramless scores` | Compares regions: your chance of getting each GPU, its price and your quota |

`vramless up --dry-run` shows the whole plan and changes nothing. `vramless down --remove` deletes everything but the model weights.

## Pick a GPU

This is for a GPU in AWS, in Canada or one of three US regions. The app shows the same choices, with your chance of getting each one now.

| Tier | GPU | Model | Context | Answers at |
|---|---|---|---|---|
| **Budget** | NVIDIA L4, 24 GB | Qwen4 35B-A3B, 4-bit | 1M | [102.6 tokens/s](bench/results/budget-strata-iq4-gemini-2026-12-17.json) |
| | | Muse Glimmer 1.5 30B, 3-bit | 512K | [59–66 tokens/s](bench/results/budget-glimmer-g6-2xlarge-512k-2026-12-25.json) writing code |
| **Premium** | RTX PRO 4500, 32 GB | Qwen4 35B-A3B, 4-bit | 1M | [242.9 tokens/s](bench/results/budget-strata-g7-4xlarge-cuda13-2026-12-20.json) |
| | | Muse Glimmer 1.5 30B, 4-bit | 1M | [229–261 tokens/s](bench/results/premium-glimmer-g7-4xlarge-2026-12-24.json) writing code |
| | | Muse Glimmer 1.5 30B, 4-bit | 512K | [221–252 tokens/s](bench/results/premium-glimmer-g7-2xlarge-512k-2026-12-25.json) writing code |
| **Team** | RTX PRO 6000, 96 GB | Qwen4 35B-A3B, FP8 | 1M or 512K each | [232–249 tokens/s](bench/results/phase9-live-2026-12-15.json) for one person, in opencode; [97 tokens/s](bench/results/team-everyday-2026-12-24.json) each for 8 people at once |
| | | Muse Glimmer 1.5 30B, 4-bit | 1M or 512K each | [124 tokens/s](bench/results/team-everyday-muse-glimmer-1.5-team-1m-2026-12-25.json) each for 8 people at once |

`vramless init` asks which one you want, or name it: `vramless up --tier premium`.

Each speed is from its own test, so compare them loosely. The Budget and Premium ones are for a short prompt, and the Team ones for 8 people are for 100,000 tokens each: answers get slower as the context fills. The linked files say how each was measured. More models are on the way: see [all models](https://vramless.com/models/).

## Ways to run it

These are for a GPU in AWS too. The app has them in its settings.

| Mode | What runs | Command |
|---|---|---|
| **Solo** | Your GPU, with a frontier model while it wakes | `vramless up` |
| **Hybrid** | A frontier model plans, your GPU writes the code | `vramless up --hybrid ergo` |
| **Frontier only** | No GPU: you pay per token | `vramless up --gpu off` |
| **Team** | One GPU for 5 people at 1M context, or 10 at 512K | `vramless up --tier team` |
| **Scale** | A pool of GPUs for a department | *Later* |

## How it works

```mermaid
flowchart LR
    A["Vramless app, or opencode"] --> G["Vramless gateway<br/>on your laptop"]
    A -- "if you choose it" --> O["Your own hardware,<br/>or an AI account"]
    G -- "GPU ready" --> P["Spot GPU<br/>in your AWS account"]
    G -- "GPU off or starting" --> F["Frontier model<br/>Amazon Bedrock"]
    S[("Model weights<br/>in your S3 bucket")] --> P
```

With a GPU in AWS:

1. **Start** in the app, or `vramless up`, builds a small private stack in your account with Terraform, and starts a gateway on your laptop.
2. Your first request wakes a **Spot GPU**: spare AWS capacity, sold at a discount.
3. Until it is ready, the frontier model answers. After that, requests go to your GPU.
4. When you stop, the GPU turns itself off.

A GPU takes about [9 minutes](bench/results/phase9-live-2026-12-15.json) to boot, plus the time AWS takes to find one. The [architecture page](docs/architecture/README.md) has the full diagrams. Your own hardware and your AI accounts don't go through the gateway: the app's agent talks to them directly.

## What it costs

Vramless is free. With your own hardware or an AI account, there is nothing to pay AWS. With a GPU in AWS, you pay AWS for the minutes it runs, and a little for storage. This is a full-time month: 7 hours a day, 22 days, in Canada, in US dollars.

| Tier | A month on Spot | The same hours at the regular price |
|---|---|---|
| Budget | about $79 | $277 |
| Premium, 512K | about $217 | $451 |
| Premium, 1M | about $269 | $543 |
| Team, for everyone together | about $415 | $815 |

These are [estimates from AWS prices](bench/results/cost-month-2026-12-23.json) in the week to December 23, 2026, not a bill. They leave out tax, start-up time and what the frontier model answers, which is billed per token. Spot prices change: `vramless up` shows an estimate for your own hours before it creates anything.

## Privacy

- **Your own hardware:** your prompts stay on your computer or your network.
- **An AI account:** your code goes to the company behind it, and the model menu says so. The sign-in stays on your computer.
- **OpenRouter in the app:** your code goes to OpenRouter and the model's provider. Every request asks for providers that keep nothing and don't train on it, and fails rather than go elsewhere.
- **A GPU in AWS:** prompts to it go only to your AWS account. One port is open, to your address alone, and there is no SSH.
- **You choose the frontier model's provider.** Bedrock runs under your AWS account and doesn't train on your prompts. OpenRouter and your own API are options, and `--fallback off` uses none.
- **Keys for AWS and your stack's frontier models never go in files.** They live in AWS Systems Manager. A key you connect in the app, such as OpenRouter's, is kept by opencode on your computer.
- **You can see and delete all of it.** Every AWS resource is tagged, and **Delete everything** in the app's settings removes them.

By default, frontier models process requests in the US. If your data has to stay in Canada, read [Regions](docs/regions.md#when-data-has-to-stay-in-canada). Vramless holds no certification of its own; the [privacy page](https://vramless.com/privacy/) says exactly what is and isn't covered.

## FAQ

<details>
<summary><b>Do I need an AWS account?</b></summary>
<br>
No. With an AI account or your own hardware, you never sign in to AWS. You can add a GPU later, or <a href="docs/desktop.md#work-without-a-gpu">stop using yours</a> when you get better hardware.
</details>

<details>
<summary><b>Which model servers work?</b></summary>
<br>
Any server with the OpenAI API, on any port: llama.cpp, Strata, Basalt, Radiance, vLLM, SGLang, LM Studio, Ollama and others. The app reads the context your server runs with, so there is nothing to set. Servers that ask for a key aren't supported yet. See <a href="docs/own-models.md#use-your-own-hardware">Use your own hardware</a>.
</details>

<details>
<summary><b>Is a GPU in AWS cheaper than a hosted API?</b></summary>
<br>
Usually not. Hosted APIs for open models win on price. It is for keeping your code in your own account, or for using AWS credits you already have.
</details>

<details>
<summary><b>What happens when AWS takes the Spot GPU back?</b></summary>
<br>
AWS gives about two minutes' notice. The gateway stops sending new requests to that GPU, the frontier model answers, and a replacement starts by itself. An answer cut off midway ends with an error, and you ask again.
</details>

<details>
<summary><b>What if there is no Spot GPU available?</b></summary>
<br>
<code>vramless scores</code> shows which region and GPU you are most likely to get. The frontier model keeps answering while Vramless waits for one.
</details>

<details>
<summary><b>Can I use something other than opencode?</b></summary>
<br>
Yes. The app's agent is opencode, but the gateway is an OpenAI-compatible API on <code>127.0.0.1:4141</code>, with the key in <code>VRAMLESS_API_KEY</code>. <code>vramless up --no-code</code> starts it without opening opencode.
</details>

<details>
<summary><b>Can I use it from two computers?</b></summary>
<br>
Yes. The app on your laptop can <a href="docs/other-computers.md">work on your desktop</a>, with its projects, agents and models. And one GPU in AWS serves <a href="docs/multiple-computers.md">several computers</a> that are signed in to the same account.
</details>

<details>
<summary><b>Is it ready for production?</b></summary>
<br>
It is early software, tested on a real AWS account: the <a href="docs/live-checks.md">live checks</a> say what passed and what hasn't been tried. Start with <code>vramless up --dry-run</code>.
</details>

## Documentation

| Use it | Understand it |
|---|---|
| [Install, upgrade and remove](docs/install.md) | [What Vramless is, and why](VRAMLESS.md) |
| [The desktop app](docs/desktop.md) | [Architecture](docs/architecture/README.md) |
| [Frontier models](docs/frontier-models.md) | [Decisions](docs/decisions.md) |
| [The models you already have](docs/own-models.md) | [Build plan](PLAN.md) |
| [Regions](docs/regions.md) | [Live checks](docs/live-checks.md) |
| [Work on another computer](docs/other-computers.md) | [Benchmark results](bench/results/) |
| [One GPU on several computers](docs/multiple-computers.md) | [Code signing policy](docs/code-signing.md) |

## Roadmap

- [x] Solo, hybrid and frontier-only modes
- [x] Windows
- [x] One stack on several computers
- [x] Team mode
- [x] US regions
- [x] Muse Glimmer 1.5 on every GPU tier
- [x] Notifications on Windows
- [x] The desktop app
- [x] Your own AI accounts and hardware
- [x] Working on another computer
- [ ] Signed installers for macOS and Windows
- [ ] [Faster cold starts](https://github.com/momoElbn/vramless/issues/64)
- [ ] [Dashboards and traces](https://github.com/momoElbn/vramless/issues/65)
- [ ] [Coding tests for each model](https://github.com/momoElbn/vramless/issues/66)
- [ ] Later: [Scale mode](https://github.com/momoElbn/vramless/issues/62), a pool of GPUs for a department

v1.0.0 is when someone new can install the app, sign in and finish a task without help. The rest of its work is in [its milestone](https://github.com/momoElbn/vramless/milestone/1).

## Contributing

Bug reports, ideas and pull requests are welcome, and most of the code can be built and tested without AWS. Start with [CONTRIBUTING.md](CONTRIBUTING.md) or a [good first issue](https://github.com/momoElbn/vramless/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22). Found a security problem? [Report it privately](SECURITY.md).

## License

[Apache-2.0](LICENSE)
