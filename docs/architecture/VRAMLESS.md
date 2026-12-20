<!-- Copy of VRAMLESS.md at the repository root. Edit that file, then run `make docs`. -->

# Vramless

> Big models, your cloud, no usage limit, zero idle cost.

This file describes the product: what it is, who it is for, how it works and why it is built this way. The build steps are in [PLAN.md](PLAN.md). Diagrams are in `docs/architecture/`; they still draw cluster mode, which was dropped on 2026-12-15, until they are redrawn.

---

## 1. The product in plain words

Good open coding models such as Qwen, GLM, Kimi, DeepSeek and Amazon's Ergo now work well inside coding agents like opencode. Running them needs a GPU with a lot of memory (VRAM), and most laptops don't have one.

**Vramless lets you run those models on a GPU in your own AWS account, and only pay while you use it.**

You install one command-line tool. `vramless init` checks your AWS account, says how to fix anything missing and asks a few questions, once. After that, `vramless up` starts each coding session. It does three things:

1. It creates a small, private setup in your AWS account: a network, a storage bucket for the model, and a GPU machine that stays **switched off** until you need it.
2. It starts a small local server on your laptop that speaks the same API as OpenAI.
3. It writes opencode's config so that opencode uses that local server, and opens opencode.

`vramless up` also turns the GPU machine on. It loads the model and streams the answers back. The machine is a "Spot" machine, which is AWS's spare capacity sold at a discount. When you stop for 15 minutes, the machine turns itself off; `vramless down` turns it off at once. You pay for the minutes the GPU ran, plus a few cents a month to keep the model stored. `vramless status` shows whether it is running and what today has cost, and `vramless cost` breaks the cost down by coding session.

Two things can interrupt this. The GPU takes a few minutes to start, and AWS can take a Spot machine back with two minutes' notice. In both cases Vramless can send your requests to a **frontier model** until the GPU is back, so opencode keeps working. When the GPU is ready, Vramless sends a desktop notification (on macOS and Linux) saying that new requests now use it; the gateway only does this when the fallback actually answered. If AWS reclaims the GPU, the gateway says that the fallback (through Bedrock, OpenRouter or the user's API) has taken over until the replacement is ready. By default it runs on **Amazon Bedrock** in your own AWS account, on the same bill, and Bedrock never trains on the requests (D21). The default model is Amazon Ergo 1.0, and every frontier model Vramless lists works on a new AWS account without asking AWS for anything (D23). A new account's limits run out under steady use, so a new Bedrock stack also lists three **backups**, Kimi K2.5, GLM 5 and DeepSeek V3.2, which have their own limits: when the frontier model is busy, the next request goes to a backup at once (D22). For other needs Vramless can reach the frontier models through **OpenRouter** instead: `init` connects your OpenRouter account in the browser (one click on "Authorize", no key to copy), every request asks for providers that keep nothing and don't train on it, and OpenRouter bills its own prepaid credits, a second bill next to AWS. Any OpenAI-compatible API you already pay for works too. `vramless models` lists the frontier models with a score, how expensive each is, and a green circle for each one your account can call as it is, so you can pick another.

There are five modes:

- **Solo mode (the default):** one person and one GPU machine that scales between zero and one. Nothing runs while you're idle, so the idle cost is a few dollars a month at most.
- **Team mode:** the same setup shared by a team. Everyone's laptop talks to the same GPU, each person gets a key and a quota, and the GPU turns off when the whole team is idle. There's no Kubernetes and no load balancer, so the idle cost stays at the solo level. The 96 GB GPU is meant to hold several people at once, each with a long context; how many is measured in Phase 13B and stated only once it is.
- **Scale mode:** for a department or a larger team (D26). A pool of GPUs in Auto Scaling groups behind a load balancer: each person's requests go to a GPU configured for their context size, and the pool adds and removes GPUs with the traffic, down to none. The load balancer is the one part that bills while everyone is idle. Still no Kubernetes.
- **Hybrid mode:** solo, team or scale, with the hardest work sent to a frontier model. opencode's planning agent, where architecture and design happen, uses a frontier model (on Bedrock by default, or through OpenRouter or your own API; Kimi, Claude, GPT, GLM and others are one choice away), and its build agent keeps using the model on your GPU. opencode picks the model by agent, so you always see which one answers, and a conversation changes model only when you switch agents. The frontier part is billed per token, on top of the GPU's hours: hybrid buys quality, not savings.
- **Frontier only (no GPU):** the same gateway, API key, cost report and opencode setup, with no GPU at all (D25). Every request goes to one frontier model, on Bedrock by default, so nothing runs or bills while you are idle and there is no GPU quota, Spot capacity or cold start to wait for. It is billed per token and its quality and price are the frontier model's; `vramless init --gpu off` or `vramless up --gpu off` sets it up.

Vramless never uses Kubernetes. A cluster mode on an existing EKS cluster was planned and dropped on 2026-12-15 (decision D10).

**What Vramless is not.** It is not a hosted service, and it never sees your prompts or code. It is not cheaper than hosted open-model APIs such as OpenCode Go, Ollama Cloud, OpenRouter, Together or Fireworks; they win on price. Vramless is for people who want their code to stay in their own cloud account or who have AWS credits to spend. It is also for small teams that want the same thing without adopting a platform like KServe, llm-d or SkyPilot.

---

## 2. Users

| User | Situation | What they run |
|---|---|---|
| Solo developer | Laptop without a big GPU, an AWS account (often with credits), wants privacy | `vramless init` once, then `vramless up`: opencode opens on Qwen4 35B-A3B on a Spot GPU |
| Student / researcher | Has AWS credits that expire | The same, spending credits instead of paying a hosted API |
| Team | Wants a private shared model without running Kubernetes | `vramless team create`, then each member runs `vramless team join` |
| Department or large team | More people than one GPU holds, with different context needs | `vramless scale enable` on a team stack (Phase 13A) |
| Developer or team that wants a frontier model for hard work | Routine coding on their own GPU; planning and architecture on a frontier model | `vramless up --hybrid <frontier model>`: opencode's plan agent uses the frontier model, its build agent the GPU |

**North-star metric:** a new user goes from `brew install` to a working opencode session on a GPU in their own account in under 15 minutes of their own time. This excludes the AWS GPU quota request, which can take days.

---

## 3. Models and hardware (decided)

| Role | Model | Where it runs | Notes |
|---|---|---|---|
| **Default, self-hosted** | **Qwen4 35B-A3B, FP8** (`Qwen/Qwen4-35B-A3B-FP8`) | 1 GPU Spot instance, **g7e.2xlarge** (1× NVIDIA RTX PRO 6000 Blackwell, 96 GB) in **ca-central-1** | About 40 GB of weights leaves about 50 GB for the KV cache, which is plenty of context for coding agents. Needs vLLM ≥ 0.36 (nightly) or the `vllm/vllm-openai:qwen4` image, with the `qwen4` tool-call and reasoning parsers. |
| Budget option (`--budget`, Phase 9B) | Qwen4 35B-A3B, 4-bit (Unsloth's GGUF, `UD-IQ4_XS`, with the 8-bit n-gram table; Qwen publishes only BF16 and FP8) | 1× L4 24 GB Spot, the cheapest of **g6.2xlarge, g6.4xlarge, gr6.4xlarge and g6.8xlarge** with capacity (`price-capacity-optimized`), served by **Strata** (D24) | The same model on a much cheaper GPU, with 1,048,576 tokens of context, one session at a time. Every expert fits the GPU; the n-gram table is read from disk. Its speed is in `bench/results/budget-strata-iq4-gemini-2026-12-17.json`; its quality loss is measured by the evals. |
| **Frontier (fallback and hybrid)** | Amazon Ergo 1.0 (D23). The Frontier box of `vramless models` also offers Kimi K3.1, and the backups Kimi K2.5, GLM 5 and DeepSeek V3.2: only models a new account calls without a request to AWS, each with Epoch's Capabilities Index as a bar and a cost level | **Bedrock** in the same account by default (D21); **OpenRouter** as an option, asking only for providers that keep nothing and don't train; or the person's own OpenAI-compatible endpoint | The fallback uses it while the GPU is cold, being reclaimed or overloaded; hybrid mode uses it for opencode's plan agent. On 2026-12-16 a new account ran agent sessions on Kimi K3.1 for a few minutes at a time before its limit ran out (`bench/results/bedrock-agentic-2026-12-16.json`); with backups (Bedrock, us-east-1) behind it, no session waited (`bench/results/bedrock-pool-2026-12-17.json`, D22). `--fallback off` and `--hybrid off` turn each off. |
| Large models (70B and up) | Ergo, Kimi, GLM, DeepSeek and similar | Bedrock only | These need several data-centre GPUs; self-hosting them is out of scope. |
| Development | A tiny Qwen coder model on CPU | Laptop or a CPU Spot instance | Used for tests and plumbing only. |

**Why FP8 and not 4-bit by default.** On the 96 GB GPU both fit, so 4-bit would not lower the instance price, and the price per hour is what you pay. FP8 keeps quality close to the original model. 4-bit only saves money because it lets you rent a smaller GPU. vLLM keeps every weight on the GPU, so on a 24 GB GPU no 4-bit Qwen4 leaves room for context; the budget tier therefore runs a GGUF build on Strata, which reads the n-gram table from disk (D18, D24). Benchmarks measure the real difference.

**How much context fits.** Qwen4 35B-A3B keeps a KV cache in only 10 of its 40 layers (the rest are linear-attention layers with a fixed-size state), with 2 KV heads of size 256. That is about 20 KiB per token in BF16. vLLM's Qwen4 post says a 1M-token context needs about 8 GiB with an NVFP4 KV cache. An NVFP4 KV cache needs FP4 hardware, which Blackwell GPUs such as the RTX PRO 6000 have and the L4 doesn't: there the cache is 8-bit, about 10 KiB per token. The 20.5 GB N-gram table isn't on the GPU: vLLM keeps it in host RAM, and llama.cpp reads its rows from disk on demand. The estimates below must be confirmed in Phases 9 and 9B.

| Option | GPU memory | Weights on GPU | Left for KV (est.) | Context that fits (est.) |
|---|---|---|---|---|
| **Default:** FP8 on g7e.2xlarge | 96 GB | ~40 GB | ~40 GB | **Full 1M per session.** About 4–5M tokens in total with NVFP4 KV (4–5 sessions at 1M, or many shorter ones); about 2M in total with BF16 KV |
| **`--budget`:** UD-IQ4_XS on an L4, Strata | 24 GB | the whole model, 19.1 GiB; the n-gram table is read from disk | the rest, with an 8-bit KV cache | **Full 1M per session**, as fast as 262,144 (`bench/results/budget-strata-gsq-2026-12-17.json`); past Qwen4's 256K, Strata adds rope scaling |
| 4-bit on an L4 with vLLM (rejected) | 24 GB | ~21 GB (the smallest 4-bit build, measured from its files) | almost none | Too little for a coding agent: vLLM keeps every weight on the GPU |
| FP8 on g6e.12xlarge (4× L40S) | 192 GB | ~40 GB, split over 4 GPUs | ~140 GB | 1M fits many times over, **but G6e isn't offered in ca-central-1**, and it rents 4 GPUs where 1 is enough |
| FP8 on g6.12xlarge (4× L4) | 96 GB over 4 GPUs | ~40 GB | ~45 GB | 1M fits, but it costs as much as or more than g7e.2xlarge, with 4-GPU overhead |

**Is there anything smaller for FP8?** Not in ca-central-1. One person at 1M needs about 40 GB of weights, 8 GiB of KV cache and a few GB of runtime overhead, so about 50 GB in total (about 46 GB at 512k). The single GPUs offered there are 24 GB or 96 GB, with nothing in between, so g7e.2xlarge is the smallest that fits. The extra space isn't wasted, though: in team mode it lets several people share the same GPU. For one person who wants it cheaper, the option is `--budget`: the same model at 4-bit on an L4, through llama.cpp.

**Region facts, checked 2026-12-13:**
- AWS's instance-type-by-region list shows G5, G6 and G7e in ca-central-1, but **not G6e (L40S)**.
- The Bedrock console in this account (screenshot, 2026-12-13) lists **Ergo 1.0 and Claude Opus 5.5 as available in ca-central-1**. Both have a 1M-token context, with 131K max output for Ergo and 64K for Opus, and both support streaming, prompt caching, reasoning and tool use.
- **No modern model runs in-region in ca-central-1** (Bedrock model cards and this account's listing, 2026-12-13). The only in-region chat models are 2024-era Llama 3, Mistral and Mixtral models, whose context is too short for a coding agent.
- **Canada geo profiles exist** (`ca.*`) for Claude Sonnet 5.5, Claude Haiku 5.5 and Nova Lite. GetInferenceProfile shows they route only to ca-central-1 and ca-west-1 (Calgary). The fallback uses `ca.anthropic.claude-sonnet-5-5`, so fallback requests stay in Canada, though they may be processed in Calgary. US profiles (`us.*`) are never used: from ca-central-1 they also route to us-east-1, us-east-2 and us-west-2. Global is an opt-in setting, and `--fallback off` keeps every request in ca-central-1.
- Not chosen: Claude Opus 5.5 has no Canada profile, and Bedrock answers that it "is not available for this account". Ergo 1.0 is Global-only from ca-central-1. Kimi K3 and GPT-6.1 Sol have only US and Global profiles.
- The Sonnet 5.5 model card lists a 1M-token context, 128K max output, streaming, explicit prompt caching, and tool use with `tool_choice` `auto` or `none` only; adaptive thinking is on by default and can't be disabled. Bedrock serves it through Converse, Messages and InvokeModel (no OpenAI-compatible endpoint), billed through AWS Marketplace. Its price isn't in the catalog yet.
- **Sonnet 5.5's cross-region tokens-per-minute quota is 0 in this account**, so a quota increase is needed before the fallback works. Output tokens count 10x against it.

**Bedrock's frontier models from ca-central-1, checked 2026-12-15** (ListFoundationModels, ListInferenceProfiles and Service Quotas in this account):
- Every Claude model (Sonnet, Haiku and Opus 5.5) has a tokens-per-minute quota of 0 in this account, though AWS's default for Sonnet 5.5 is above 0: AWS set this account lower, and refused an increase.
- Kimi K3 and K3.1, Ergo 1.0, GLM 5.4, GPT-5.4, GPT-6 Sol and Luna, GPT-6.1 Sol and Terra and GPT-6.3 Astra have quotas above 0 with no request, at or above AWS's defaults. Grok 4.6 and 4.7, GPT-6.2 and the GPT-5.6 family are at 0.
- Routes: only Claude Sonnet and Haiku have a Canada profile. Kimi, GPT and Grok have US and Global profiles (the US profile also includes ca-central-1); Ergo and GLM only Global.
- Bedrock's pricing page lists Bedrock's Kimi K3.1 as "Kimi K3.1 Pro", the model the independent scores are for.
- The Bedrock FAQ: AWS and the model providers "will not use any inputs to or outputs from Amazon Bedrock to train" Amazon's or third-party models, and inputs and outputs "are not shared with any model providers". Some models require AWS to keep requests for a limited time for abuse detection, which isn't shared with providers either; the zero-retention mode is available for the models that allow it.

---

## 4. How it works

The diagrams have the visual version: networking, components and flow.

**Solo mode**
- **On the laptop:** one Go binary, `vramless`. It is the CLI and also the **gateway** (`vramless serve`, on `127.0.0.1:4141`). opencode talks to the gateway.
- **In AWS:** Terraform, run by the CLI, creates:
  - a VPC with three public subnets, an Internet Gateway and a free S3 gateway endpoint, with **no NAT gateway and no load balancer**;
  - an Auto Scaling group (min 0, max 1) of GPU Spot instances;
  - an S3 bucket for model weights;
  - SSM parameters for the API key and the TLS certificate fingerprint;
  - a CloudWatch log group and an AWS Budget.
- **On the GPU instance:** `vramless-agent`, a second small Go binary, runs next to the model server in Docker: vLLM, or Strata for the budget tier (D24). The agent:
  - terminates TLS on port 443 and proxies to the model server;
  - watches for the Spot interruption notice;
  - sets the Auto Scaling group back to 0 after 15 idle minutes, so the GPU turns off even if the laptop is asleep.
- **Security group:** only the user's current public IP can reach port 443.
- **Fallback:** the gateway calls the stack's frontier provider directly: Bedrock with the user's AWS credentials (the default), OpenRouter with the key `init` stored in SSM, or the person's own API with its key in SSM.

**Team mode (shared GPU, no Kubernetes)**
- The solo stack, plus a DynamoDB table for keys, quotas and usage. The Terraform state is in S3 for every stack (D27), so any member's computer can run `up` and `down`.
- Every member runs the local gateway on their laptop. Any member can wake the GPU, and each member's own IP is added to the security group (or the team's office or VPN range is allowed instead).
- The agent on the GPU checks each key, enforces quotas and a per-person concurrency limit, and records usage per person. `vramless team usage` splits the GPU cost by each person's share of tokens.
- Members get a narrow IAM role: they can wake and sleep the GPU, manage their own IP rule and read their own usage, and nothing else.

**Scale mode (a pool behind a load balancer)**
- The team stack (above), plus an Application Load Balancer and one Auto Scaling group per context class (for example 256k, 512k and 1M tokens), each with its own target group. The gateway sets the class in a header, the load balancer routes on it with stickiness per session, and each agent publishes its KV-cache use so the class's group scales out and, gracefully, in. The stack's self-signed certificate is imported into the load balancer, so the laptop still pins its fingerprint. A class with no instance is woken by the gateway, with the fallback answering meanwhile. Built in Phase 13A.

**Hybrid mode (solo or team, plus a frontier model)**
- The same stack and gateway. The gateway serves a second model, the frontier model, such as `vramless/kimi-k3.1`, which goes straight to the frontier provider: it never wakes the GPU, waits for it or counts towards its idle timer.
- `vramless up` starts opencode with its plan agent on the frontier model and its build agent (the default) on the GPU's model. The user switches agents as usual in opencode, and can pick either model by hand.
- Usage rows and `vramless cost` keep hybrid requests apart from fallback ones, so the frontier bill for each is visible.

**One request (flow view)**
1. The gateway checks the API key and limits.
2. A request for the hybrid model goes to the frontier provider. For the GPU's model, it looks at the backend state: READY, COLD, WARMING or DRAINING.
3. If the GPU is ready, it forwards the request. If not, it wakes the GPU and applies the cold policy (fallback, wait or error).
4. It streams the answer back and records usage and cost.
5. A failed request is retried on another backend only if no token has been sent yet.

---

## 5. Key decisions

| # | Decision | Why | Rejected |
|---|---|---|---|
| D1 | Solo mode is the default and is built first | The idle cost is a few dollars a month, and most users are individuals | EKS for everyone (about $73/month idle) |
| D2 | Teams share the solo Auto Scaling group (team mode) | No control-plane or load-balancer cost for as many people as one GPU holds (measured in Phase 13B) | Kubernetes (D10) |
| D3 | In solo mode the gateway runs **on the laptop** | Zero cloud cost while idle and no always-on endpoint to secure | Lambda function URL (streaming and cold starts), t4g.nano (always-on cost) |
| D4 | The GPU is reached on its public IP. The security group allows only the user's /32, TLS uses a self-signed cert with a pinned fingerprint, and requests carry a bearer key | No NAT, ALB or Elastic IP cost, and strong enough for one user | SSM port forwarding (a possible later `--private` option), Tailscale |
| D5 | An Auto Scaling group 0..1 instead of calling RunInstances | Spot replacement, multiple AZs, multiple instance types and capacity rebalancing come built in | Managing instances directly |
| D6 | Weights are mirrored to the user's S3 bucket and loaded with vLLM's Run:ai Model Streamer | Faster cold starts, no Hugging Face dependency after the first pull, and traffic stays inside AWS | EBS snapshots, EFS |
| D7 | The same gateway binary serves every mode | One codebase; team and hybrid mode are config, not forks | A separate team server |
| D8 | Bedrock is the fallback: Claude Sonnet 5.5 through the Canada geo inference profile (2026-12-13; its model choice superseded by D19) | The data stays in the user's AWS account and in Canada, and the bill stays in one place. No modern model runs in-region in ca-central-1; Sonnet 5.5 is the strongest model with a Canada-only route, with a 1M context and explicit prompt caching. Not measured here yet: the Phase 16 evals do that | Claude Opus 5.5 (no Canada profile; not available to this account), Kimi K3 and GPT-6.1 Sol (US and Global profiles only), Ergo 1 (Global only), Claude Haiku 5.5 and Nova Lite (Canada profiles, but smaller models), the in-region 2024 models (context too short), third-party APIs (break the privacy promise) |
| D9 | Terraform for every mode, driven by the CLI | Standard and reviewable | CloudFormation/CDK, Pulumi, Helm |
| D10 | No Kubernetes in any mode (2026-12-15) | The people Vramless is for code alone or in small teams, which one GPU on an Auto Scaling group serves; a cluster adds a platform to run and is far from that user | Cluster mode on an existing EKS cluster (Helm chart, KEDA, Karpenter, Argo CD canaries), as first planned |
| D11 | Usage is stored in SQLite (solo) or DynamoDB (team) | Nothing always-on | Postgres, Redis |
| D12 | Numbers are published only from committed result files. A third-party score counts only from an independent source whose terms allow reusing it, recorded in such a file with its source, version and date (2026-12-15). The coding score is Epoch AI's MirrorCode (its data is CC BY 4.0, credited where shown); the Artificial Analysis Intelligence Index stays as a second, general score; Vramless's own evals (Phase 16) add a third, through the gateway, for the GPU models too (2026-12-16) | Credibility; one scale keeps models comparable | Estimates, vendor numbers (each vendor picks its own benchmarks); LMArena (its terms forbid reproducing it), SWE-bench ("all rights reserved"), Aider's leaderboard (no longer updated), Terminal-Bench and the OpenHands Index (no licence for their results) |
| D13 | Licence is Apache-2.0 | Permissive, with a patent grant | MIT, AGPL |
| D14 | ca-central-1, Qwen4 35B-A3B FP8 on g7e.2xlarge, full 1M context with an NVFP4 KV cache | It is the user's region; one 96 GB GPU holds the weights and 1M-token sessions | g6e.xlarge (not in the region, and 48 GB leaves no room for long context), g6e.12xlarge (not in the region, 4× the GPUs) |
| D15 | g7e.2xlarge is the smallest instance for FP8 in ca-central-1 | The only single GPUs offered there are 24 GB (L4, A10G) and 96 GB (RTX PRO 6000). FP8 needs about 50 GB for a 1M session. The 4× L4 g6.12xlarge would fit, but costs more ($5.11/h on-demand, Spot at the same price today) than g7e.2xlarge ($5.08/h on-demand, $2.02/h Spot) | g6.12xlarge, g5.12xlarge |
| D16 | Four everyday commands (`init`, `up`, `down`, `status`), guided step-by-step prompts that each have a flag, and `up` passing the API key to opencode | New users shouldn't need to read docs or set variables, and `down` alone never deletes anything | A command per action (`wake`, `sleep`, `code`, `doctor`, `opencode configure`), a full-screen terminal UI, exporting the key by hand, keeping the key in a file |
| D17 | The third mode is hybrid: opencode's plan agent uses a frontier model on Bedrock (Kimi K3.1 by default since D19), its build agent the GPU (2026-12-15) | The hardest work (architecture, design) gets a frontier model, the rest stays on the user's GPU. opencode chooses by agent, so nothing is guessed, the user sees which model answers, and a conversation changes model (and loses its prompt cache) only when the user switches agents | A classifier in the gateway that guesses which requests are hard (a wrong guess costs money or quality, and switching models mid-conversation loses both prompt caches); moving a session to Bedrock when the GPU's model struggles (needs signals not measured yet) |
| D18 | The budget tier is Qwen4 at 4-bit on an L4, served by llama.cpp (2026-12-15) | vLLM keeps every weight on the GPU, which leaves an L4 no context with any 4-bit Qwen4. llama.cpp keeps the experts that don't fit in RAM, computes them on the CPU and reads the n-gram table from disk, so the same model runs with a long context on a much cheaper GPU. It is the ggml-org project (MIT) with official images and Qwen4 support. Spot L4s can be scarce in ca-central-1, so it may also run on a T4 (g4dn, 16 GB), the other small GPU there. On 2026-12-15 no L4 or T4 Spot instance could be launched there at all (every one scored 1 of 10 for Spot placement, while g7e.4xlarge scored 9), so the budget tier waits for Spot capacity before it is measured. If its measured speed is good enough, solo mode's default moves to it, and the g7e with vLLM stays for team mode, where many requests at once matter | 4-bit builds on an L4 with vLLM (no room for context); Qwen3.8-27B at 4-bit with vLLM (an older, dense and slower model); Strata (built on llama.cpp and tuned for this, but three months old and run by one person: a benchmark candidate, not the engine); a bigger GPU in another region (leaves Canada); 4× L4 (costs more than the g7e). Its engine, build and instance types are superseded by D24 |
| D19 | The frontier models are Bedrock's, with Kimi K3.1 as the default for the fallback and hybrid mode; the promise is that Bedrock never trains on the requests or shares them with the model's maker, rather than that they stay in Canada (2026-12-15) | AWS set this account's quota for every Claude model to 0 and refused an increase, so new users would likely hit the same wall. Kimi K3.1 is open-weight, leads the independent coding scores among the models reachable from ca-central-1 without a quota request (Phase 10 commits them), and has a usable quota in a new account, so the GPU quota is the only request a new user makes. Only Claude has a Canada route from ca-central-1, so "stays in Canada" would mean a model most accounts can't use. The other Bedrock models are one choice away in the Frontier box, each with one coding score on the same scale and its price per 1M tokens; `routing: country` keeps Canada-only routing for those who need it | Sonnet 5.5 as the default (a quota AWS refuses); keeping "stays in Canada" as the promise; the person's own OpenAI-compatible API in Phase 10 (left to a later phase for contributors, Phase 18); vendor-reported benchmarks (each vendor picks its own). Its provider choice was superseded by D20, then restored by D21 |
| D20 | The frontier models are reached through **OpenRouter** by default; Bedrock stays an option, and so does the person's own OpenAI-compatible endpoint. The default model is chosen again in Phase 10A from the coding scores and OpenRouter's prices (2026-12-16) | On 2026-12-16 this account (new, no support case) called the Bedrock frontier models with tiny requests: every OpenAI model and GLM 5.4 answered AccessDenied, the Claude and Grok quotas are 0, and Kimi K3.1, Kimi K3 and Amazon's own Ergo were throttled together after a few calls, then answered 2 of 60 calls at one every 3 s (`bench/results/bedrock-new-account-2026-12-16.json`). The limit is the account's, so fewer models wouldn't help, and only a support case lifts it. A fallback that fails is worse than none. OpenRouter needs no approval: `init` connects the account in the browser (OAuth with PKCE, the key comes back to the laptop and goes to SSM), one key reaches Kimi, GLM, Claude and GPT, and each request can require providers that keep nothing (`zdr`) and don't collect data, failing rather than going elsewhere. The cost is a second bill (OpenRouter's prepaid credits, with a fee on each purchase), a third party that sees the prompts in transit (it logs none by default), new accounts' per-model limits for their first days, and no `routing: country` | Bedrock as the default (a new account's limits); fewer Bedrock models (the throttling is account-wide); Fireworks on AWS Marketplace (an enterprise contract, not pay per token); OpenCode Zen (its terms forbid letting another tool use the key without OpenCode's written approval); Hugging Face Inference Providers (open models only, no zero-retention guarantee, routed by OpenRouter anyway); Vercel AI Gateway (zero retention needs a paid plan); Cloudflare AI Gateway (no Kimi or GLM, always logs); Vramless reselling tokens (it would hold the person's money and data) (Its default provider is superseded by D21.) |
| D21 | **Bedrock** is the default frontier provider again, with Kimi K3.1 as the default model; OpenRouter and the person's own OpenAI-compatible API stay options in `init` (2026-12-16) | Replayed coding-agent sessions on the same new account (`bench/results/bedrock-agentic-2026-12-16.json`) tell a different story from D20's burst of tiny calls: Kimi K3.1 fixed the bug in every session it finished (10 of 10), and the first six sessions in a row lost at most 10 s each to throttling. Steady use then wears the limit down (four of the next six gave up after 120 s of backoff), and it comes back after a few minutes without calls. That is enough for the fallback's job, covering one developer's cold start, without a second account, a second bill or a third party seeing the prompts; heavier use (a team, or hybrid mode all day) needs raised Bedrock limits, OpenRouter or the person's own API. Kimi K3.1's two profiles and Kimi K3 share one limit, so switching between them adds nothing; Amazon Nova 2 Lite has its own and was never throttled, but often stopped before making the fix. A smaller `max_tokens` didn't help | OpenRouter as the default (D20: a second bill and a third party for every user, when Bedrock covers the common case); a pool that moves a throttled request to another model (it never waits, but the work landed on a weaker model; D22 takes it up with stronger backups); Claude Sonnet 4.6, Haiku 4.5 and Opus 4.6 on Bedrock (their quotas are above 0, but each account must first fill in Anthropic's use case form). Its default model is superseded by D23 |
| D22 | A Bedrock stack's fallback has **backups**: when Kimi K3.1 refuses a request, the gateway sends it to the next frontier model at once, Kimi K2.5 then GLM 5, called on demand in us-east-1; it waits only once all of them refuse, and at most 30 s, then the request waits for the GPU (2026-12-17) | Kimi K3.1's limit is what runs out on a new account (D21), and its own profiles and Kimi K3 share it. No model stronger than Nova 2 Lite is reachable from ca-central-1 through a Canada or global profile without a refusal, a quota of 0 or Anthropic's form, but in us-east-1 many models are called on demand with quotas of their own: eight of them each fixed the bug in two agent sessions without a single 429, and a pool of Kimi K3.1 and three of them finished 6 sessions of 6, three at a time, without waiting, right after Kimi K3.1 alone had left 3 of 6 to give up (`bench/results/bedrock-pool-2026-12-17.json`). Kimi K2.5 and GLM 5 are the two with a published coding score (Epoch AI's SWE-bench Verified, in the same file). A short wait suits an agent; a long one only delays the GPU's answer, so the pool waits at most 30 s and overflow doesn't wait at all. Their requests are processed in us-east-1 only, still in the person's AWS account under Bedrock's terms; `up` says so, and `routing: country` leaves them out | Longer retries alone (a throttled Kimi K3.1 often needed one to two minutes, longer than an agent should wait); Nova 2 Lite as the backup (D21: it often stopped before making the fix); calling every model in us-east-1 (only backups are, by their catalog entry); Claude 4.x (Anthropic's form for each account). Both backups reach end of life on Bedrock on 2027-04-25: the catalog must name others before then. D23 adds DeepSeek V3.2 as a third backup and makes Ergo the default |
| D23 | The catalog lists only frontier models a new account calls on Bedrock **out of the box**, without a quota request, a form or a sales contact: **Amazon Ergo 1.0 is the default**, through its US profile called in us-east-1; Kimi K3.1 is a choice; Kimi K2.5, GLM 5 and DeepSeek V3.2 are the backups, in that order. `vramless models` marks each model green when the account can call it as it is and red otherwise, and its bar is Epoch AI's Capabilities Index (2026-12-17) | A list that offers models a person must first ask AWS for doesn't work out of the box, and on this account every Claude, GPT, Grok and newer GLM model was refused or had a quota of 0 (`bench/results/bedrock-out-of-box-2026-12-17.json`). Of the rest, Ergo is close to Kimi K3.1 on Epoch's Capabilities Index (`bench/results/frontier-capability-2026-12-17.json`) at a lower price per token (the catalog's prices). Its global profile was throttled together with Kimi K3.1, but through its US profile it fixed the bug in 4 of 4 agent sessions with no throttled call while Kimi K3.1 was throttled (same file). The backups are ranked by the same index. MirrorCode, the previous bar, scores only Kimi K3.1 of the five, so a general index that scores all five becomes the bar, marked as general, and MirrorCode stays as a number. Ergo's requests are processed in US Regions; none of the five has a Canada route, so `routing: country` from Canada turns frontier models off | Kimi K3.1 as the default (dearer, and its limit is the one that runs out, D21); Ergo's global profile (throttled with Kimi K3.1); keeping the models that need a request, marked red (the list should be what works); Kimi K3 (it shares Kimi K3.1's limit and scores below it); MirrorCode as the bar (one score of five) |
| D24 | The budget tier runs **Strata** with Unsloth's **UD-IQ4_XS** build and the **Q8_0 n-gram table** at 1,048,576 tokens, on the cheapest of four L4 types with Spot capacity (g6.2xlarge, g6.4xlarge, gr6.4xlarge, g6.8xlarge; `price-capacity-optimized`). The T4 is dropped (2026-12-17) | D18 let Strata in only with a benchmark on the same instance showing it faster. On one gr6.4xlarge at 1,048,576 tokens, with a prompt of about 16k tokens and an answer of 512: llama.cpp with UD-Q4_K_XL read the prompt at 258.7 tokens/s and answered at 21.7 (`bench/results/budget-context-1m-2026-12-17.json`); Strata with UD-IQ4_XS, the 4-bit table and MTP drafting, at 3,147.2 and 102.0 (`bench/results/budget-strata-2026-12-17.json`); Strata with ISTA-DASLab's GSQ-RCO IQ3_XXS (3.25 bits a weight), at 3,077.4 and 109.8 (`bench/results/budget-strata-gsq-2026-12-17.json`); Strata with UD-IQ4_XS, the Q8_0 table, DFlash2 drafting and the catalog's engine settings, at 3,168.5 and 102.6 (`bench/results/budget-strata-iq4-gemini-2026-12-17.json`). The builds differ from llama.cpp's, so the engine and the smaller build share the gain: with them the whole model fits the L4, where llama.cpp computed the experts left in RAM on the CPU. The last is the default: about 7% slower to answer than IQ3_XXS, but more bits a weight and an 8-bit n-gram table, which cost no speed against the 4-bit one. GSQ-RCO IQ3_XXS answered as fast at 262,144 tokens as at 1M, so the context is 1M, as on the g7e; past Qwen4's 256K, Strata adds rope scaling it calls experimental, and the maintainer judged 1M safe with Qwen4. Nothing waits on RAM or the CPU, so the four L4 types differ only in price; the T4 has 16 GB, too little for the model. Strata needs a key, which the instance makes for each boot. Its quality is not measured by Vramless yet: the budget model stays a candidate until `evals/results` has it, and whether solo mode's default moves to it is still D18's open decision | llama.cpp with UD-Q4_K_XL (slower on the same instance, above); GSQ-RCO IQ3_XXS (faster to answer, fewer bits); the 4-bit n-gram table (as fast, less exact); 262,144 by default (as fast, so it would give up context for nothing); Strata's own `.strata` builds (not measured yet); keeping the T4 (too small for the model on Strata) |
| D25 | The fourth mode is **frontier only**: `gpu: off` in a stack's config, set by `init --gpu off`, `up --gpu off` or the tier question's last answer (2026-12-17) | Some people want the gateway, the key, the cost report and the opencode setup without a GPU: no quota request, no Spot capacity to wait for, nothing that bills while idle. The stack's `fallback` names the frontier model that answers every request, so catalog models, backups (D22), OpenRouter and the person's own API all work as they do today, and the gateway serves it as `vramless/<name>`, like a hybrid model. `up` creates only the API key in SSM and the gateway's user service: no Auto Scaling group, launch template, bucket, network or Terraform. The router never wakes anything. `hybrid` must be `off` (the whole stack is that already) and `fallback` can't be, and `up` refuses a GPU that is still running rather than leave it billing | A `frontier` value of `mode` (mode is solo or team: who shares the stack, a different question); a gateway with no stack at all (the key, the cost database and the services all belong to one); `--fallback`-only with a GPU kept ready (it bills while idle, or waits for the GPU) |
| D26 | The fifth mode is **scale**: an Auto Scaling group per context class behind one Application Load Balancer (2026-12-17) | One 96 GB GPU holds a team, but a department needs several, and people with different context sizes shouldn't share a GPU configured for the other's. A load balancer can route on a request header, so the gateway sets the person's context class and the balancer sends the request to that class's group, with stickiness per session for the prefix cache. Each agent publishes KV-cache use and queue depth to CloudWatch, which scale a class out and, after a cool-down and a drain, in. The balancer is the one always-on cost, so it exists only in scale mode, and the idle cost of team and solo stays where it is. The stack's self-signed certificate is imported into the balancer, so the laptop's pinned fingerprint still works. It adds no cluster: the same agent, gateway and Terraform module, with `scale = true` | Kubernetes with KEDA and a cluster autoscaler (D10: a platform to run); routing in the laptop's gateway to instance IPs (no stickiness or draining of its own, and every laptop must see every instance); one group of identical GPUs sized for the longest context (wastes the pool on short sessions) |
| D27 | A GPU stack's **Terraform state is an object in the account's state bucket**, not a file on one computer (2026-12-19) | A person with a MacBook and a Windows PC, in one AWS account, expects the stack they set up on one to be the stack on the other. With the state in a local file it wasn't: the second computer tried to create the stack again and failed halfway, leaving a second network behind. The state goes in a bucket the CLI makes itself (Terraform can't make the bucket that holds its own state, and the state has to outlive the stacks), versioned so a bad state can be put back, and locked with the S3 backend's own lock file, so there is no DynamoDB table to pay for or forget. The variables last applied go next to it, so `down` works from any computer. A state from before this moves on the next `up` or `down`, and is never merged with one already in S3. | Remote state in Terraform Cloud or another backend (an account and a bill for a tool that is meant to run in the person's own AWS account); the state in the weights bucket (Terraform manages that bucket, and `--purge` deletes it); a DynamoDB lock table (the S3 backend's lock file needs none); copying the state between computers by hand (what failed). |

---

## 6. Security and privacy

- The GPU's model runs in your own AWS account; its prompts and code go nowhere else.
- **The frontier model (fallback and hybrid), through OpenRouter (an option; Bedrock is the default):** every request asks only for providers that keep nothing (`zdr: true`) and don't collect data (`data_collection: deny`); when none serves the model, the request fails instead of going elsewhere. OpenRouter itself logs no prompts by default and doesn't train on them. Some providers keep requests only for abuse detection ("safety retention"): they stay eligible unless the OpenRouter account is set to "ZDR only", a setting the API can't read or change, so `init` links to it and says what it means. Vramless sends no app-attribution headers, so it never appears in OpenRouter's public rankings. The providers OpenRouter picks are mostly in the US; there's no `routing: country`.
- **Through Bedrock (the default):** requests stay in your AWS account. Bedrock never uses them to train a model and never shares them with the model's maker (Bedrock FAQ). Some models need AWS to keep requests for a limited time for abuse detection, still not shared; `init` shows the region's Bedrock retention mode and offers zero retention where the model allows it. `init` and `up` name the regions a route may process requests in. Ergo, the default, is called through its US profile from us-east-1, which processes requests in us-east-1, us-east-2, us-west-1 and us-west-2; from ca-central-1, Kimi K3.1's US profile covers ca-central-1, us-east-1, us-east-2 and us-west-2. None of the listed models has a Canada profile, so `routing: country` from Canada turns frontier models off (D23). The backups Kimi K2.5, GLM 5 and DeepSeek V3.2 (D22) are called on demand in us-east-1, so their requests are processed there only; `up` says so, and `backups: []` turns them off.
- `--fallback off` and `--hybrid off` keep every request on the GPU in your account.
- Vramless sends no telemetry anywhere. Metrics stay on the laptop (solo) or in your AWS account (team).
- There is no SSH and no open port except 443, which only your /32 can reach. IMDSv2 is required.
- The API key is stored in SSM as a SecureString. opencode's config reads it from an environment variable and never stores it. The OpenRouter key is in SSM too, read by the gateway and never written to a file, a log or opencode's config; it can carry a spending cap, and the person can revoke it in OpenRouter.
- IAM roles are scoped to resources tagged `vramless:stack=<stack>`.
- `vramless down --remove` deletes everything it created except the weights bucket, and `--purge` deletes that too. `vramless down` alone only turns the GPU off.

---

## 7. Cost model

| Item | When billed | Notes |
|---|---|---|
| GPU Spot instance | Only while running | Spot price × minutes, measured per session |
| Public IPv4 | Only while the instance runs | Billed hourly |
| EBS root volume | Only while the instance runs | Deleted with the instance |
| S3 weights | Always | About 40 GB per FP8 model |
| SSM, CloudWatch Logs, Budgets | Always | Cents |
| Frontier model (fallback and hybrid) | Per token | Only when the fallback answers or hybrid mode is on; the plan agent's requests carry long context, so its share of tokens can be well above its share of requests. Through OpenRouter it is a second bill: prepaid credits bought from OpenRouter, with a fee on each purchase; `status` and `cost` show the month's spend next to the GPU's. Through Bedrock it is on the AWS bill |

Every money cap in PLAN.md is a stop-and-check limit. No dollar figure appears in the docs until it has been measured.

---

## 8. Risks

| Risk | Mitigation |
|---|---|
| GPU Spot quota is denied or slow | Request it before coding starts. All work up to the GPU PR runs without a GPU. Also ask for on-demand G quota. |
| Little Spot capacity for g7e in ca-central-1 | Allow several instance sizes, use all AZs, fall back to Bedrock, and document an alternative region |
| Cold starts are too long for interactive use | Fallback while the GPU warms up, a pre-baked AMI, weights streamed from S3, and `vramless up` starting the GPU before the first request |
| Qwen4 needs a nightly vLLM | Pin the image digest and record it in the catalog |
| Strata is young, changes daily and is run by one person (D24) | Pin the image digest; the tool-call conformance checks gate the budget model like any other; llama.cpp stays a supported engine (`engine: llamacpp`) to fall back on |
| opencode's config schema changes | Detect the opencode version, merge instead of overwriting, and keep a backup |
| Tool-call parsing differs between models | The parser is pinned per catalog entry, and a conformance suite gates promotion |
| A frontier model's requests can be processed outside Canada | `init` and `up` say where; Bedrock with `routing: country` for the models with a Canada profile; `--fallback off` and `--hybrid off` |
| The frontier provider refuses requests: a new account's limits (Bedrock's, or OpenRouter's first days), or OpenRouter credits run out | The router waits for the GPU instead of passing a 402 or 429 to opencode, and `status` says which (Phase 10A) |
| A third party (OpenRouter) sees the frontier model's prompts in transit | Zero retention and no data collection required on every request; Bedrock as the in-account option; `--fallback off` |
| Fallback model answers differently | Show `X-Vramless-Backend` on responses; the fallback is opt-out |
| Hybrid's frontier bill grows with planning work | `status` and `cost` show its tokens and $ apart from the fallback, the OpenRouter key's spending cap (or the AWS Budget for Bedrock), and `--hybrid off` |
| Forgotten resources keep billing | Idle timer, `max_uptime`, Budget alerts, `make cloud-leaks` |

---

## 9. Glossary

- **VRAM:** memory on the GPU. It decides which models fit.
- **Spot instance:** spare EC2 capacity sold at a discount, which AWS can reclaim with a 2-minute warning.
- **Scale to zero:** no GPU running, and no GPU cost, while nobody is using it.
- **Cold start:** the time from "no GPU" to the first token.
- **TTFT / ITL:** time to first token, and inter-token latency.
- **KV cache / prefix cache:** GPU memory that vLLM uses to avoid recomputing text it has already seen.
- **llama.cpp:** a model server that can split a model between the GPU, RAM and disk, so a model larger than the GPU still runs, more slowly. **GGUF** is its file format.
- **Strata:** a model server built on parts of llama.cpp and tuned for mixture-of-experts models on one small GPU; the budget tier's engine (D24).
- **Quantization (FP8, 4-bit):** storing weights with fewer bits so that a model fits on a smaller GPU, sometimes at a cost in quality.
- **Hybrid mode:** the GPU's model for most work, a frontier model for opencode's plan agent.
- **Frontier model:** a large hosted model, reached on Bedrock (default), through OpenRouter or through the person's own API, and used by the fallback and hybrid mode; `vramless models` lists them in its Frontier box.
- **OpenRouter:** a service that reaches many model providers through one OpenAI-compatible API and one prepaid account.
- **Zero data retention (ZDR):** a provider keeps neither the request nor the answer once it has answered.
- **opencode agents:** opencode's modes of work, such as `build` (the default, edits code) and `plan` (thinks and designs without editing). Each can use its own model.

---

## 10. Sources (checked 2026-12-13)

- EC2 instance types by region: https://docs.aws.amazon.com/ec2/latest/instancetypes/ec2-instance-regions.html
- G7e instance sizes: https://aws.amazon.com/ec2/instance-types/g7e/
- Qwen4 35B-A3B vLLM recipe: https://recipes.vllm.ai/Qwen/Qwen4-35B-A3B
- Qwen4 35B-A3B architecture and KV cache size: https://vllm.ai/blog/2026-12-04-qwen4-35b-a3b
- Amazon Ergo on Bedrock: https://aws.amazon.com/about-aws/whats-new/2026/11/amazon-ergo-open-weight-foundation-model-amazon-bedrock/
- Bedrock model cards: [Claude Sonnet 5.5](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-anthropic-claude-sonnet-5-5.html), [Claude Opus 5.5](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-anthropic-claude-opus-5-5.html), [Kimi K3](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-moonshot-ai-kimi-k3.html), [GPT-6.1 Sol](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-openai-gpt-6-1-sol.html), [Ergo 1.0](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-amazon-ergo-1-0.html)
- Bedrock open-weight models and OpenAI-compatible endpoints: https://aws.amazon.com/about-aws/whats-new/2026/02/amazon-bedrock-adds-support-six-open-weights-models
- vLLM Run:ai Model Streamer: https://docs.vllm.ai/en/stable/models/extensions/runai_model_streamer/
- opencode providers: https://opencode.ai/docs/providers
- OpenRouter (checked 2026-12-16): [connect flow, OAuth with PKCE](https://openrouter.ai/docs/use-cases/oauth-pkce), [zero data retention](https://openrouter.ai/docs/features/zdr), [provider routing](https://openrouter.ai/docs/features/provider-routing), [limits and key info](https://openrouter.ai/docs/api-reference/limits), [errors](https://openrouter.ai/docs/api-reference/errors), [app attribution](https://openrouter.ai/docs/app-attribution), [FAQ: credits, fees, logging](https://openrouter.ai/docs/faq)
- Epoch AI benchmark data, CC BY 4.0 (checked 2026-12-16): https://epoch.ai/benchmarks/use-this-data
- Alternatives checked 2026-12-16 (D20): [Fireworks on AWS Marketplace](https://aws.amazon.com/marketplace/pp/prodview-xjyibdnkmirz6), [OpenCode Zen terms](https://opencode.ai/legal/terms-of-service), [Hugging Face Inference Providers](https://huggingface.co/docs/inference-providers/index), [Vercel AI Gateway zero retention](https://vercel.com/docs/ai-gateway/security-and-compliance/zdr), [Cloudflare AI Gateway Unified Billing](https://developers.cloudflare.com/ai-gateway/features/unified-billing/index.md), [Arena terms](https://help.arena.ai/articles/5629909088-terms-of-use)
