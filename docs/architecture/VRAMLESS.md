<!-- Copy of VRAMLESS.md at the repository root. Edit that file, then run `make docs`. -->

# Vramless

> Big models, your cloud, zero idle cost.

What Vramless is, who it is for, how it works and the choices behind it. Each choice has a number (D1 to D85) and its full story in [docs/decisions.md](docs/decisions.md). The build plan is [PLAN.md](PLAN.md), and the diagrams are in [docs/architecture](docs/architecture/README.md).

## 1. What it is

Vramless is a **desktop app** for coding agents, on macOS, Windows and Linux (D44). You add a project and describe a change. An agent, [opencode](https://opencode.ai), does the work in its own copy of your code, and you approve its commands, read the diff and merge the pull request.

**You choose what answers your tasks,** on the first screen or later in the settings, and you can use several side by side:

| | What it is | Decisions |
|---|---|---|
| **A GPU in AWS** | An open model on a GPU in your own AWS account. You pay only while you use it | D1, D9, D46 |
| **Your own hardware** | The model server that runs on your computer or in your network, whatever its engine. The app finds it and uses the model and the context it runs with | D68, D83 |
| **An AI account** | Your Claude, ChatGPT, GitHub Copilot or Google plan, or an API key | D67, D72, D76 |

Only the first needs AWS. It is where Vramless began: good open coding models need a GPU with a lot of memory (VRAM), which most laptops don't have. For it you sign in to AWS in your browser and pick a GPU and a region, and the GPU's state, Start, Stop and today's cost are always in the corner.

One model can also lead while others work (D69), and the window can be on your laptop while the agents, the code and the models are on your desktop (D70), or only the model is (D84). One sidebar has the projects of all your computers (D85), without an account.

The same download has a command, for people who use the GPU in AWS from their own editor or terminal:

- `vramless init`, once: checks your AWS account, says how to fix what is missing and asks a few questions.
- `vramless up`, for each session: creates what is missing, starts a small gateway on your laptop, wakes the GPU and opens opencode.
- `vramless down`: turns the GPU off. It also turns itself off after 15 minutes without a request.

While the GPU starts, or when AWS takes the machine back, a hosted **frontier model** can answer, so the agent keeps working.

There are five ways to run a GPU in AWS:

| Mode | What runs | Idle cost |
|---|---|---|
| **Solo** (default) | One GPU for one person, with a frontier model as the fallback | Storage for the weights |
| **Hybrid** | As Solo, and opencode's *plan* agent always uses a frontier model | The same |
| **Frontier only** | No GPU: every request goes to a frontier model, billed per token | Nothing |
| **Team** | One 96 GB GPU shared by several people | The same as Solo |
| **Scale** (planned, after v1.0) | A pool of GPUs behind a load balancer | The load balancer |

**What it is not.** It is not a hosted service, and its maker never sees your prompts or code. A GPU in AWS is not cheaper than hosted APIs for open models: they win on price. It is for people who want their code to stay in their own cloud account, or who have AWS credits to spend.

## 2. Who it is for

| Who | What they run |
|---|---|
| Someone who pays for Claude, ChatGPT, Copilot or Google already | The app, with that account |
| Someone with a good graphics card, or a model server at home | The app, with their own hardware |
| A developer without a big GPU, who wants privacy or has AWS credits | The app, or `vramless init` and then `vramless up` |
| Someone who wants a frontier model for the hard thinking | `vramless up --hybrid ergo` |
| Someone without a GPU quota yet | `vramless init --gpu off` |
| A team that wants a private shared model, without Kubernetes | `vramless up --tier team`: the first person makes the team, the others join with the same command |
| A company whose data has to stay in Canada | The default region, with `--fallback off` |

**The goal we measure ourselves by,** for a GPU in AWS: from install to a working opencode session on your own GPU in under 15 minutes of your time, not counting the wait for AWS's GPU quota.

## 3. Models and hardware

With your own hardware or an AI account, the models are the ones you have there. For a GPU in AWS, the tier picks the GPU (D29, D30):

| Tier | GPU | Default model | Engine | Context |
|---|---|---|---|---|
| **Budget** | NVIDIA L4, 24 GB (`g6.4xlarge`, `gr6.4xlarge`; `g6.2xlarge` for Glimmer) | Qwen4 35B-A3B, 4-bit | Strata | 1M |
| **Premium** | RTX PRO 4500, 32 GB (`g7.4xlarge`, `g7.2xlarge`) | Qwen4 35B-A3B, 4-bit | Strata | 1M, or 512K on the smaller one |
| **Team** | RTX PRO 6000, 96 GB (`g7e.2xlarge`, `g7e.4xlarge`) | Qwen4 35B-A3B, FP8 | vLLM | 1M or 512K for each person |

- **Muse Glimmer 1.5 30B** is a second choice on every tier (D32, D37, D38). **Mistral 5 Nano** is a third choice on Premium and Team (D102); on Budget it waits for its live check.
- **Without a tier**, `vramless up` uses Qwen4 FP8 on the Team tier's GPU, for one person (D14).
- **Frontier models** are too big for one GPU, so they are hosted. The default is Amazon Ergo 1.0 on Bedrock (D23), with DeepSeek V3.2 and MiniMax M2.5 as backups (D22). Kimi K3.1, Claude Haiku 5.5 and Claude Sonnet 5.5 are the other choices.

`vramless models` lists them all with a coding score and today's prices. The source of truth is [models/catalog.yaml](models/catalog.yaml).

## 4. How it works

**With your own hardware or an AI account,** the app's agent talks to the model server or the service directly. There is no gateway and nothing in AWS. Claude's sign-in goes through Anthropic's own Claude Code, and a Google account's tasks run in Google's own agent, Antigravity.

The rest of this section is about a GPU in AWS.

**On your laptop**, one Go program is the CLI, the desktop app and the **gateway**: an OpenAI-compatible API on `127.0.0.1:4141` that opencode talks to. The app is a window over a private opencode, which it starts and ends with itself (D41).

**In your AWS account**, `vramless up` uses Terraform to create a network, an Auto Scaling group of zero or one Spot GPU, a bucket for the weights, and a few parameters and logs. There is no NAT gateway and no load balancer, so nothing but storage bills while you are idle.

**On the GPU machine**, a small **agent** handles HTTPS, passes requests to the model server, watches for AWS's notice that it wants the machine back, and turns the GPU off when it is idle, even if your laptop is asleep.

**For each request**, the gateway:

1. checks the API key;
2. sends it to the GPU if the GPU is ready;
3. otherwise wakes the GPU, and meanwhile lets the frontier model answer (or waits, or returns an error, as you chose);
4. streams the answer back and records the tokens and the cost;
5. retries elsewhere only if no part of the answer has reached you yet.

**Hybrid** adds a second model to the same gateway. opencode's plan agent uses the frontier model and its build agent the GPU, so you always see which one answers (D17).

**Team** adds one DynamoDB table with who has joined, the context each person reserves (512K or 1M) and what each has used. Everyone keeps their own gateway, and joining is one command (D31). One GPU holds 5 people at 1M or 10 at 512K, with every context full (`bench/results/team-capacity-2026-12-24.json`).

**Several computers** can use the same stack: its Terraform state is in your account, not on one laptop (D27).

## 5. Key decisions

| Topic | What we chose | Decisions |
|---|---|---|
| Infrastructure | An Auto Scaling group, Terraform and Spot. No Kubernetes in any mode | D1, D5, D9, D10 |
| Network | The GPU has a public address that only yours can reach, with a pinned certificate and a key | D3, D4 |
| Weights | Copied once into your bucket, then loaded from there | D6 |
| Tiers | Named for what they are for; each has a model tested on its GPU | D14, D15, D24, D28, D29, D30, D32 |
| Frontier models | Bedrock in your own account by default; OpenRouter or your own API as options | D19, D20, D21 |
| Which frontier models | The default and the backups work on a new AWS account without a request; others are marked red | D22, D23, D33, D36 |
| Hybrid | opencode chooses by agent; the gateway never guesses which request is hard | D17 |
| Teams | The AWS account is the trust boundary: no admins, no approvals | D2, D31 |
| Regions | Canada by default, three in the US, and never moved for you | D35 |
| Numbers | Only from a result file committed in this repository | D12, D34 |
| Desktop app | The main way in: one download, everything in the window, each task in its own copy of the code | D41, D42, D43, D44, D45 |
| What answers | A GPU in AWS, the person's own hardware or their AI accounts, as equals; a GPU isn't needed | D67, D68, D75 |
| A plan at its limit | The task goes on with an OpenRouter model if the person says so; nothing switches by itself | D88, D89 |
| Local model servers | Found on any port and used as they run, whatever the engine | D83 |
| Other computers | Paired once and encrypted: the model of one for the projects of another, or the window on one and everything else on the other. One sidebar has the projects of all | D70, D73, D74, D84, D85 |
| Signing in to AWS | On AWS's own page, with temporary credentials; the app never asks for an access key | D46 |
| Commands | A few for every day, each question with a flag | D16 |

## 6. Security and privacy

**Your own hardware.** Prompts stay on your computer or your network.

**AI accounts.** Your code goes to the company behind the account, under its terms, and the app says so. opencode, Claude Code or Antigravity keeps the sign-in on your computer. Vramless passes a pasted key on once, and never logs, writes or shows it.

**OpenRouter in the app.** Requests pass through the app on your computer, which asks for providers that keep nothing and don't train on your code, on every one. opencode keeps the key.

**Your GPU in AWS**
- Prompts sent to the GPU go only to a machine in your AWS account.
- One port is open (443), only to your address, or to the addresses of team members seen in the last 24 hours. There is no SSH, the disk is encrypted, and your laptop checks the machine's certificate.

**Frontier models.** `--fallback off` and `--hybrid off` turn them off. Otherwise, where a request goes depends on the provider:

| Provider | What happens to a request |
|---|---|
| **Amazon Bedrock** (default) | Stays under your AWS account. It is not used for training and not shared with the model's maker. For some models AWS keeps requests for a limited time to detect abuse; `init` shows your setting. |
| **OpenRouter** | Goes only to a provider that keeps nothing and collects nothing (`zdr: true`, `data_collection: deny`), and fails if there is none. Some providers count keeping requests to detect abuse as "safety retention": OpenRouter's "ZDR only" account setting excludes them, and `init` links to it. |
| **Your own API** | Goes to the address you gave, under that provider's terms. |

**Where Bedrock processes a request**
- Amazon Ergo 1.0 runs in US regions, and the backups in `us-east-1` only.
- Only Claude Haiku 5.5 and Sonnet 5.5 have a route that stays in Canada, and a new account has to ask AWS for them.
- `routing: country` never uses a route outside the stack's country. From Canada it turns frontier models off unless you name one of those two.
- `init` names the regions before you agree.

**Keys and data**
- The app signs in to AWS in your browser and keeps temporary credentials where AWS's own tools do, under `~/.aws`. It never sees your password.
- The app's own server answers only its window, on this computer. Twice a day at most, the app asks GitHub whether there is a new version, and says nothing about you.
- The keys of the gateway and of your stack's frontier models live in AWS Systems Manager, never in a file, a log or opencode's config.
- There is no telemetry. Usage records stay on your laptop, or in your account's team table, and never hold prompt text.
- A paired computer can run any command on the other, as with SSH. The connection is encrypted, only on private addresses, and off until you turn it on.
- In a team, anyone who can sign in to the AWS account can join.
- `vramless down --remove` deletes everything but the weights, and `--purge` deletes those too.

Vramless holds no certification of its own.

## 7. What it costs

Vramless is free. Your own hardware costs nothing more, and an AI account costs the plan or the key you pay for. For a GPU in AWS, this is what AWS bills:

| Item | When it bills |
|---|---|
| Spot GPU, its disk and its public address | Only while it runs |
| Weights in S3, logs and parameters | Always; small |
| Frontier model | Per token, only when it answers |

`vramless up` shows an estimate from today's AWS prices before it creates anything, and `vramless cost` shows what each session cost. An example month for each tier is in the [README](README.md#what-it-costs).

## 8. Risks

| Risk | What we do about it |
|---|---|
| AWS refuses or delays the GPU quota | `init` checks it first; a frontier-only stack needs none |
| No Spot capacity in the region | `vramless scores` compares the regions; `up` offers another tier |
| Starting a GPU takes minutes | The frontier model answers meanwhile; a pre-built machine image is planned (Phase 14) |
| A frontier provider refuses requests | Backups, a short retry, then the request waits for the GPU |
| Engines and models change fast | Images and weights are pinned, and a model is offered only after a live check. Strata still downloads its engine when the machine starts, so its pin is partial |
| AWS retires a frontier model | It is removed before its end of life, and stacks that used it are told what to do (D36) |
| Something is left running | The idle timer, a 12-hour limit and `make cloud-leaks` |

## 9. Glossary

- **VRAM:** the GPU's memory. It decides which models fit.
- **Spot:** spare AWS capacity at a discount, which AWS can take back with two minutes' notice.
- **Cold start:** the time from no GPU to the first answer.
- **Context:** how much text the model can take into account at once, in tokens.
- **FP8, 4-bit:** storing a model with fewer bits so it fits a smaller GPU, sometimes with some loss of quality.
- **vLLM, Strata:** the programs that run the model on the GPU.
- **Frontier model:** a large hosted model, used as the fallback, in hybrid mode or on its own.
- **Helper:** a model that does well-defined work for the one that leads a task.
- **Model server:** a program that runs a model and answers with the OpenAI API, such as llama.cpp, Ollama or LM Studio.
- **Stack:** everything Vramless created in AWS under one name, such as `dev`.
