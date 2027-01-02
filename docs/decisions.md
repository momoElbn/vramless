# Decisions

> Part of the [Vramless documentation](../README.md#documentation).

Why Vramless is built the way it is: each decision, the reason, and what was turned down. The numbers never change, so code, pull requests and [PLAN.md](../PLAN.md) can cite them (`D21`). A decision that no longer holds stays here and says what replaced it. [VRAMLESS.md](../VRAMLESS.md) is the short version of what holds today.

**To add one:** take the next number, add it to the list and at the end, and note it on any decision it changes.

- [D1: Solo mode first, and the default](#d1-solo-mode-first-and-the-default)
- [D2: A team shares the solo stack's one GPU](#d2-a-team-shares-the-solo-stacks-one-gpu) · *Details in D31.*
- [D3: The gateway runs on the laptop](#d3-the-gateway-runs-on-the-laptop)
- [D4: The GPU has a public address only its user can reach](#d4-the-gpu-has-a-public-address-only-its-user-can-reach)
- [D5: An Auto Scaling group of 0 to 1, not RunInstances](#d5-an-auto-scaling-group-of-0-to-1-not-runinstances)
- [D6: Weights live in the user's S3 bucket](#d6-weights-live-in-the-users-s3-bucket)
- [D7: One gateway binary for every mode](#d7-one-gateway-binary-for-every-mode)
- [D8: Bedrock's Claude Sonnet 5.5 as the fallback](#d8-bedrocks-claude-sonnet-55-as-the-fallback) · *The model was replaced in D19, then D23.*
- [D9: Terraform for every mode, driven by the CLI](#d9-terraform-for-every-mode-driven-by-the-cli)
- [D10: No Kubernetes, in any mode](#d10-no-kubernetes-in-any-mode)
- [D11: Usage in SQLite, or DynamoDB for a team](#d11-usage-in-sqlite-or-dynamodb-for-a-team)
- [D12: Published numbers come only from committed result files](#d12-published-numbers-come-only-from-committed-result-files) · *The scores shown changed in D34.*
- [D13: Apache-2.0](#d13-apache-20)
- [D14: ca-central-1 and Qwen4 35B-A3B FP8 on a g7e.2xlarge by default](#d14-ca-central-1-and-qwen4-35b-a3b-fp8-on-a-g7e2xlarge-by-default) · *Regions were added in D35.*
- [D15: g7e.2xlarge is the smallest instance for FP8](#d15-g7e2xlarge-is-the-smallest-instance-for-fp8)
- [D16: Four everyday commands and guided prompts](#d16-four-everyday-commands-and-guided-prompts)
- [D17: Hybrid mode: a frontier model plans, the GPU builds](#d17-hybrid-mode-a-frontier-model-plans-the-gpu-builds) · *The default model is now D23's.*
- [D18: The budget tier on llama.cpp](#d18-the-budget-tier-on-llamacpp) · *Engine, build and instance types replaced by D24, D28 and D29.*
- [D19: Bedrock's frontier models, with Kimi K3.1 as the default](#d19-bedrocks-frontier-models-with-kimi-k31-as-the-default) · *The default model was replaced in D23.*
- [D20: OpenRouter as the default provider](#d20-openrouter-as-the-default-provider) · *Replaced by D21: OpenRouter is an option.*
- [D21: Bedrock is the default provider again](#d21-bedrock-is-the-default-provider-again) · *Its default model was replaced in D23.*
- [D22: Backups answer when the frontier model refuses](#d22-backups-answer-when-the-frontier-model-refuses) · *The backups themselves changed in D33 and D36.*
- [D23: Amazon Ergo 1.0 by default, and models that work on a new account](#d23-amazon-ergo-10-by-default-and-models-that-work-on-a-new-account) · *Relaxed by D33; the backups changed in D36, the scores in D34.*
- [D24: The budget tier on Strata, at 1M tokens](#d24-the-budget-tier-on-strata-at-1m-tokens) · *Instance types replaced by D28 and D29.*
- [D25: Frontier only: a mode with no GPU](#d25-frontier-only-a-mode-with-no-gpu)
- [D26: Scale mode: a pool of GPUs behind a load balancer](#d26-scale-mode-a-pool-of-gpus-behind-a-load-balancer) · *Planned for after v1.0 (D65).*
- [D27: The Terraform state lives in S3](#d27-the-terraform-state-lives-in-s3)
- [D28: The budget tier's instance types, and CUDA 13](#d28-the-budget-tiers-instance-types-and-cuda-13) · *The g7.4xlarge moved to the Premium tier in D29.*
- [D29: Tiers named Budget, Premium and Team](#d29-tiers-named-budget-premium-and-team)
- [D30: The catalog is tier, then model, then context](#d30-the-catalog-is-tier-then-model-then-context)
- [D31: Team mode has no admins, no IAM and no approvals](#d31-team-mode-has-no-admins-no-iam-and-no-approvals)
- [D32: Muse Glimmer 1.5 on the Premium tier](#d32-muse-glimmer-15-on-the-premium-tier)
- [D33: Models that need a request to AWS, marked red](#d33-models-that-need-a-request-to-aws-marked-red)
- [D34: One coding score for every model](#d34-one-coding-score-for-every-model)
- [D35: Four regions, and the person chooses](#d35-four-regions-and-the-person-chooses)
- [D36: Models AWS retires are removed before their end of life](#d36-models-aws-retires-are-removed-before-their-end-of-life)
- [D37: Muse Glimmer 1.5 on the Team tier, and at 512K on Premium](#d37-muse-glimmer-15-on-the-team-tier-and-at-512k-on-premium)
- [D38: Muse Glimmer 1.5 on the Budget tier, on Strata](#d38-muse-glimmer-15-on-the-budget-tier-on-strata)
- [D39: Muse Glimmer 1.5 guesses less when a team is busy](#d39-muse-glimmer-15-guesses-less-when-a-team-is-busy)
- [D40: Windows notifications through PowerShell](#d40-windows-notifications-through-powershell)
- [D41: The desktop app is a window on a local server](#d41-the-desktop-app-is-a-window-on-a-local-server)
- [D42: A task works in its own copy, and the app uses the person's own tools](#d42-a-task-works-in-its-own-copy-and-the-app-uses-the-persons-own-tools)
- [D43: The window on macOS and Linux is a program next to the CLI](#d43-the-window-on-macos-and-linux-is-a-program-next-to-the-cli)
- [D44: The desktop app is the main way to use Vramless](#d44-the-desktop-app-is-the-main-way-to-use-vramless)
- [D45: The app installs opencode and gh itself](#d45-the-app-installs-opencode-and-gh-itself)
- [D46: Signing in to AWS from the app](#d46-signing-in-to-aws-from-the-app)
- [D47: What a task shows while the agent works](#d47-what-a-task-shows-while-the-agent-works)

---

## D1: Solo mode first, and the default

**Decision.** Solo mode is the default and is built first.

**Why.** The idle cost is a few dollars a month, and most users are individuals.

**Turned down.** EKS for everyone (about $73/month idle).

---

## D2: A team shares the solo stack's one GPU

> Details in D31.

**Decision.** Teams share the solo Auto Scaling group (team mode).

**Why.** No control-plane or load-balancer cost for as many people as one GPU holds (measured in Phase 13).

**Turned down.** Kubernetes (D10).

---

## D3: The gateway runs on the laptop

**Decision.** In solo mode the gateway runs **on the laptop**.

**Why.** Zero cloud cost while idle and no always-on endpoint to secure.

**Turned down.** Lambda function URL (streaming and cold starts), t4g.nano (always-on cost).

---

## D4: The GPU has a public address only its user can reach

**Decision.** The GPU is reached on its public IP. The security group allows only the user's /32, TLS uses a self-signed cert with a pinned fingerprint, and requests carry a bearer key.

**Why.** No NAT, ALB or Elastic IP cost, and strong enough for one user.

**Turned down.** SSM port forwarding (a possible later `--private` option), Tailscale.

---

## D5: An Auto Scaling group of 0 to 1, not RunInstances

**Decision.** An Auto Scaling group 0..1 instead of calling RunInstances.

**Why.** Spot replacement, multiple AZs, multiple instance types and capacity rebalancing come built in.

**Turned down.** Managing instances directly.

---

## D6: Weights live in the user's S3 bucket

**Decision.** Weights are mirrored to the user's S3 bucket and loaded with vLLM's Run:ai Model Streamer.

**Why.** Faster cold starts, no Hugging Face dependency after the first pull, and traffic stays inside AWS.

**Turned down.** EBS snapshots, EFS.

---

## D7: One gateway binary for every mode

**Decision.** The same gateway binary serves every mode.

**Why.** One codebase; team and hybrid mode are config, not forks.

**Turned down.** A separate team server.

---

## D8: Bedrock's Claude Sonnet 5.5 as the fallback

> The model was replaced in D19, then D23.

**Decision.** Bedrock is the fallback: Claude Sonnet 5.5 through the Canada geo inference profile (2026-12-13; its model choice superseded by D19).

**Why.** The data stays in the user's AWS account and in Canada, and the bill stays in one place. No modern model runs in-region in ca-central-1; Sonnet 5.5 is the strongest model with a Canada-only route, with a 1M context and explicit prompt caching. Not measured here yet: the Phase 16 evals do that.

**Turned down.** Claude Opus 5.5 (no Canada profile; not available to this account), Kimi K3 and GPT-6.1 Sol (US and Global profiles only), Ergo 1 (Global only), Claude Haiku 5.5 and Nova Lite (Canada profiles, but smaller models), the in-region 2024 models (context too short), third-party APIs (break the privacy promise).

---

## D9: Terraform for every mode, driven by the CLI

**Decision.** Terraform for every mode, driven by the CLI.

**Why.** Standard and reviewable.

**Turned down.** CloudFormation/CDK, Pulumi, Helm.

---

## D10: No Kubernetes, in any mode

**Decision.** No Kubernetes in any mode (2026-12-15).

**Why.** The people Vramless is for code alone or in small teams, which one GPU on an Auto Scaling group serves; a cluster adds a platform to run and is far from that user.

**Turned down.** Cluster mode on an existing EKS cluster (Helm chart, KEDA, Karpenter, Argo CD canaries), as first planned.

---

## D11: Usage in SQLite, or DynamoDB for a team

**Decision.** Usage is stored in SQLite (solo) or DynamoDB (team).

**Why.** Nothing always-on.

**Turned down.** Postgres, Redis.

---

## D12: Published numbers come only from committed result files

> The scores shown changed in D34.

**Decision.** Numbers are published only from committed result files. A third-party score counts only from an independent source whose terms allow reusing it, recorded in such a file with its source, version and date (2026-12-15). The coding score is Epoch AI's MirrorCode (its data is CC BY 4.0, credited where shown); the Artificial Analysis Intelligence Index stays as a second, general score; Vramless's own evals (Phase 16) add a third, through the gateway, for the GPU models too (2026-12-16). D34 replaces the scores shown.

**Why.** Credibility; one scale keeps models comparable.

**Turned down.** Estimates, vendor numbers (each vendor picks its own benchmarks); LMArena (its terms forbid reproducing it), SWE-bench ("all rights reserved"), Aider's leaderboard (no longer updated), Terminal-Bench and the OpenHands Index (no licence for their results).

---

## D13: Apache-2.0

**Decision.** Licence is Apache-2.0.

**Why.** Permissive, with a patent grant.

**Turned down.** MIT, AGPL.

---

## D14: ca-central-1 and Qwen4 35B-A3B FP8 on a g7e.2xlarge by default

> Regions were added in D35.

**Decision.** ca-central-1, Qwen4 35B-A3B FP8 on g7e.2xlarge, full 1M context with an NVFP4 KV cache.

**Why.** It is the user's region; one 96 GB GPU holds the weights and 1M-token sessions.

**Turned down.** g6e.xlarge (not in the region, and 48 GB leaves no room for long context), g6e.12xlarge (not in the region, 4× the GPUs).

---

## D15: g7e.2xlarge is the smallest instance for FP8

**Decision.** g7e.2xlarge is the smallest instance for FP8 in ca-central-1.

**Why.** The only single GPUs offered there are 24 GB (L4, A10G) and 96 GB (RTX PRO 6000). FP8 needs about 50 GB for a 1M session. The 4× L4 g6.12xlarge would fit, but costs more ($5.11/h on-demand, Spot at the same price today) than g7e.2xlarge ($5.08/h on-demand, $2.02/h Spot).

**Turned down.** g6.12xlarge, g5.12xlarge.

---

## D16: Four everyday commands and guided prompts

**Decision.** Four everyday commands (`init`, `up`, `down`, `status`; D44 adds `app`, listed first), guided step-by-step prompts that each have a flag, and `up` passing the API key to opencode.

**Why.** New users shouldn't need to read docs or set variables, and `down` alone never deletes anything.

**Turned down.** A command per action (`wake`, `sleep`, `code`, `doctor`, `opencode configure`), a full-screen terminal UI, exporting the key by hand, keeping the key in a file.

---

## D17: Hybrid mode: a frontier model plans, the GPU builds

> The default model is now D23's.

**Decision.** The third mode is hybrid: opencode's plan agent uses a frontier model on Bedrock (Kimi K3.1 by default since D19), its build agent the GPU (2026-12-15).

**Why.** The hardest work (architecture, design) gets a frontier model, the rest stays on the user's GPU. opencode chooses by agent, so nothing is guessed, the user sees which model answers, and a conversation changes model (and loses its prompt cache) only when the user switches agents.

**Turned down.** A classifier in the gateway that guesses which requests are hard (a wrong guess costs money or quality, and switching models mid-conversation loses both prompt caches); moving a session to Bedrock when the GPU's model struggles (needs signals not measured yet).

---

## D18: The budget tier on llama.cpp

> Engine, build and instance types replaced by D24, D28 and D29.

**Decision.** The budget tier is Qwen4 at 4-bit on an L4, served by llama.cpp (2026-12-15).

**Why.** vLLM keeps every weight on the GPU, which leaves an L4 no context with any 4-bit Qwen4. llama.cpp keeps the experts that don't fit in RAM, computes them on the CPU and reads the n-gram table from disk, so the same model runs with a long context on a much cheaper GPU. It is the ggml-org project (MIT) with official images and Qwen4 support. Spot L4s can be scarce in ca-central-1, so it may also run on a T4 (g4dn, 16 GB), the other small GPU there. On 2026-12-15 no L4 or T4 Spot instance could be launched there at all (every one scored 1 of 10 for Spot placement, while g7e.4xlarge scored 9), so the budget tier waits for Spot capacity before it is measured. If its measured speed is good enough, solo mode's default moves to it, and the g7e with vLLM stays for team mode, where many requests at once matter.

**Turned down.** 4-bit builds on an L4 with vLLM (no room for context); Qwen3.8-27B at 4-bit with vLLM (an older, dense and slower model); Strata (built on llama.cpp and tuned for this, but three months old and run by one person: a benchmark candidate, not the engine); a bigger GPU in another region (leaves Canada); 4× L4 (costs more than the g7e). Its engine, build and instance types are superseded by D24.

---

## D19: Bedrock's frontier models, with Kimi K3.1 as the default

> The default model was replaced in D23.

**Decision.** The frontier models are Bedrock's, with Kimi K3.1 as the default for the fallback and hybrid mode; the promise is that Bedrock never trains on the requests or shares them with the model's maker, rather than that they stay in Canada (2026-12-15).

**Why.** AWS set this account's quota for every Claude model to 0 and refused an increase, so new users would likely hit the same wall. Kimi K3.1 is open-weight, leads the independent coding scores among the models reachable from ca-central-1 without a quota request (Phase 10 commits them), and has a usable quota in a new account, so the GPU quota is the only request a new user makes. Only Claude has a Canada route from ca-central-1, so "stays in Canada" would mean a model most accounts can't use. The other Bedrock models are one choice away in the Frontier box, each with one coding score on the same scale and its price per 1M tokens; `routing: country` keeps Canada-only routing for those who need it.

**Turned down.** Sonnet 5.5 as the default (a quota AWS refuses); keeping "stays in Canada" as the promise; the person's own OpenAI-compatible API in Phase 10 (built later, in Phase 10A); vendor-reported benchmarks (each vendor picks its own). Its provider choice was superseded by D20, then restored by D21.

---

## D20: OpenRouter as the default provider

> Replaced by D21: OpenRouter is an option.

**Decision.** The frontier models are reached through **OpenRouter** by default; Bedrock stays an option, and so does the person's own OpenAI-compatible endpoint. The default model is chosen again in Phase 10A from the coding scores and OpenRouter's prices (2026-12-16).

**Why.** On 2026-12-16 this account (new, no support case) called the Bedrock frontier models with tiny requests: every OpenAI model and GLM 5.4 answered AccessDenied, the Claude and Grok quotas are 0, and Kimi K3.1, Kimi K3 and Amazon's own Ergo were throttled together after a few calls, then answered 2 of 60 calls at one every 3 s (`bench/results/bedrock-new-account-2026-12-16.json`). The limit is the account's, so fewer models wouldn't help, and only a support case lifts it. A fallback that fails is worse than none. OpenRouter needs no approval: `init` connects the account in the browser (OAuth with PKCE, the key comes back to the laptop and goes to SSM), one key reaches Kimi, GLM, Claude and GPT, and each request can require providers that keep nothing (`zdr`) and don't collect data, failing rather than going elsewhere. The cost is a second bill (OpenRouter's prepaid credits, with a fee on each purchase), a third party that sees the prompts in transit (it logs none by default), new accounts' per-model limits for their first days, and no `routing: country`.

**Turned down.** Bedrock as the default (a new account's limits); fewer Bedrock models (the throttling is account-wide); Fireworks on AWS Marketplace (an enterprise contract, not pay per token); OpenCode Zen (its terms forbid letting another tool use the key without OpenCode's written approval); Hugging Face Inference Providers (open models only, no zero-retention guarantee, routed by OpenRouter anyway); Vercel AI Gateway (zero retention needs a paid plan); Cloudflare AI Gateway (no Kimi or GLM, always logs); Vramless reselling tokens (it would hold the person's money and data) (Its default provider is superseded by D21.).

---

## D21: Bedrock is the default provider again

> Its default model was replaced in D23.

**Decision.** **Bedrock** is the default frontier provider again, with Kimi K3.1 as the default model; OpenRouter and the person's own OpenAI-compatible API stay options in `init` (2026-12-16).

**Why.** Replayed coding-agent sessions on the same new account (`bench/results/bedrock-agentic-2026-12-16.json`) tell a different story from D20's burst of tiny calls: Kimi K3.1 fixed the bug in every session it finished (10 of 10), and the first six sessions in a row lost at most 10 s each to throttling. Steady use then wears the limit down (four of the next six gave up after 120 s of backoff), and it comes back after a few minutes without calls. That is enough for the fallback's job, covering one developer's cold start, without a second account, a second bill or a third party seeing the prompts; heavier use (a team, or hybrid mode all day) needs raised Bedrock limits, OpenRouter or the person's own API. Kimi K3.1's two profiles and Kimi K3 share one limit, so switching between them adds nothing; Amazon Nova 2 Lite has its own and was never throttled, but often stopped before making the fix. A smaller `max_tokens` didn't help.

**Turned down.** OpenRouter as the default (D20: a second bill and a third party for every user, when Bedrock covers the common case); a pool that moves a throttled request to another model (it never waits, but the work landed on a weaker model; D22 takes it up with stronger backups); Claude Sonnet 4.6, Haiku 4.5 and Opus 4.6 on Bedrock (their quotas are above 0, but each account must first fill in Anthropic's use case form). Its default model is superseded by D23.

---

## D22: Backups answer when the frontier model refuses

> The backups themselves changed in D33 and D36.

**Decision.** A Bedrock stack's fallback has **backups**: when Kimi K3.1 refuses a request, the gateway sends it to the next frontier model at once, Kimi K2.5 then GLM 5 (both removed by D36), called on demand in us-east-1; it waits only once all of them refuse, and at most 30 s, then the request waits for the GPU (2026-12-17).

**Why.** Kimi K3.1's limit is what runs out on a new account (D21), and its own profiles and Kimi K3 share it. No model stronger than Nova 2 Lite is reachable from ca-central-1 through a Canada or global profile without a refusal, a quota of 0 or Anthropic's form, but in us-east-1 many models are called on demand with quotas of their own: eight of them each fixed the bug in two agent sessions without a single 429, and a pool of Kimi K3.1 and three of them finished 6 sessions of 6, three at a time, without waiting, right after Kimi K3.1 alone had left 3 of 6 to give up (`bench/results/bedrock-pool-2026-12-17.json`). Kimi K2.5 and GLM 5 are the two with a published coding score (Epoch AI's SWE-bench Verified, in the same file). A short wait suits an agent; a long one only delays the GPU's answer, so the pool waits at most 30 s and overflow doesn't wait at all. Their requests are processed in us-east-1 only, still in the person's AWS account under Bedrock's terms; `up` says so, and `routing: country` leaves them out.

**Turned down.** Longer retries alone (a throttled Kimi K3.1 often needed one to two minutes, longer than an agent should wait); Nova 2 Lite as the backup (D21: it often stopped before making the fix); calling every model in us-east-1 (only backups are, by their catalog entry); Claude 4.x (Anthropic's form for each account). Both backups reach end of life on Bedrock on 2027-04-25: the catalog must name others before then. D23 adds DeepSeek V3.2 as a third backup and makes Ergo the default.

---

## D23: Amazon Ergo 1.0 by default, and models that work on a new account

> Relaxed by D33; the backups changed in D36, the scores in D34.

**Decision.** The catalog lists only frontier models a new account calls on Bedrock **out of the box**, without a quota request, a form or a sales contact: **Amazon Ergo 1.0 is the default**, through its US profile called in us-east-1; Kimi K3.1 is a choice; Kimi K2.5, GLM 5 and DeepSeek V3.2 are the backups, in that order (the first two removed by D36). `vramless models` marks each model green when the account can call it as it is and red otherwise, and its bar is Epoch AI's Capabilities Index (2026-12-17).

**Why.** A list that offers models a person must first ask AWS for doesn't work out of the box, and on this account every Claude, GPT, Grok and newer GLM model was refused or had a quota of 0 (`bench/results/bedrock-out-of-box-2026-12-17.json`). Of the rest, Ergo is close to Kimi K3.1 on Epoch's Capabilities Index (`bench/results/frontier-capability-2026-12-17.json`) at a lower price per token (the catalog's prices). Its global profile was throttled together with Kimi K3.1, but through its US profile it fixed the bug in 4 of 4 agent sessions with no throttled call while Kimi K3.1 was throttled (same file). The backups are ranked by the same index. MirrorCode, the previous bar, scores only Kimi K3.1 of the five, so a general index that scores all five becomes the bar, marked as general, and MirrorCode stays as a number (D34 replaces both). Ergo's requests are processed in US Regions; none of the five has a Canada route, so `routing: country` from Canada turns frontier models off.

**Turned down.** Kimi K3.1 as the default (dearer, and its limit is the one that runs out, D21); Ergo's global profile (throttled with Kimi K3.1); keeping the models that need a request, marked red (the list should be what works); Kimi K3 (it shares Kimi K3.1's limit and scores below it); MirrorCode as the bar (one score of five).

---

## D24: The budget tier on Strata, at 1M tokens

> Instance types replaced by D28 and D29.

**Decision.** The budget tier runs **Strata** with Unsloth's **UD-IQ4_XS** build and the **Q8_0 n-gram table** at 1,048,576 tokens, on the cheapest of four L4 types with Spot capacity (g6.2xlarge, g6.4xlarge, gr6.4xlarge, g6.8xlarge; `price-capacity-optimized`). The T4 is dropped (2026-12-17).

**Why.** D18 let Strata in only with a benchmark on the same instance showing it faster. On one gr6.4xlarge at 1,048,576 tokens, with a prompt of about 16k tokens and an answer of 512: llama.cpp with UD-Q4_K_XL read the prompt at 258.7 tokens/s and answered at 21.7 (`bench/results/budget-context-1m-2026-12-17.json`); Strata with UD-IQ4_XS, the 4-bit table and MTP drafting, at 3,147.2 and 102.0 (`bench/results/budget-strata-2026-12-17.json`); Strata with ISTA-DASLab's GSQ-RCO IQ3_XXS (3.25 bits a weight), at 3,077.4 and 109.8 (`bench/results/budget-strata-gsq-2026-12-17.json`); Strata with UD-IQ4_XS, the Q8_0 table, DFlash2 drafting and the catalog's engine settings, at 3,168.5 and 102.6 (`bench/results/budget-strata-iq4-gemini-2026-12-17.json`). The builds differ from llama.cpp's, so the engine and the smaller build share the gain: with them the whole model fits the L4, where llama.cpp computed the experts left in RAM on the CPU. The last is the default: about 7% slower to answer than IQ3_XXS, but more bits a weight and an 8-bit n-gram table, which cost no speed against the 4-bit one. GSQ-RCO IQ3_XXS answered as fast at 262,144 tokens as at 1M, so the context is 1M, as on the g7e; past Qwen4's 256K, Strata adds rope scaling it calls experimental, and the maintainer judged 1M safe with Qwen4. Nothing waits on RAM or the CPU, so the four L4 types differ only in price; the T4 has 16 GB, too little for the model. Strata needs a key, which the instance makes for each boot. Its quality is not measured by Vramless yet: the budget model stays a candidate until `evals/results` has it, and whether solo mode's default moves to it is still D18's open decision.

**Turned down.** llama.cpp with UD-Q4_K_XL (slower on the same instance, above); GSQ-RCO IQ3_XXS (faster to answer, fewer bits); the 4-bit n-gram table (as fast, less exact); 262,144 by default (as fast, so it would give up context for nothing); Strata's own `.strata` builds (not measured yet); keeping the T4 (too small for the model on Strata).

---

## D25: Frontier only: a mode with no GPU

**Decision.** The fourth mode is **frontier only**: `gpu: off` in a stack's config, set by `init --gpu off`, `up --gpu off` or the tier question's last answer (2026-12-17).

**Why.** Some people want the gateway, the key, the cost report and the opencode setup without a GPU: no quota request, no Spot capacity to wait for, nothing that bills while idle. The stack's `fallback` names the frontier model that answers every request, so catalog models, backups (D22), OpenRouter and the person's own API all work as they do today, and the gateway serves it as `vramless/<name>`, like a hybrid model. `up` creates only the API key in SSM and the gateway's user service: no Auto Scaling group, launch template, bucket, network or Terraform. The router never wakes anything. `hybrid` must be `off` (the whole stack is that already) and `fallback` can't be, and `up` refuses a GPU that is still running rather than leave it billing.

**Turned down.** A `frontier` value of `mode` (mode is solo or team: who shares the stack, a different question); a gateway with no stack at all (the key, the cost database and the services all belong to one); `--fallback`-only with a GPU kept ready (it bills while idle, or waits for the GPU).

---

## D26: Scale mode: a pool of GPUs behind a load balancer

> Planned for after v1.0 (D65).

**Decision.** The fifth mode is **scale**: an Auto Scaling group per context class behind one Application Load Balancer (2026-12-17).

**Why.** One 96 GB GPU holds a team, but a department needs several, and people with different context sizes shouldn't share a GPU configured for the other's. A load balancer can route on a request header, so the gateway sets the person's context class and the balancer sends the request to that class's group, with stickiness per session for the prefix cache. Each agent publishes KV-cache use and queue depth to CloudWatch, which scale a class out and, after a cool-down and a drain, in. The balancer is the one always-on cost, so it exists only in scale mode, and the idle cost of team and solo stays where it is. The stack's self-signed certificate is imported into the balancer, so the laptop's pinned fingerprint still works. It adds no cluster: the same agent, gateway and Terraform module, with `scale = true`.

**Turned down.** Kubernetes with KEDA and a cluster autoscaler (D10: a platform to run); routing in the laptop's gateway to instance IPs (no stickiness or draining of its own, and every laptop must see every instance); one group of identical GPUs sized for the longest context (wastes the pool on short sessions).

---

## D27: The Terraform state lives in S3

**Decision.** A GPU stack's **Terraform state is an object in the account's state bucket**, not a file on one computer (2026-12-19).

**Why.** A person with a MacBook and a Windows PC, in one AWS account, expects the stack they set up on one to be the stack on the other. With the state in a local file it wasn't: the second computer tried to create the stack again and failed halfway, leaving a second network behind. The state goes in a bucket the CLI makes itself (Terraform can't make the bucket that holds its own state, and the state has to outlive the stacks), versioned so a bad state can be put back, and locked with the S3 backend's own lock file, so there is no DynamoDB table to pay for or forget. The variables last applied go next to it, so `down` works from any computer. A state from before this moves on the next `up` or `down`, and is never merged with one already in S3.

**Turned down.** Remote state in Terraform Cloud or another backend (an account and a bill for a tool that is meant to run in the person's own AWS account); the state in the weights bucket (Terraform manages that bucket, and `--purge` deletes it); a DynamoDB lock table (the S3 backend's lock file needs none); copying the state between computers by hand (what failed).

---

## D28: The budget tier's instance types, and CUDA 13

> The g7.4xlarge moved to the Premium tier in D29.

**Decision.** The budget tier's GPU profile lists **four types**: the three L4 ones (g6.2xlarge, g6.4xlarge, gr6.4xlarge) plus **g7.4xlarge**, one RTX PRO 4500 (32 GB); **g6.8xlarge is dropped**, and **g7.2xlarge is dropped after its live check failed** (2026-12-20). The budget image moved to Strata's **CUDA 13** flavor: cuda12 is for driver 575–579, and the engine hangs loading the model on a g7.2xlarge at 1M context on either flavor; cuda13 passes on the g7.4xlarge and on a gr6.4xlarge regression at D24's speeds. A g7.2xlarge at a smaller context is checked before the Premium tier decides (D29).

**Why.** The live checks ran on throwaway stacks beside the running one, one instance type each via `VRAMLESS_INSTANCE_TYPE`: the g7.4xlarge ready with the 1M context served (`bench/results/budget-strata-g7-4xlarge-cuda13-2026-12-20.json`), the g7.2xlarge hang at 1M on both images recorded (`bench/results/budget-strata-g7-2xlarge-failed-2026-12-20.json`), and the L4 regression at D24's speeds (`bench/results/budget-strata-gr6-4xlarge-cuda13-2026-12-20.json`).

**Turned down.** g6.8xlarge (32 vCPUs of quota for one GPU); keeping the g7.2xlarge at 1M (it hangs loading at that context); a separate profile or image per type (one image serves every type; a per-type image would need a contract change).

---

## D29: Tiers named Budget, Premium and Team

**Decision.** The tiers are named by what they are for: **Budget** (the cheapest GPU: g6.4xlarge, gr6.4xlarge), **Premium** (one RTX PRO 4500, 32 GB: g7.4xlarge and g7.2xlarge), **Team** (the 96 GB GPU for several people at once, Phase 12). `vramless up --tier <tier>` and `init --tier` select one; `--budget` is removed (2026-12-20). The Premium tier serves the same 4-bit model at the g7.4xlarge's 1,048,576 context, and at the g7.2xlarge's 524,288, whose 32 GiB of RAM hangs at more.

**Why.** The g7.2xlarge passes at 524,288 (`bench/results/budget-strata-g7-2xlarge-512k-2026-12-20.json`: ready in 6m6s, 6,977.2 prefill and 245.7 decode tokens/s) and hangs at 1,048,576 on both image flavors (`bench/results/budget-strata-g7-2xlarge-failed-2026-12-20.json`); the g7.4xlarge serves 1,048,576 (`bench/results/budget-strata-g7-4xlarge-cuda13-2026-12-20.json`).

**Turned down.** one Premium model per instance type (a tier picks its model; the profile's types share one model and context); keeping `--budget` as an alias (v0.4.0 is a release, and the tiers are the product's shape now).

---

## D30: The catalog is tier, then model, then context

**Decision.** The catalog is shaped by **tier → model → context**: every model is a tier's variant, carrying its own `family`, `variant`, `instance_types`, `root_gb` and `legacy_ids`, and the `gpu_profiles` section is gone (Phase 12A, 2026-12-20). `init` and the first `up` walk tier → model family → context, `← back` last at every step, every suggestion naming the model (`qwen4-35b`) with its context, engine and quantization, and the highlighted variant's Spot price and placement score in grey; at a placement score of 5 or less they offer only the combinations scoring 5 or more, best first, or the selection kept. Adding a model later is a catalog change, not a code change.

**Why.** The Premium tier's two GPUs need different contexts (D29), which one model with one context could not express; the picker gives the person the choice the catalog now records. Spot prices and placement scores are read at run time (`pricing.SpotNow`, `awsx.SpotPlacement`), never stored, so the guidance stays true as capacity changes.

**Turned down.** one model per tier with a context shared by every instance type (it could not express the Premium tier's two GPUs); hard-coding prices or scores (they change; the repo's rule is that numbers come from committed result files or AWS at run time).

---

## D31: Team mode has no admins, no IAM and no approvals

**Decision.** Team mode has **no admins, no per-member IAM and no approvals**: the AWS account is the trust boundary, and every member joins with `vramless up --tier team` using their own existing credentials (Phase 12, 2026-12-22). Each member reserves a context — 512K or 1M — as an admission slot on the one server, which runs at the Team model's measured maximum; each member's gateway records that member's own usage. Capacity is enforced only from a committed `bench/results/team-capacity-*` result: 10 slots since 2026-12-24, so 5 people at 1M or 10 at 512K with full contexts (`bench/results/team-capacity-2026-12-24.json`).

**Why.** Joining should be one command. Per-member keys, IAM roles and approvals add setup friction and AWS objects for a trust boundary — the account, which already holds the GPU, the key and the data — that already exists. The context reservation gives each person a fair share of the one server without a second server or a load balancer.

**Turned down.** Per-member IAM roles and one-time invites (an earlier design: an admin, key distribution and assuming a role that most teams do not need); per-person keys and quotas the agent enforces (agent changes and a quota bureaucracy); a separate server per context size (wastes the GPU and needs the load balancer of Scale mode).

---

## D32: Muse Glimmer 1.5 on the Premium tier

**Decision.** The Premium tier offers a second model, **Muse Glimmer 1.5 30B** (4-bit NVFP4) at 1,048,576 tokens on g7.4xlarge, served by vLLM; Qwen4 stays the tier's default (2026-12-24).

**Why.** On one g7.4xlarge it served the full context next to its drafter, and opencode finished three coding tasks without a failed tool call: 4885.0 to 4994.4 tokens/s reading an 18k-token prompt, 94.1 to 103.2 writing prose and 229.0 to 261.3 writing code (`bench/results/premium-glimmer-g7-4xlarge-2026-12-24.json`). A long prompt is slow to read: 946,714 tokens took 18 minutes, with the right answer at the end (same file). It is Apache 2.0. The Budget and Team candidates of Phase 12B wait for their own live checks.

**Turned down.** Making it the default (no eval compares it with Qwen4 yet, Phase 16); Strata for it (a dense model gains nothing from splitting experts).

---

## D33: Models that need a request to AWS, marked red

**Decision.** The catalog may list a frontier model that needs a request to AWS, **marked red**, but never as the default or a backup (2026-12-24). The first two are Claude Haiku 5.5 and Claude Sonnet 5.5. **MiniMax M2.5** joins as the fourth backup. This relaxes D23.

**Why.** D23 hid every model a new account can't call, and with them the strongest ones with a Canada route, so `routing: country` had nothing to offer even to an account whose quota AWS raises. Both score above Ergo on Epoch's Capabilities Index (`bench/results/frontier-capability-2026-12-24.json`) and above Kimi K3.1 on MirrorCode, which hasn't scored Ergo (`bench/results/frontier-coding-2026-12-24.json`). Haiku also has the lowest price per token in the catalog for normal prompts (AWS charges more for long ones). What works out of the box stays the rule for what Vramless chooses by itself: the default, the backups, and turning frontier models off under `routing: country` from Canada unless a model is named. MiniMax M2.5 fixed the bug in both of its agent sessions without a refused call (`bench/results/bedrock-pool-2026-12-17.json`), costs less than the other backups, and is last because the index ranks it last. Cost levels are now multiples of the cheapest model that works on a new account, so Haiku's price doesn't make Ergo look dear.

**Turned down.** Keeping D23's list (nothing for an account with raised limits); GPT-6.1 Terra (the maintainer's choice; its calls were refused although its quota isn't 0); Claude Opus 5.6 (its card asks for a data retention mode that lets AWS review requests); gpt-oss-120b as a backup (cheaper still, but well below MiniMax M2.5 on the index).

---

## D34: One coding score for every model

**Decision.** `vramless models` shows **one score, for coding**, on every model, GPU and frontier: **Terminal-Bench 4.1 as run by Artificial Analysis** (`bench/results/coding-2026-12-24.json`). Epoch's Capabilities Index, MirrorCode and the Artificial Analysis Intelligence Index are removed from it, and so is `bench/frontier`, which read them (2026-12-24). This replaces the scores of D12 and D23.

**Why.** Vramless serves coding agents, and Terminal-Bench measures one: a model working in a terminal until the task is done. One benchmark, run by one independent party, puts the GPU models and the frontier models on the same scale; MirrorCode hadn't run any of the GPU models, and a general index says little about coding. Artificial Analysis's terms don't grant reuse of its site's figures, and D12 asked for a source that does: the maintainer accepts that for these scores, which are credited where shown. They are written by hand, never collected by a program. The backups (Kimi K2.5, GLM 5, DeepSeek V3.2, MiniMax M2.5) haven't been run on this version and show "not tested"; their scores on other versions aren't comparable. The scores are of the models as released, at their best reasoning setting; Vramless runs compressed builds of the GPU models, and the output says so. Phase 16's evals will score the builds themselves.

**Turned down.** Epoch's general index for all (not coding); Arena's agent coding index (hadn't ranked Muse Glimmer 1.5, and another scale); the makers' own numbers (D12); mixing Terminal-Bench versions to fill the gaps.

---

## D35: Four regions, and the person chooses

**Decision.** A stack runs in **one of four regions the person chooses**: ca-central-1 (the default), us-east-1, us-east-2 or us-west-2, and `vramless scores` compares them by Spot score, price and quota (2026-12-24).

**Why.** Spot capacity for a GPU differs a lot between regions at the same moment, and so does its price, so the choice belongs to the person and needs AWS's numbers beside it. A company whose data has to stay in Canada runs there and accepts lower scores or higher prices; others take the region that scores best. The GPU and what is sent to it stay in the region; frontier models follow `routing`, and `routing: country` or `--fallback off` keeps them in the country or off.

**Turned down.** Moving to the best region automatically (where data is processed must never change by itself); every AWS region (each needs live checks).

---

## D36: Models AWS retires are removed before their end of life

**Decision.** The catalog drops a Bedrock model once its model card says **Legacy**, which comes with an end-of-life date: Kimi K2.5 and GLM 5 go in v0.5.4 (end of life 2027-04-25), and DeepSeek V3.2 and MiniMax M2.5 stay as the backups (2026-12-24).

**Why.** After that date Bedrock refuses the model's requests, and an installed Vramless would go on sending them. The API's `modelLifecycle` still said Active for both, so the cards decide. A stack that lists a retired model as a backup skips it, one that uses it as its fallback or hybrid model is told which command replaces it, and `vramless cost` keeps its prices for the requests it answered (`retired` in the catalog).

**Turned down.** Keeping them until the date (people who don't upgrade would lose their first two backups that day); refusing a config that lists them (every Bedrock stack made before v0.5.4 does).

---

## D37: Muse Glimmer 1.5 on the Team tier, and at 512K on Premium

**Decision.** The Team tier offers **Muse Glimmer 1.5 30B** (4-bit NVFP4, vLLM) as a second model, and the Premium tier offers it at 524,288 tokens on the g7.2xlarge. Qwen4 stays the default of both, and the site's number of people stays Qwen4's (2026-12-25).

**Why.** opencode finished the three coding tasks on both, without a failed tool call. On a g7e.2xlarge, Glimmer holds 4 people at 1M or 9 at 512K with full contexts, 8 context units (`bench/results/glimmer-team-first-settings-capacity-2026-12-25.json`); Qwen4 holds 5 or 12, 10 units (`bench/results/team-capacity-2026-12-24.json`). What stops it is the wait for the first token, not memory. With conversations of 100,000 tokens it answers 8 people at 94 tokens/s each, and passes with 24 (`bench/results/glimmer-team-first-settings-everyday-2026-12-25.json`). On the g7.2xlarge it writes code at 221.4 to 251.5 tokens/s from a short prompt (`bench/results/premium-glimmer-g7-2xlarge-512k-2026-12-25.json`), like the g7.4xlarge, which has the same GPU.

**Known limit.** Glimmer reads long contexts slowly: 962,565 tokens took 367 s on the Team GPU. While a teammate loaded 471,754 tokens, four others fell from 113 to 5 tokens/s for 105 s (the everyday file). The Team settings changed the same day (D39).

**Turned down.** Making it the Team default (it holds fewer people); waiting for a faster setup before offering it.

## D38: Muse Glimmer 1.5 on the Budget tier, on Strata

**Decision.** The Budget tier offers **Muse Glimmer 1.5 30B** at 524,288 tokens as a second model, on one L4: a g6.2xlarge, g6.4xlarge or gr6.4xlarge. It runs on Strata with IST Austria's 3-bit GSQ-RCO build (IQ3_S), Meta's drafter and an 8-bit cache. Qwen4 stays the tier's default (2026-12-25).

**Why.** The plan was the 4-bit NVFP4 build on vLLM. The L4 has no NVFP4 acceleration, and vLLM's recipe for a 24 GB card leaves the drafter out. Strata 0.2.38 and newer runs the drafter next to a 512K context on 24 GB. On a g6.2xlarge, opencode finished the three coding tasks without a failed tool call, and the model found the password in a prompt of 475,306 tokens. It writes code at 58.7 to 65.9 tokens/s from a short prompt, and prose at 27.1 to 31.0 (`bench/results/budget-glimmer-g6-2xlarge-512k-2026-12-25.json`). Every weight is on the GPU, so a machine with 8 vCPUs is enough: half the Spot quota of the tier's other GPUs.

**The cache.** An uncompressed cache (`KV=fp16`) read the 247,624-token prompt in 329 s instead of 377 s and wrote at about the same speed (`bench/results/budget-glimmer-g6-2xlarge-512k-fp16-2026-12-25.json`). It wasn't tested past that size, so the catalog has the 8-bit one, which was.

**Known limits.** It reads long prompts slowly: the first token came after 104 s at 98,398 tokens and after 1,057 s at 475,306. Later requests of the same conversation reuse the cache. Only the g6.2xlarge was tested: the other two have the same GPU and more RAM.

**Turned down.** The g5 (A10G): Strata has an open bug that makes Glimmer very slow on that GPU generation. Making it the Budget default: Qwen4 is faster there and has a 1M context. Other settings (`bench/results/budget-glimmer-g6-2xlarge-512k-settings-2026-12-25.json`): with 15 guesses ahead instead of 7 it writes code at 68.6 tokens/s instead of 61.9, but prose at 26.2 instead of 32.8; 4 guesses are slower at both; the IQ3_XXS build and bigger reading steps change little.

## D39: Muse Glimmer 1.5 guesses less when a team is busy

**Decision.** On the Team tier, vLLM's drafter guesses 15 tokens ahead for up to 7 requests at once, 7 for 8 to 31 and 3 from 32, and long prompts are read 2,048 tokens at a step (2026-12-25).

**Why.** Every guess costs GPU time, and with several people most of the wrong ones are paid by the others. With conversations of 100,000 tokens, 8 people get 123.5 tokens/s each instead of 94.4, and 24 get 59.9 instead of 41.7 (`bench/results/team-everyday-muse-glimmer-1.5-team-1m-2026-12-25.json`, and `glimmer-team-first-settings-everyday-2026-12-25.json` before). It holds the same 8 context units: 4 people at 1M or 8 at 512K (`bench/results/team-capacity-muse-glimmer-1.5-team-1m-2026-12-25.json`). The run's time ran out while the ninth was measured. The schedule is the one vLLM's guide gives for this drafter.

**Known limit.** The smaller steps were meant to keep the others answering while a teammate loads a huge conversation, and barely do: four people fell from 103.6 to 8.0 tokens/s while 489,575 tokens loaded. The two changes were tested together, not apart.

**Turned down.** A 4-bit KV cache (`nvfp4_swa_fp8`): with 16 people the model stopped writing any text until it was restarted, while its health check still passed.

## D40: Windows notifications through PowerShell

**Decision.** On Windows the gateway shows its notifications as toasts, through a fixed Windows PowerShell script, under an identity of Vramless's own (`Vramless.Gateway`) that it registers for the current user (2026-12-27).

**Why.** Windows shows a toast with the name and icon of a registered application. PowerShell is part of Windows 11 and reaches the notification API without CGO, a second program to sign or a new dependency. The identity is two values in the person's own part of the registry, so it needs no administrator, and without it the toast would carry another program's name. The text travels in environment variables, never in the script, so nothing in it can run as a command.

**Known limits.** Security software can be wary of PowerShell started with an encoded script. If it blocks one, the gateway logs a warning and keeps answering. Uninstalling Vramless leaves the two registry values; docs/install.md says how to delete them.

**Turned down.** A small helper program, as on macOS: one more binary to build and sign for two processors. Calling the notification API from Go: much more code for the same toast. Showing it under PowerShell's own identity, which needs no registration: it would say "Windows PowerShell".

## D41: The desktop app is a window on a local server

**Decision.** `vramless app` serves the interface from the CLI's own binary on 127.0.0.1, runs a private opencode next to it, and shows it in a native window of its own, drawn by the system's web engine. It is part of the CLI's download and never opens a browser.

**Why.** The CLI stays one static Go binary with no CGO, on three systems. opencode already has the sessions, the tools, the permissions and the diffs behind an HTTP API, so the app only shows them; an agent of our own would be a second product to maintain. `opencode serve --stdio` ends when its standard input closes, so closing the window leaves nothing running. On Windows the engine is WebView2, which Windows 11 has, and a pure Go library reaches it.

**Turned down.** Electron, which adds a second toolchain and a browser to every download; Wails, which needs CGO on macOS and Linux; Edge or Chrome in app mode, which is still a browser, with its own icon and its own rules; opencode's own web interface, which knows nothing about the GPU.

**Known limits.** A server that runs commands, on a port every program and web page of the computer can reach. So it needs a random key, checks `Host` and `Origin`, and lets through only the opencode calls the interface makes. On macOS and Linux the window is a program of its own (D43).

## D42: A task works in its own copy, and the app uses the person's own tools

**Decision.** In the desktop app a new task gets a git worktree of its own, under `~/.vramless/worktrees`, on a branch `task/<name>` (2026-12-29). GitHub is read and changed through the person's own `gh`, and the setup goes through the CLI's own `init` and `up`.

**Why.** Two agents in one folder overwrite each other's work, and one that fails leaves the person's folder half changed. With a worktree each task has its own files, its own diff and its own pull request, and the folder the person has open doesn't move. `gh` is already signed in as the person, so the app holds no GitHub token. And a second way to set up AWS would drift from the first: `init` keeps every check it has.

**Limits on purpose.** An issue's text can be written by anyone, so a task started from one always asks before it runs a command. A pull request isn't made when a new file looks like a secret. Merging asks once more, and is offered only when GitHub allows it.

**Turned down.** opencode's own worktrees: 2.3.2 needs the branch to exist already. A GitHub app or a token in the settings: one more secret to keep. Containers for each task: they need Docker, and the person's own tools aren't in them.

**Known limits.** What git ignores, such as `node_modules` or `.env`, isn't in a copy, so an agent may have to install packages first. Copies stay on the disk until the person deletes them with `git worktree remove`.

## D43: The window on macOS and Linux is a program next to the CLI

**Decision.** On macOS and Linux the desktop app's window is `vramless-window`, a second Go program in the same archive (2026-12-29). It reaches the system's own web engine without CGO, through `github.com/ebitengine/purego`: WKWebView on macOS, WebKitGTK on Linux. The CLI starts it and tells it over a pipe what to show. On macOS the CLI wraps it as `~/Applications/Vramless.app`.

**Why.** The library loads the system's C libraries while the program runs, and on Linux that makes a program depend on glibc. In a program of its own the CLI stays static, and runs on a server or in Alpine as before. macOS takes an app's name, icon and Dock entry from its bundle, so the window needs to be one, and a bundle made on the person's own Mac needs only the ad hoc signature that `codesign` gives there: no Apple certificate, and nothing built or signed on a Mac beforehand, unlike the notification helper.

**Turned down.** The window inside the CLI, as on Windows: it would cost Linux the static binary, and the Dock would show a program without a name. A helper in Objective-C and C: it must be built on each system, and checked in as a binary. GTK 4 with WebKitGTK 6.0: Ubuntu 22.04 doesn't have it, while 4.1 is on every current distribution.

**Known limits.** On Linux the person installs WebKitGTK when the desktop doesn't have it. The macOS window needs macOS 12. `Vramless.app` remembers where the CLI is, so after a move of the CLI `vramless app` has to run once in a terminal.

## D44: The desktop app is the main way to use Vramless

**Decision.** What a person downloads is the app: a disk image or a Homebrew cask on macOS, a setup program on Windows, a `.deb` or `.rpm` on Linux (2026-12-29). Each holds the CLI, which stays for people who use opencode in their own editor or terminal. Everything a person needs is in the window: AWS, opencode, GitHub, the setup, the GPU, and deleting it.

**Why.** Before this, a person needed a terminal, the AWS CLI, opencode and four commands before the first answer. Most people judge a product before that point. The app calls the same code as the CLI, so there is still one way to set up AWS and one set of checks.

**How each is built.** `packaging/`, from the release workflow. On macOS `Vramless.app` is whole: the window, the CLI and the agent, for both processors. On Windows the setup program (NSIS) installs for one person without administrator rights, and `vramless-app.exe` starts the app without a console window. WinGet installs that setup program. Scoop and the archives stay as they were. Homebrew's cask and WinGet's manifest are written by scripts here, since GoReleaser's own can't describe an app or this installer.

**Turned down.** Two downloads, an app and a CLI: they would drift apart, and the gateway is the CLI. An MSI or MSIX: the first needs more tooling for the same result, and the second must be signed. The App Store: its sandbox can't start opencode or Terraform. An app that updates itself: it says when there is a new version, and the person's package manager or the download replaces it.

**Known limits.** Without an Apple Developer certificate macOS asks the person to allow a downloaded app once in System Settings; Homebrew's cask avoids that. Without a Windows certificate SmartScreen warns about the setup program. The workflow signs and notarizes the macOS app when the certificate's secrets exist, a path that nobody has run yet.

## D45: The app installs opencode and gh itself

**Decision.** When opencode isn't on the computer, a pop-up offers to install it, with one button (2026-12-29). The same goes for `gh` when the person connects GitHub. Each is one pinned version from its maker's GitHub release, checked against a SHA-256 in `internal/tools`, and goes to `~/.vramless/tools`. The person's own copy is used when it is recent enough. git isn't Vramless's to bring: macOS offers its own, and Windows installs it with WinGet.

**Why.** Someone who has just opened an app shouldn't be sent to a terminal. A pinned version is the one the app was tested with, and a checksum in the source means that a changed download is refused before anything is unpacked. Nothing else on the computer changes, and removing `~/.vramless` removes it all.

**Turned down.** opencode inside the download: every Vramless download would carry it, for people who have it too. Running opencode's own install script: it changes shell files, and what it installs changes from one day to the next. Installing it without asking: it is another project's program.

**Known limits.** A new opencode reaches the app's own copy only with a new Vramless. The first install needs the internet.

## D46: Signing in to AWS from the app

**Decision.** The person signs in on AWS's own page, in their browser, in one of two ways (2026-12-29): with their AWS console sign-in, as `aws login` does, a new account included; or through their company's IAM Identity Center, as `aws sso login` does. What comes back is kept where the AWS CLI keeps it, under `~/.aws`, with a profile that names it. Someone who already uses the AWS CLI can choose a profile instead.

**Why.** Both give temporary credentials, and Vramless never sees a password. AWS's SDKs, Terraform and the AWS CLI all read those files, so the window, a terminal and the gateway use one sign-in, and the AWS CLI itself isn't needed.

**Limits on purpose.** There is no field for an access key: a key that never expires, typed into an app, is the thing to avoid. A sign-in never replaces a profile that gets its credentials another way; it then goes to a profile of Vramless's own.

**The app's profile goes before keys in the environment** (2026-12-30). AWS's SDKs take `AWS_ACCESS_KEY_ID` before any profile, so an old key exported in a terminal kept the app signed out whatever the person did in it. Once they sign in or choose a profile in the app, the app and the commands it runs leave those variables out, and the next start uses that profile too. The window says which keys AWS refuses, and the log says it once.

**Turned down.** Asking for the AWS CLI first: one more download, for its sign-in alone. A CloudFormation link that makes a role for Vramless: there is no Vramless account that could use it.

**Known limits.** The console sign-in needs what AWS's policy `SignInLocalDevelopmentAccess` allows, which an administrator's access includes. Sign-ins end after some hours, and the window asks for a new one.

## D47: What a task shows while the agent works

**Decision** (2026-12-29).

- **What the agent thinks is one line.** Under the conversation, next to a small brain, stands the last whole sentence of the model's reasoning. The next one takes its place; it never takes more than two lines, and it goes when the agent is done. Each sentence stays 1.8 seconds at least, so that a fast model can be read.
- **A task at a glance.** A box at the top right shows the branch, its pull request with the checks (and Ready on a draft), the changes against the default branch, and the subagents (order and Ready: 2026-12-30). A task in the project's own folder shows the pull request and the changes of the branch that folder is on. Its lines open the panel (a subagent's its own work, since D86). While the panel is open the box is away, and in a narrow window it is one row above the conversation.
- **The app looks like Vramless.** A faint light in the website's colors lies behind a conversation and a new task, never behind the sidebar. The buttons that do something (Send, Stop, Allow, Start, Merge) have a thin line in the logo's blue with a small glow around it, and its round corners (2026-12-30; filled with the blue before, which looked heavy). Tool calls and thoughts are quiet gray, and the same blue passes over what runs. Short messages come from the top middle, on black (2026-12-30).

**Why.** A person follows the agent step by step without a wall of text, and sees what a task is about without opening the panel. The mockup was gray on purpose, but nothing in it said which product it was.

**Turned down.** The whole reasoning, folded: long, often in fragments, and it pushes the conversation away. Every word as it comes: it can't be read.

**Known limits.** A model that doesn't send its reasoning shows "Working". opencode ends a subagent's call at once and lets it go on in the background, so its state comes from its own session.

## D48: The models the app lists

**Decision** (2026-12-29).

- **Two headings.** The model menu lists Vramless's models first: the GPU's, the frontier models, and the catalog's models on Bedrock. Under "opencode" stands what opencode brings: the models it hosts, and the person's own providers.
- **From Bedrock, only the catalog's.** opencode's own Bedrock provider starts by itself when there are AWS credentials, and lists all of Bedrock, each model once per region. The app shows a model of the catalog once, with the ID of the stack's routing, and leaves it out when Vramless serves it already. With `routing: country`, only a model that stays in the stack's country is shown.
- **A new task never starts with a hidden model.** A task that already uses one keeps it.

**Why.** Connecting AWS put 170 Bedrock models in the menu (opencode 2.6.7), many of them the same model for another region, with the person's own GPU lost among them.

## D49: A guided first run

**Decision** (2026-12-29).

- **One thing at a time.** The first time, the app shows a welcome with one button, then four steps: the tools, AWS, GitHub, the GPU. The steps stand at the top, and the person can go back to an earlier one.
- **The tools are checked, not assumed.** opencode and `gh` each show a tick or an Install button; git appears only when it is missing. `POST /api/app/programs` installs `gh` by itself too, with the download and the checks of D45. The GitHub sign-in waits for that install rather than start a second one.
- **What is there already is shown.** An AWS account or a GitHub sign-in found on the computer is a tick and Continue, so that the person sees which account will pay.
- **Nothing is forced.** Each step can be skipped, and so can the whole setup. Without AWS there is no GPU step: the first run ends in the app, where the GPU card opens the same screens.
- **Only for someone new**: no GPU setting, nothing deployed, and no project. There is no "seen it" mark, so someone who skipped everything and added nothing sees the welcome again.

**Why.** The app opened on the AWS sign-in with a pop-up for opencode over it, and nothing said what came next or why.

**Turned down.** A tour with pointers over the real screens: it explains buttons before there is anything to use them on. Installing the tools without asking: it is the person's computer.

## D50: A start is a bar with its step

**Decision** (2026-12-29).

- **The card says where the start is**: AWS is prepared, the model is copied to the person's account (the first start only), a GPU is waited for, the machine boots, the model is downloaded to it, the model is loaded. Each step has its part of one bar, with its name and number.
- **From what is measured.** The steps come from the Auto Scaling group and the agent's `/healthz`; the copies fill the bar by their bytes. Booting and loading report nothing in between, so there the bar moves with time, ever slower, at paces taken from the boots in `bench/results`, and only the next step ends its part.
- **No minutes left.** How long AWS takes to have a Spot GPU isn't known, so the card says that it is waiting, and why: no capacity, the quota, or the last GPU, which counts in the quota until it is gone.
- **A crash is said.** When the model's engine fails, the card says that it is tried again, and after three times that it doesn't work and should be stopped.
- **It goes back only when the start does**: when AWS takes the machine away and another one is asked for.

**Why.** A light that moved the same way for the whole start didn't tell a working start from a stuck one.

## D51: A message is on the screen at once, and goes to the person's own model

**Decision** (2026-12-29).

- **Enter opens the task.** The message is drawn at once, with what it waits for: opencode, the models, the task's copy. A message sent while opencode starts goes out by itself. If it can't, the text goes back into the box with the reason.
- **Never a hosted model by default.** A new task starts on the remembered model, or on Vramless's or the person's own. A model that opencode hosts is used only when the person chose it, and a task is never created without a model, since opencode would then pick one of its own.
- **The list of models is waited for.** In a new folder opencode first answers with no models, or with its hosted ones only. The app asks again until the person's own are there.
- **A task counts its own changes**, from the commit where its copy was made. Counting from the default branch gave a task all the work of the branch that the project was on.
- **What is slow is logged.** A call of a second or more is a line in `app.log`, without its content.

**Why.** In a new project the first message could be refused, or go to a model outside the person's account without a word. And nothing moved between Enter and the task, so the app felt slower than it was.

## D52: A task starts at the latest `origin/main`, and its agent makes the branch

**Decision** (2026-12-29).

- **The latest default branch.** A task's copy starts at the default branch of `origin` as it is now, whatever branch the project's folder is on. The app fetches it when a new task is opened and again while a long message is written, so that sending rarely waits. A fetch under a minute old counts as the latest. After 10 seconds, or offline, the task starts from what is known and the app says so. Without an `origin` it is the project's own default branch.
- **The agent names the branch.** The copy has no branch at first. A note that the conversation doesn't show tells the agent to make one before its first change, named the way the project names its branches. The task then shows that branch. A question that changes nothing leaves no branch behind.
- **One that forgets.** When an agent stops with changes and no branch, the app makes `task/<the task's title>`.
- **No approval for that one command.** With "Ask before commands" the app itself agrees to `git switch -c <name>` or `git checkout -b <name>`: a plain name and nothing else, in the task's own copy, before anything in it was touched. "Ask for everything" still asks.

**Why.** Tasks started from whatever the project's folder was on, so they carried unfinished work of other branches, and their branches were named after the first words of a message.

**Turned down.** A permission rule in opencode such as `git switch -c *`: it also lets through `git switch -c x > file`, which empties a file, and any other option of the command. Agreeing after the agent has edited files: git could then run a hook that the agent wrote.

## D53: Settled tasks

**Decision** (2026-12-29).

- **A check button** on each task in the sidebar and at the top of the open one settles it. Settled tasks are in a section at the bottom of the sidebar, closed at first. The arrow takes one up again, and so does writing to it. A task is one line in the sidebar; its branch and changes are in its tooltip. At the right are its pull request, with an icon and a color for open, draft, merged and closed, and the logo of the model that answered last (2026-12-30).
- **A merged pull request settles its task**, unless the person took it up again. This replaces the "merged" line under each project.
- **A task that works or asks something is never settled**: it stays in sight.
- **opencode keeps them**, as archived sessions. Nothing is deleted: the conversation, the copy and the branch stay.

**Why.** The sidebar only grew, and what still needed the person was lost among what was done.

## D54: The app runs the gateway while it is open, and Start and Stop are for the GPU

**Decision** (2026-12-29).

- **The gateway starts with the app and stops when its window closes.** If the window closes during a start of the GPU, the start goes on, without a gateway. In a stack's first start, opencode is connected as soon as the gateway is up, not only when the GPU is ready.
- **Start and Stop turn the GPU on and off, and nothing else.** The frontier models answer in both cases. A Start doesn't cut an answer off: a gateway that is current is left running.
- **A stopped GPU stays off.** Stop leaves a mark (`gpu-off` in the stack's directory), and while it is there the gateway doesn't wake the GPU by itself. Start, `vramless up`, or a message that the person sends in the app to the GPU's model turns it on.
- **A terminal's gateway is the terminal's.** One that `vramless up` started in a terminal goes on after the app closes, since an editor may be using it, and `vramless down` stops it. `gateway-app` in the stack's directory says whose it is. A team's is left alone too: starting it would connect the person to the team again.
- **A setup without a GPU** runs `vramless up` when it is saved in the app: the frontier model needs the key and the gateway too.

**Why.** Stop removed the gateway, and Start brought it back only after AWS was prepared. A message sent meanwhile got "ECONNREFUSED", while the GPU card said that the frontier model answers. And closing the app left a gateway running that nobody used.

## D55: The model that answers is told its own name

**Decision** (2026-12-29). When a frontier model answers in the GPU's place, the gateway puts that model's name and ID in the part of opencode's system prompt called "Your Model". The rest of the request stays as it is, also what the person quotes.

**Why.** opencode writes the name of the model it asked for. Amazon Ergo 1.0 read that it was Muse Glimmer, and said so when asked. The app and `X-Vramless-Backend` had it right, but the person had reason to doubt them.

## D56: Each model has its own efforts

**Decision** (2026-12-29).

- **The catalog lists the reasoning efforts each model takes** (`efforts`), from its Bedrock card, vLLM's recipe or Strata's source. Muse Glimmer takes low to xhigh, Qwen4 low, high and xhigh (and none with vLLM), Claude low to max, and Kimi none to max.
- **opencode gets them as the model's variants**, so its own menu and the app's show the same ones. "Default" sends none: the model decides.
- **Ergo's effort is fixed.** Its card says that it takes low to max and thinks as much with each. The app says "Fixed effort" there, rather than show a choice that does nothing or no word at all.
- **The gateway leaves out an effort that the answering model doesn't have.** The request can carry the GPU model's, or come from an older config.
- **Claude gets its effort** through Converse, as `output_config.effort`.

**Why.** opencode makes up low, medium and high for a model whose config lists none. Qwen4's chat template fails on medium, which was also the app's default, and Muse Glimmer's highest effort couldn't be chosen.

**Known limits.** Checked in the documents and with a pretend model, not yet on a GPU or with Claude on Bedrock. opencode's config changes at the next `up` or Start.

## D57: Build and Plan have a model each, and the box shows the one that is chosen

**Decision** (2026-12-29).

- **Each mode has its own model.** What the person chooses in Plan is for Plan, and in Build for Build, in a task and for new tasks (`plan` next to `model` in the preferences). Without a choice, the frontier model of the hybrid mode plans in the GPU's place, and without hybrid mode the same model does both. A change of the hybrid mode goes before an older choice for Plan, wherever it was made, and reaches the tasks that are in Plan already: each choice keeps the hybrid setting it was made under (`plan_at` in the preferences, `planner` in a task's metadata, 2026-12-30).
- **The message box names the chosen model**, and next to it who answers for now while the GPU isn't ready.
- **Settings saved while the GPU is off reach opencode and the gateway at once**, not only at the next Start: opencode's config is written and both start again, opencode once no task is working. Settings saved during a start are applied when it ends.
- **The effort is chosen under the message box only.** The settings no longer have it.
- **A conversation reads like a chat:** the person's messages on the right, everything of the agent on the left.

**Why.** While the GPU was off the box named the fallback in both modes, so Plan and Build looked the same and nothing said that a message would start the GPU. With hybrid mode on, a frontier model chosen for Build was silently replaced by the GPU's. And hybrid mode turned on while the GPU was off named a model that opencode didn't have yet.

## D58: The app uses the computer's own fonts

**Decision** (2026-12-29). The app's text is in San Francisco on macOS, Segoe UI on Windows and the desktop's font on Linux, as in VS Code, and its code in SF Mono, Consolas or the desktop's. Text is 13 px, as in VS Code, and a little less bright. The mockup's Geist fonts are no longer in the app. The person's messages are a pale, slightly gray blue with a faint glow.

**Why.** The person asked for the font of VS Code, and for smaller and lighter text. The app now looks a little different on each system, as other programs do there.

## D59: The GPU models read pictures

**Decision.** Qwen4 and Muse Glimmer 1.5 are started with their picture reader on every tier, without video (2026-12-30). In the catalog such a model says `images: true`. Until now they were started for text only.

**Why.** Both models were made to read pictures, and a screenshot is often the shortest way to say what is wrong with a page. Text only was chosen to leave the GPU's memory to the context. On vLLM the reader is small: 0.83 GiB for Qwen4 and 1.61 GiB for Glimmer, summed from the weight files at the pinned revisions. vLLM's recipe for Glimmer runs the reader next to the drafter on an RTX 5090, which is a Blackwell GPU with 32 GB like the Premium tier's (recipes.vllm.ai/meta-models/Muse-Glimmer-1.5-30B, read 2026-12-30). Strata reads pictures on the CPU (`VISION=cpu`): it takes seconds rather than less than one, and the model keeps the whole GPU, as it was measured.

**Known limits.** Not run on a GPU yet: the speeds and contexts in `bench/results/` are from text-only starts, and Glimmer at 1M on the Premium tier has the least memory to spare. A team's GPU reads pictures after `vramless up --team-update`. While the GPU is off, Amazon Ergo answers and can't see them: the app says so before the message is sent.

**Turned down.** Video (it takes more memory, and few tasks need it). Strata's reader on the GPU (it takes memory from the context on a 24 GB card). A switch in Settings (one more thing to understand, for a gigabyte).

---

## D60: The app updates itself

**Decision.** When there is a new release, the app that came from the disk image on macOS or from the setup program on Windows installs it in one click and opens again (2026-12-30). Every other copy gets a link to the release's page, as before.

**Why.** Downloading an installer by hand every time is a reason to stay on an old version. The app downloads the same installer that a person would, from the same GitHub release, and refuses it when its SHA-256 isn't the one in the release's `checksums.txt`. On macOS it also checks the bundle's signature, and once a release is signed with a Developer ID, only one signed by the same team replaces it. The new version must start and say its own number before the old one makes room. Nothing is installed without the click, and the restart waits for a click too while a task works or a message is half written.

**Known limits.** The checksums come from the same place as the installer: they catch a broken download, not a stolen GitHub account. macOS may refuse to let an app that isn't notarized replace itself; the installed app then stays as it was, and the row links to the page.

**Turned down.** Installing by itself (it would restart under the person's hands). A framework such as Sparkle (a second binary to sign, on one system out of three). Updating Linux packages (that needs the administrator's password, and the package manager's say).

---

## D61: A daily limit that warns, or stops

**Decision.** Settings can hold a limit in dollars a day, off by default. At the limit the app says so, or, when the person chose that, also stops the GPU and the tasks whose model is on the AWS bill, and holds back new messages to them until the person presses **Go on today** (2026-12-30).

**Why.** The fear of a forgotten bill is what keeps people from renting a GPU, and AWS's own budgets report hours later. Stopping by default would cut off work that someone is waiting for.

**Known limits.** The app watches only while it is open; the idle timeout and `max_uptime` protect the rest of the time. A day is a UTC day, as in `vramless cost`. The amount is Vramless's own estimate, and when a price isn't known there is no amount to compare. It can go a little over, by what costs money between two looks. It isn't offered on a team's stack, whose GPU isn't one person's to stop.

---

## D62: Copies of settled tasks are removed on request

**Decision.** Settings shows what the copies of settled tasks take on the disk, with a button that removes them (2026-12-30). A copy with changes that aren't committed, or with commits on no branch, stays, and the app says why. A task that is taken up again gets its copy back, on its branch.

**Why.** Each copy holds the project's installed packages too, so they add up. `git worktree remove` keeps the branch, so nothing that git knows is lost, and a small file beside the copy says how to make it again. Files that git ignores go with it, and the row says so.

**Turned down.** Removing them when a task is settled (settling must stay without a second thought, and a file that git ignores may matter).

---

## D63: Undo, pictures and links in a conversation

**Decision.** (2026-12-30) **Undo** on one of the person's messages takes the conversation and the files back to before it, with opencode's own snapshots. A picture goes to a model that reads them, and the app says so before sending when the chosen one doesn't. A link in an answer opens in the browser, whatever page it is. A picture in an answer is shown as its link.

**Why.** Undo makes it safe to let an agent try. An answer is the model's text, which a web page or a file it read may have shaped: loading a picture it names would tell that server about the person, so the page's policy blocks it. A link needs a click, and its address is shown.

**`#` names a pull request** (2026-12-30), from a list of the project's latest 500. The agent is told its number, title, state, branches and address in a note, not its text, which someone else may have written: it reads that itself with `gh`, a command that asks first unless the person allowed it. Everywhere in the app green is open, gray a draft, and purple closed, merged or not.

**Known limit.** Undo restores files. What a command did elsewhere (a push, a database, a package) stays done.

## D64: Skills

**Decision.** (2026-12-30) The app uses opencode's own skills: folders with a `SKILL.md`, in a project (`.claude`, `.opencode`, `.agents`) or in the person's home. The agent reads one by itself when its description fits the task, and `/` in the message box asks for one. The Skills page lists them, writes a new one and adds the ones in a folder. The app writes only to `~/.agents/skills`.

**Why.** It is the format that Claude Code, Codex and opencode share, so what the person already has works at once, and what they make here works elsewhere. opencode finds a new file without a restart.

- **A skill that isn't committed** isn't in the task's own copy (D42), and opencode refuses it. The app then sends the agent its text, with the folder it is in.
- **The skills that come with opencode** are about opencode itself, so `/` doesn't offer them.
- **Adding a folder** copies files and no links, up to 500 files and 20 MB, and never replaces a skill that is there.
- **Showing a skill** opens the file manager at its file, never the file or its folder: macOS would run a folder named like an app.

**Known limit.** A skill is instructions the agent follows, and one from the internet or from a repository can ask for anything. Commands still need the person's approval unless they chose full access.

---

## D65: v1.0.0 is the app, solid for one person or a small team

**Decision.** (2026-12-30) The desktop app comes out as v0.6.0. v1.0.0 is when someone who isn't the author installs it on macOS, Windows or Linux, signs in and finishes a task without help. Scale mode (D26) moves to a version after it.

**Why.** A 1.0 tells people that they can rely on it. The app has everything one person needs, but nobody else has installed it, its installers aren't signed, and it has never updated from one real release to the next. v0.6.x is for that. Scale mode is for a department, and the people Vramless is for today don't need it.

**Turned down.** Calling the first release of the app v1.0.0 (its live checks are open). Waiting for scale mode (it says nothing about whether the app is ready).

## D66: The app finds the account's team and offers to join it

**Decision.** (2026-12-30)
- **It looks by itself.** Once AWS is connected, the app looks for a team in every region Vramless has GPUs in, while the person is at the steps in between. The GPU step then opens on "Join your team", next to "Your own GPU". It only reads.
- **What a member chooses is theirs.** The context they reserve, the name teammates see, and their frontier model: fallback, hybrid, both or neither. The model, the region and the idle time are the team's, and still change only with `vramless up --team-update`.
- **One window, one GPU.** The app is on the team's stack or on the person's own, and `~/.vramless/app-stack` remembers which. Moving to the team turns the person's own GPU off. Moving back disconnects them from the team, and the membership stays.
- **Connected means the app is open.** Closing the window frees the place for teammates, and opening it takes it again, unless the GPU filled up meanwhile, which the card says. After Disconnect the app doesn't connect by itself.
- **The Team GPU is always a team's.** Choosing it in the app makes a team that others in the account can join, not a big GPU for one person.
- **A colleague's own GPU is left alone.** When the account already has a GPU for one person under the default name, the app asks whose it is, as `init` does.

**Why.** Someone whose colleagues had a team wasn't told, and the app offered to rent a second big GPU or stopped with an error from the terminal's world. Only `vramless init` knew about teams. The look at AWS takes a moment, so it runs before it is needed.

**Turned down.** Joining by default without asking (it shares a GPU and a name with others). Showing the team's GPU and one's own at the same time (opencode has one provider named vramless, and one gateway is what the card can explain). Changing the team's GPU in the app (it turns the GPU off for everyone).

## D67: The person's own accounts, through opencode

**Decision.** (2026-12-30) The app connects the Claude, OpenAI, Google and GitHub Copilot accounts that a person has, and takes an API key for xAI, Mistral and DeepSeek. The sign-in and the requests are opencode's, or for Claude those of Claude Code itself. Vramless makes no request to these services of its own, and its gateway stays out of it.
- **Vramless never keeps the secret.** A sign-in stays in opencode's or Claude Code's own store. A pasted API key passes through the app's local server once, to opencode's store, and is never logged or written by Vramless. These keys aren't in SSM, since they must work without AWS: `CLAUDE.md` gets that exception with Phase 11G.
- **The app says where the code goes.** These models are outside the person's cloud. They are never the fallback, and a new task starts on one only if the person chose it or has no other model. Each account has a heading of its own in the model menu, since people look for "Claude" and not for the program that reaches it.

**Why.** People already pay for these plans, and T3 Code and opencode let them use them. An app that can't would be a second app next to the first.

**Checked on 2026-12-30,** with opencode 2.6.7 and Claude Code 2.1.358 on Windows. opencode lists a sign-in for each of them. Connected to Claude Code's own sign-in, Claude Haiku answered in the released app's window without a change to it.

**What each service allows,** read the same day:
- **Claude.** Anthropic lets a person sign in to the unmodified Claude Code with their own plan. It doesn't let another product offer a claude.ai login "unless previously approved". opencode runs the real Claude Code, and its authors say that Anthropic gave them permission; Anthropic hasn't said so in public, and nothing says that it covers an app built on opencode. D72 says what the app does about that.
- **Gemini.** Google forbids using Gemini CLI's sign-in from other software, and that sign-in no longer takes the free, Pro and Ultra plans. opencode offers a Google AI Ultra plan as a pilot, whose prompts Google may read and train on, or an API key. The pilot is for [seven listed apps](https://aistudio.google.com/docs/google-ai-plan-in-other-apps), opencode among them and Vramless not, and ends on 2027-01-09. Google's way for any other app is to run Antigravity, unmodified, over the Agent Client Protocol: its [terms](https://antigravity.google/terms) allow "wrapping it with a third-party user interface", and forbid using its sign-in outside of it. opencode can't do that, so it would be an agent of its own in the app. D76 does so. Until then the app took only a key: a person who uses the plan in an app that isn't listed can lose it.
- **ChatGPT and GitHub Copilot** have a sign-in in opencode for the person's plan.

**Known limit.** Claude through opencode uses opencode's tools and permissions. It reads `AGENTS.md` and opencode's skills, not the hooks, MCP servers or memory of Claude Code. (Corrected 2026-12-31: this said that it doesn't read `CLAUDE.md`. It does, when there is no `AGENTS.md`; see D93.)

**Turned down.** Running Claude Code, Codex, Gemini CLI and Copilot CLI as agents of their own, as T3 Code does: four sets of tools, permissions and histories in one window, where opencode has one. It can come later through the Agent Client Protocol, which has an adapter or a mode for each. Copying a plan's token into Vramless: the services forbid it, and it is a secret to keep.

## D68: The person's own hardware is a place like AWS

**Decision.** (2026-12-30) The first run and the settings offer the person's own hardware before a GPU in AWS. Vramless finds a model server that runs there and uses it. It doesn't install, start or tune one. The choice is in the app's preferences, not in `config.yaml`: it belongs to this computer, and there may be no stack.

**Why.** Someone with a good graphics card needs the app, not a rented GPU, and the app without AWS is the shortest way to try Vramless. Model servers differ by card, driver and system, and people who have one have chosen it.

**Turned down.** Sending local requests through the gateway: it would add usage counts and a fallback, but needs a stack today. Shipping a model server of our own: a second product to support.

## D69: One model leads, others help

**Decision.** (2026-12-30) A person can name the model that subagents run on. The app gives opencode one more subagent, `helper`, on that model. The model of the task decides when to use it.

**Why.** A strong model is good at splitting work and checking it, and a local one does the edits for free. People do this by hand already, with one agent in a terminal that starts others.

**Checked on 2026-12-30,** opencode 2.6.7: Claude Haiku, on a Claude plan, gave a job to a subagent on an OpenAI-compatible server on the same computer, waited for it and used its answer. The server was a scripted one, so this says nothing about how well a local model does the work.

## D70: The window can be on another computer

**Decision.** (2026-12-30) `vramless host` runs the app's server without a window, and a paired computer shows it. The laptop's window talks to the laptop's own server, which talks to the host over TLS with a key on both sides.
- **Paired means trusted with everything.** Whoever has a paired computer can run any command on the host, as with SSH. So it is off by default, pairing starts at the host, only the host can let another computer in, and either side can end it.
- **Private networks only.** The host never listens on a public address. Away from home a private network such as Tailscale does that part.
- **The key is a file** for its owner only, as SSH's is: the exception to "secrets never go in files", since the host must start without anyone there. `CLAUDE.md` has it.

**Why.** The app is already a page and a server, so the server can be elsewhere. The desktop has the graphics card, the projects and the power supply. The laptop has the person.

**Turned down.** Opening the server's port as it is: its checks are for one computer, and a cookie over plain HTTP can be read by others on the network. A relay of ours: code would pass through a server of the maker's. SSH as the way in: Windows desktops rarely run it, and setting it up is what the app should spare people. A short code of six digits: a computer in the middle could try them all.

## D71: Homebrew first on a Mac

**Decision.** (2026-12-30) The site, the README and the docs give Mac users the Homebrew command first. The disk image comes second, with the steps that macOS then asks for. It stays on every release: the cask installs it, and some people don't have Homebrew.

**Why.** The app isn't notarized, so macOS blocks a downloaded copy, and its message has no button that opens it. The cask removes the mark that macOS checks (`com.apple.quarantine`), so the app opens at once. This costs nothing, where notarization needs a paid Apple account.

**Turned down.** Homebrew only: a person without it would have to install it first, in a terminal. Homebrew's own list of casks, as other apps use: it needs a signed app.

## D72: One button for Claude, which also installs Claude Code

**Decision.** (2026-12-30) Connect does everything: without Claude Code the app installs it, then Claude Code opens its own sign-in on Anthropic's page, and opencode uses it. This replaces D67's wait for Anthropic's answer before a release.
- **The install is Anthropic's.** The app takes the same steps as `claude.ai/install.sh`: the stable release from `downloads.claude.ai`, checked against that release's manifest, which then installs itself in the person's home (`~/.local`). It isn't pinned and doesn't go to `~/.vramless/tools`, unlike opencode and `gh` (D45), since it is the person's program and keeps itself up to date.
- **Nothing in it is changed.** The app never reads, copies or passes on its sign-in.

**Why.** Installing a program first and coming back is where people stop. [T3 Code](https://github.com/pingdotgg/t3code/blob/main/docs/user/providers-claude.md) has the same button: it installs Claude Code with Anthropic's installer and starts Claude Code's own sign-in. Anthropic's [terms](https://code.claude.com/docs/en/legal-and-compliance) say that they don't prevent "an end user from signing in to the unmodified Claude Code binary with their own Claude subscription", and let products run it when it is unmodified and each person uses their own account.

**Known limit.** The same page doesn't let other developers offer a Claude.ai login in their own apps. That this button isn't one, because the sign-in is Claude Code's, is our reading and not Anthropic's word. And Vramless isn't quite T3 Code: there Claude Code is the whole agent, while opencode uses it for the model and brings its own tools. If Anthropic objects, the plan's button goes and the API key stays.

**Turned down.** Asking people to install it and sign in, in a terminal: the app is for people who don't want one. Running `install.sh` itself: it needs a shell and shows no progress.

## D73: How two computers find and keep each other

**Decision.** (2026-12-30) What D70 left open, settled while building it.
- **One fixed port, 47821,** on the host's private addresses. A person types an address and nothing more, and a firewall rule stays right after a restart. The app itself keeps its free port on 127.0.0.1.
- **The laptop keeps every address of the host** and tries them all at once: at home it finds the home network's, elsewhere the private network's.
- **While others may use a computer, the app there goes on after its window closes,** and an app opened again joins it. Two servers would be two opencodes on the same tasks. The switch in the settings says so.
- **Sign-ins.** The host may open a page on the laptop only for a sign-in that was started there, and only an `https` one. A sign-in that comes back to a port of the host (AWS, OpenRouter, Claude's and ChatGPT's) can't work from another computer, so it is done at the host. GitHub and Copilot use a code, which works from anywhere.
- **An older server makes room** for a newer app when nobody uses it. While a task works, the newer app shows the older server instead.

**Why.** Each keeps the person from having to know what runs where.

**Known limits.** The host has to be on and signed in: Vramless doesn't wake a computer. Windows and macOS each ask once about the network, and a "no" there looks like a computer that is off. A guest network that keeps its devices apart needs a private network such as Tailscale.

**Turned down.** Finding hosts by themselves (mDNS): it announces the computer to everyone on the network, and an address is typed once. A port that changes: it breaks the firewall's rule and the saved address.

## D74: An icon in the tray while others may use the computer

**Decision.** (2026-12-30) While the switch is on, the app has its icon in the tray: next to the clock on Windows, in the menu bar on a Mac. The menu says which computers are connected, opens the window and turns the switch off. With the switch off there is no icon.

**Why.** A paired computer can run any command here, and the app goes on without a window. Something on the screen should say so, and end it in two clicks.

- **It is the app's normal icon** on every system, also on a Mac, where most are of one colour: people look for the icon they know.
- **Turn off cuts no task off.** If one works and no window is open, a window opens first.
- **On macOS and Linux `vramless-window` draws it,** in a process of its own, as it does the window (D43). On a Mac it counts as the running app, so opening Vramless again asks it for the window.

**Known limits.** On Linux it needs `libayatana-appindicator3`, which Ubuntu has, and a desktop with a tray: GNOME needs an extension. Without them everything else works.

**Turned down.** An icon that is always there: with the switch off nothing runs once the window is closed.

---

## D75: Working without a GPU is a choice of the app, not of the stack

**Decision.** (2026-12-30) "Use no GPU" in the settings is a preference of the app on this computer (`no_gpu`). The stack in `config.yaml` and in AWS stays as it is, unused, unless the person deletes it in the same dialog. The first screen asks what should answer the tasks, and AWS is one of three answers.

**Why.** A person who bought better hardware, or has an AI account, shouldn't need AWS to stop using AWS. Changing the stack runs `vramless init`, which checks the account, and needs a frontier model there.

- **Going back is one button,** since nothing was taken apart. AWS bills the storage of the model's files meanwhile, which the dialog says.
- **New tasks go to the person's own hardware first,** then to an AI account: the code stays with them when it can. A model they chose themselves goes before both.
- **A GPU that is on is still shown,** with Stop: AWS bills it, whatever the app was told. Signed out of AWS the app can't turn it off, and says that its idle time will.
- **The frontier models of the stack go too.** They answer through its gateway, with its key. A frontier model alone is the stack without a GPU (Phase 10D). The same dialog offers it.

**Turned down.** Setting `gpu: "off"` in the stack: it is another product, frontier models billed by AWS, and going back would mean setting the GPU up again. Hiding AWS until someone looks for it: a GPU of one's own is still what Vramless does that others don't.

## D76: A Google account works through Antigravity, beside opencode

**Decision.** (2026-12-30) To use a Google account's plan, the app installs Google's Antigravity, lets it sign the person in, and runs it for the tasks on its models. The other tasks stay opencode's. The window is the same for both. This is the agent of its own that D67 left for later, for the one service that allows nothing else.

**Why.** People have a Gemini plan and don't want to pay for an API key on top. opencode can't use that plan for an app that isn't on Google's list. Google's [terms](https://antigravity.google/terms) for Antigravity (clause 6) allow "wrapping it with a third-party user interface" over the Agent Client Protocol. They forbid using its sign-in outside of it, and using it as a bare model behind another agent. So it has to be the whole agent of a task, not a model in opencode.

- **Vramless never sees the sign-in.** `agy login` opens Google's page and keeps the result. The app asks `agy login --status` for yes or no, and reads none of its files. It says that it is `vramless`, and doesn't pass as another program.
- **The install is Google's,** as Claude Code's is Anthropic's (D72): the steps of its `install.sh`, checked against Google's own list of sums, into the person's home. It keeps itself up to date.
- **It speaks as opencode does.** The app's server turns Antigravity's messages into opencode's calls and events, so the window has one way to show a task. A task's id says whose it is.
- **A task stays with the agent it began with.** Each agent keeps the conversation in its own form. Moving one would lose what it read and did, without saying so.
- **The app's permissions decide first,** and "always" is kept by Vramless for that exact command in that task. The app never picks Antigravity's own "always allow", which would change what it may do outside the app too. What the person allowed in Antigravity's own settings isn't asked here either.
- **What Google does with the code is said before the sign-in.** Its terms let it use what is sent to improve its products, and people there may read it. That is unlike Bedrock and a GPU of one's own, so the dialog and the docs say it.

**Known limits.** Antigravity's protocol has no undo and no way to shorten a conversation, so these tasks have neither. Helpers (D69) are opencode's. How much of the plan is left isn't shown. Antigravity has been run without an account only: a real one is a live check.

**Turned down.** Passing Antigravity's models on to opencode through a local endpoint: it would keep one agent, and the terms forbid it. Doing the same for Claude Code, Codex and Copilot now: their plans work through opencode, with one set of tools and permissions. The protocol's client is there if that changes. A separate window or tab for Antigravity: people look for their task, not for the agent under it.

## D77: On a Mac, the logo first and then a window that is ready

**Decision.** (2026-12-30) Vramless.app shows its logo by itself in the middle of the screen while it starts. The window comes when the app's page is in it. Before, the window came first, with a page of its own that showed the logo until the app's was there.

**Why.** macOS runs a window and the engine that draws its page on one thread. Starting the engine stops that thread, and whoever pointed at the window got the spinning cursor. The page with the logo was the second cause: its glow was redrawn all the time, and going to full screen meanwhile waited for it. An empty window and one without that page never did, on the same computers.

- **The logo isn't a window one can point at.** It has no edges and lets clicks through. macOS moves it by itself, so it keeps moving while the thread is busy, and it stays still for people who ask for less motion.
- **A page that doesn't come doesn't hide the app.** After a while the window comes anyway, so that it can be closed.
- **CI opens the window, puts it in full screen at once and measures how long it didn't answer.** It fails above a limit.

**Turned down.** The window at once, with the engine started in small steps: the stops were shorter, and full screen still stuttered. Starting Vramless at login to have the engine ready: people didn't ask for a program that always runs.

---

## D78: A new task is written at the bottom of the window

**Decision.** (2026-12-30) The text box of the New task page is at the bottom, where a task has it. The title and the issues to start from are in the middle, above it. Before, the box was high on the page with the issues below it.

**Why.** The box stays at the same height when the task begins, instead of moving down as the message is sent. It is also where people know it from the chat of an editor. Its menus and lists open upward, as in a task.

---

## D79: Starting over deletes nothing, and deleting everything is a button of its own

**Decision.** (2026-12-30) The app's settings have "Start over", which goes through the first setup's steps again, and "Delete everything". The second one asks with yes and no. It then runs `vramless down --purge` for every stack in the config, and deletes the settings, the usage, the pairings and the stacks' folders on this computer.

**Why.** Going back to the first setup took a terminal and the names of files, and reinstalling the app doesn't do it. Two different wishes were behind it: to choose again, and to be rid of it all. One button for both would have to forget the settings and leave the GPU in AWS, where it costs money and the app no longer shows it.

- **AWS first.** The settings say what there is to delete. They go only once nothing is left there, so a failure can be tried again. It needs an AWS sign-in.
- **A team that others have joined stays.** The person leaves it. Alone in it, they delete it, since only they pay for it. A stack that has become a team's since is looked up, not assumed.
- **What isn't Vramless's stays:** the code, the tasks' copies, the conversations in opencode, and the sign-ins to AWS, GitHub and the AI accounts, which other programs use too.
- **Starting over asks before a GPU goes.** Someone who has one and chooses an AI account or their own hardware this time is asked whether to work without it (D75).
- **Not from another computer.** A paired one can't delete this one's.

## D80: A deleted GPU's settings go too, unless the person saves them

**Decision.** (2026-12-30) Deleting the GPU from AWS also takes its stack out of `config.yaml`. "Save my GPU settings" in the same dialog, off at first, keeps it. In both cases the settings then offer "Set up a GPU", not a saved one.

**Why.** After the deletion the app listed the GPU as "Saved, and not in AWS", with "Use it again". Someone who had just deleted it read that as a part that was left. The choice is quick to make again, and the setup shows what AWS has now.

- **AWS first,** as in D79: the settings go only once the deletion has ended well.
- **A yes is asked once.** When AWS needs a sign-in first, the deletion goes on by itself afterwards. `vramless down` refuses a stack that is deployed in another account than the one signed in to. "Delete everything" does ask again: it takes in stacks that this computer has no record of in AWS, where nothing would notice another account.

## D81: The gateway says when the AWS sign-in has ended, and goes on by itself

**Decision.** (2026-12-30) When AWS refuses the gateway's credentials, or the SDK can't get any, the gateway logs it once as an error with the command that fixes it, and answers what needs AWS with 503, code `aws_sign_in` and the same words. It goes on after the sign-in, without a restart. `vramless up` doesn't warn that a sign-in will end soon.

**Why.** Company and console sign-ins end after some hours (issue #11). The gateway then went on but couldn't wake the GPU, its log had only a 403, and a request waited for `wait_timeout` or was told that the GPU was being started.

- **503, not 401.** opencode shows the message of a 503 and tries again until it works, so the task goes on once the person has signed in. A 401 ends the task.
- **One place notices it.** Every AWS call of the gateway goes through one check (`awsx.Clients.Watch`), so the parts that ask AWS on their own don't each log it. Calls overlap, so one that began before the last change is left out: a refused call can end just after the person has signed in. A missing permission, a wrong clock, being offline and a failure on AWS's side are not an ended sign-in.
- **Refused keys are renewed at once, and the call made once more.** The SDK alone keeps refused keys for a minute or more after it failed to renew them. That would delay the way back, and report an ended sign-in when a computer only woke before its network.
- **A gateway that starts signed out listens anyway,** as after a restart of the computer. It can't read its API key from SSM then, so it checks none and answers only with why. The answer names the AWS profile, nothing else.
- **No warning ahead of time.** How long a sign-in lasts is the company's choice, and what the computer stores doesn't always say when it ends. A warning at each `up` would soon be ignored, and the end now costs one sign-in and no work.
- **No long-lived keys for the gateway,** as before. Access keys that are written in the profile by hand are read when the gateway starts, so new ones need it started again.

## D82: One dark look, and a dark logo

**Decision.** (2026-12-31) The app, its setup, the website and the icons share one look: black, hairlines, gray text, and white for what is chosen, done or pressed next. The logo is a near-black tile with the white V, and a faint blue light at its foot. The same light lies behind the app's views, its setup and the website's pages, strong enough to be seen at once: it is what makes them Vramless. Nothing else is blue for looks.

**Why.** The setup had the website's glow, glass and shadows on every part, more style than content. In black and white it was calmer, and the person asked for the same everywhere. This takes the place of the blue in D47: the line around the main buttons, the light on what runs, and the person's messages.

- **Color is for meaning, and for others' logos.** An error is red, a diff red and green, and the GPU and a pull request have the colors of their state. The logos of the models and services keep their own.
- **The main button is a white line in the app, not a block,** as before in blue. On the website, where it is the one thing to press, it is filled.
- **The website keeps its light mode,** in the same grays. Dark is still what a visitor sees first.
- **The CLI's headline stays blue** in a terminal, and so in the website's pictures of one.

- **The macOS notification helper has the new icon too.** Its bundle was signed again on a Mac, one of GitHub's, with the steps of `internal/notify/macos/README.md`.

## D83: A model server is found and used as it runs, with nothing to confirm

**Decision.** (2026-12-31) Vramless asks every port of this computer that a program listens on whether it has the OpenAI API, and reads the context from the server itself. The only server there is used at once. The person is asked for something only when there are several servers, or none.

**Why.** The app looked on four ports, and asked the person to check a context that the server knows. Most people don't remember it, and one that is too large makes long tasks fail.

- **Any engine, without a list of them.** The context isn't part of the OpenAI API, and every engine puts it somewhere else. Vramless reads the places they use (`/v1/models`, `/props`, `/health`, `/server_info`, `/v1/model`, `/info`, and LM Studio's and Ollama's own) and searches them for the names they use. That covers llama.cpp, Strata, Basalt, Radiance, vLLM, SGLang, TabbyAPI, KoboldCpp, LM Studio and Ollama, read from their source or documentation, and others that use the same names.
- **The context it runs with, never the one the model could take.** Names such as `n_ctx_train` and `max_context_length` aren't read. When a server names none, Vramless takes 32K, and **Change** lets the person set it. That is the only case.
- **The server's word goes before what was saved.** It is asked again when the app starts and when the person comes back to it. A server that was started again with another context, model or port is followed; on another port only with the same model. One that is off changes nothing.
- **Nothing is loaded by asking.** A model that isn't loaded has no context yet, so it has the 32K until it runs.
- **Only this computer is searched,** and each paired one searches itself (D84). For any other the person gives the address. A search of the network would look like an attack.

**Turned down.** Setting the context for the server: it is the person's, and they chose what fits their card.

## D84: A paired computer's model answers for the projects here

**Decision.** (2026-12-31) A laptop can use the model of a paired desktop for its own projects. The agents, the code, git and the terminal stay on the laptop, and only the model's requests go to the desktop, over the line of D70. Until now a paired computer was used whole: its projects, its terminal and its models.

**Why.** The graphics card is on the desktop, but the work often isn't. Without this the person had to open their model server to the whole network and type its address.

- **It is found like a local one.** "Find it" also asks the paired computers, and each searches itself. The model server stays on 127.0.0.1 there, with no port to open.
- **After pairing the person chooses:** use its model here, or work there. Pairing from "Your own hardware" uses the model at once, since that is what they were looking for.
- **The laptop's app is in between.** opencode asks the app on its own computer, with a key made at each start, and the app passes the request on. opencode never gets the pairing's key.
- **The desktop only passes requests to its own model servers:** those on itself, or the one its person chose. It never lends a model that it borrows, so two computers can't ask each other in a circle.
- **When the desktop is off** the task says so by name. Nothing else answers in its place: the person chose where their code goes. Starting the app doesn't wait for the desktop.

**Known limits.** Both computers need a Vramless with this. One model server is used at a time, as before.

**Turned down.** Telling people to open their model server to the network: most servers have no key, so everyone on the network could use them. Sending the requests through the desktop's opencode: it would need the laptop's files.

## D85: One sidebar for all paired computers, and no accounts

**Decision.** (2026-12-31) The sidebar lists the projects and tasks of every paired computer, each under the computer's name. Opening one shows it where it is: the agents, the files and the terminal stay on the computer that has them. This replaces the menu that switched the whole window from one computer to another. There is no Vramless account and no sign-in with Google for this.

**Why.** Someone with a laptop and a desktop thinks of a project, not of the computer it is on. Pairing (D70) already says which computers are the person's, and the line between them is encrypted. An account would need a server of the maker's that knows who has which projects, which is what Vramless promises not to have.

- **Nothing is copied.** A project belongs to the computer it is on. Code goes from one to the other with git, as it does without Vramless.
- **The page still shows one computer at a time,** and is loaded again for another one. Everything on it, from the model menu to the settings, is then that computer's, with no call that could reach the wrong one. What was being typed, the terminals and the sidebar are kept over that, in the window itself.
- **Each computer sums itself up** in one answer: its projects, and its tasks with their title, state and model. The window asks each one on its own, so a computer that is off holds up no other.
- **A message goes out first.** The window changes to another computer only once a message that was sent has reached its agent.

**Known limits.** The settled tasks, the pull requests and the changed lines are only those of the computer on the page. A computer with an older Vramless has its name in the sidebar and no projects. A task that makes its first branch asks for it while its computer isn't on the page.

**Turned down.** An account with a server: it costs money, holds people's data and adds a sign-in, for something that pairing does already. It is worth another look for teams, or for reaching a computer without a private network. Copying the projects between computers: two agents would change two copies, and someone has to merge them, which is git's work. One page that talks to several computers at once: every call would need the right computer, and one mistake runs a command on the wrong one.

## D86: The work of a subagent, and deleting a settled task

**Decision.** (2026-12-31) The panel next to a task has a third part, Subagents: all of them, and the work of each, as it happens. A settled task can be deleted, with a small bin next to the button that takes it up again.

**Why.** With helpers (D69) much of the work is done by subagents, and all the app showed was their names. Settled tasks only ever added up.

- **It is the subagent's own session,** drawn like a task's: what it was given, its commands with their output, and its answer. It is read only. Its changes are among the task's. Its questions are asked where the task's are, with its name, and under its work too.
- **The box at the top right leads there,** and so does the subagent's line in the conversation. The box also has the issue that the task started from.
- **Each one says whose model it runs on** (2027-01-01): the company's logo and the model's name, in small under its line, in the box, the panel and the conversation. It used to be said only when it wasn't the task's model, so nothing there could also mean that nobody knew.
- **Deleting is for settled tasks only, and asks first.** The conversation, those of its subagents and the task's copy of the project go. Its branch and its pull request stay: they are git's.
- **Work that is only in the copy is said before it goes.** With changes that aren't committed, or commits on no branch, nothing is deleted until the person agrees to that too.

**Turned down.** Writing to a subagent: its task gives it its work, and would not know what else it was told. A bin on tasks that aren't settled: one slip would cost work that goes on.

## D87: `/delegate`, a skill that comes with the app

**Decision.** (2026-12-31) The app brings a skill named `delegate`. With `/delegate` in a message, the task's model plans the work, gives the pieces to helpers (D69), reads what they changed, runs the checks itself, and sends back what is wrong.

**Why.** With a model named for Helpers, the task's model decides alone when to use one, and nothing says how to lead it. A strong model that leads and a smaller one on the person's own hardware that writes is what Helpers are for. How to do that well takes a page of instructions that nobody should have to write first.

- **It names no model.** It says `helper`, and the person chooses in the settings what that is: a model on their own hardware, their GPU in AWS, or one of an account.
- **It is only used when asked for.** The skill's description says so. Without `/delegate` a task works as before.
- **A model for Helpers has to be chosen.** Without one the app asks for it, and the message waits in its box. Otherwise the helpers would run on the task's own model, which is the opposite of what the person asked for.
- **It isn't among the person's files.** It is in `~/.vramless/skills`, written again at each start, and opencode in the terminal doesn't have it. The Skills page lists it under "From Vramless".
- **One of the person's with that name goes first.** opencode would take the app's instead of theirs, so the app doesn't offer its own then.
- **The helpers' model is shown** next to each of them when it isn't the task's.

**Known limits.** Antigravity's tasks have no helpers. A person whose opencode settings are given with comments in `OPENCODE_CONFIG_CONTENT` gets neither Helpers nor this skill. Whether it saves some of a subscription's limit isn't measured, so nothing says that it does.

**Turned down.** Instructions in every task: they would cost context where nobody delegates. A mode next to Build and Plan: a third button for something that a word in the message does. A copy in `~/.agents/skills`: it would show up in other agents, which have no helpers.

## D88: OpenRouter in the app, without AWS

**Decision.** (2026-12-31) A person can connect OpenRouter in the app with a key, in the first run or under AI accounts. opencode keeps the key (D67) and runs the tasks. Its requests to OpenRouter go through the app's own local server, which sets `provider.zdr` and `provider.data_collection: "deny"` on each one and passes on no header that names an app. The app offers a few models first, with what they cost, and lists only models that a provider takes with zero data retention.

**Why.** People who pay for a plan run into its limit, and many have no graphics card that runs a useful model. OpenRouter answers then, for what they use. The first run offers it as a way of its own, and to those with a plan as what comes after it.

- **Why through the app.** The settings that opencode gets with the start can ask for zero retention, but a project's own `opencode.json` goes before them, and opencode adds headers that name it. In the app's server the rule can't be replaced. A project that sets its own OpenRouter headers drops the key that the app's server asks for, and its requests fail rather than go elsewhere. A project that sets another address for OpenRouter goes around Vramless, as any setting of opencode's own can.
- **The key.** It is on each request that passes through, on this computer, and Vramless neither keeps nor logs it.
- **Off until connected.** opencode lists OpenRouter's models without a key, so Vramless turns that provider off until one is there.
- **The proposed models** are the most capable and the most used of OpenRouter's that take tool calls with zero retention, on the day they were chosen. Their prices are read from OpenRouter's public list when they are shown, never written down here.

**Turned down.** The settings alone: a project's file undoes them. The stack's OpenRouter backend (Phase 10A): it needs AWS, where the key is kept. A browser sign-in for the key: opencode takes a key only.

## D89: A plan's limit, and what is used of it

**Decision.** (2026-12-31) When a model that a plan pays for refuses because the plan is used up, the task says so above its box, with when it is back where the service says it. It offers to go on with an OpenRouter model, to choose another one, or to wait. It never switches by itself. For Claude's plan the app also shows the share used of the session and of the week, on the Usage page and on the card at the bottom left.

**Why.** At a limit a task just stops with a service's error. The person decides whether to pay for more, so the app asks.

- **What "used up" is.** opencode's `provider.quota`. A service that is only busy is tried again, as before.
- **Claude Code says its usage** when asked through its own protocol, with no message, so no model answers and nothing is used. Claude Code reads it with its own sign-in, which Vramless never sees. The person's hooks don't run for this.
- **The other services** tell it to their own programs only. Reading it would mean taking their sign-ins, so the app links to their page instead.
- **The task goes on** with the message "Go on where you stopped.", which the person sees. The model is that task's alone, and new tasks keep theirs.

**Turned down.** Switching by itself: it would spend money nobody agreed to. Reading a plan's usage with its stored sign-in.

## D90: An eval scores only what the model did

**Decision.** (2026-12-31) In Phase 16's evals, a miss is the model's or it isn't a result:

- **A server in trouble is never scored.** A status of 408, 429 or 5xx, an answer that breaks off (streamed or whole), or no answer: the request is sent again after a wait, or the coding attempt starts over in a new container. The waits add up to about twenty minutes; then the run stops, and `-resume` goes on from the result file, only with the same build, suite and output limit. A refusal (another 4xx), a malformed answer and a request whose time ran out, also while the model was still answering, are the build's, and count.
- **Only the GPU's answers are scored.** When the gateway names another backend, in its header or, after a wait for the GPU, in a trailer, the run stops.
- **The task's own tests decide.** Before a coding task is checked, its `go.mod` and the repository's test files are put back, and the test files the model added are taken out, except where the tests are the work (`keep_tests`). Every check runs with `-count=1`.
- **Each task has other right answers and usual mistakes,** as scripts in its `right/` and `wrong/` folders. A right one has to pass and a wrong one has to fail, in `go test ./evals/coding`. A task whose words allow two answers is rewritten.
- **A case gives the model what it needs.** A conformance case doesn't leave a look at the project as the sensible first step when it expects another tool, and a valid-json case names its tool, so that it tests the JSON.
- **A valid-json case without the expected call is a miss,** also when the calls made are valid JSON: the case can't test what it is for. This was decided after the first round, and kept as it was when the runs were made.
- **The speed runs start with one answer that isn't timed,** for a server that was quiet.
- **The edit tool does what its description says:** when there is no exact match, it ignores typographic quotes, dashes and spaces, then white space at the ends of lines.

**Why.** The first GPU run (2026-12-30) missed on cases whose words allowed what the model did: rounding a fraction of a cent up instead of to the nearest cent (`01-fix-discount`), and looking at the project before a question or a test run (`json-question-nested`, `tool-ask`, `tool-run-tests`). Reading the suite for that found the rest. The limits stay as they were. The cases changed, so the suite has a new hash, and a result of the old one counts for no promotion.

**Turned down.** Several tries of each case, by majority: the limits were set for one. Checking that every hidden test ran: only code written to fool the check gets past the rules above, which is no model's usual mistake.

## D91: A new model joins a tier only by doing better than the tier's best build, or as well and faster

> Mistral 5 Nano is an exception: D102.

**Decision.** (2026-12-31) A model that a tier doesn't have yet is run through the evals with the same suite version and on the same GPU type as the tier's best build. **It must pass the gate:** conformance of at least 90 %, every valid-json case, and both speed limits. Then it joins the tier in one of two ways:

- **Better, and at most a bit slower:** its coding score is at least 2 tries above the best build's (2 of 30 tries, 6.7 points), its conformance share is not lower, and it writes at least 90 % as fast (tokens a second, p50).
- **As good, and faster:** its coding score and its conformance share are both at least the best build's, and it writes at least 10 % faster.

The tier's best build is the one with the highest coding score, then the highest conformance share, then the fastest, whether or not it passes the gate. **At the top:** when the best build's coding score is within 2 tries of 30 of 30, *better* means 30 of 30 and at least 2 conformance cases more than the best build; where that would be more than 50 of 50, only the second way is open. Terminal-Bench (D34) still filters first: when it and the evals rank a tier's builds differently, the candidate must beat the best build on both.

**Why.** One try of thirty is 3.3 points and one case of fifty is 2, so a lead of one is luck as often as skill. A model that scores as well as the best build and writes clearly faster is worth having, and so is one that scores clearly better and writes a little slower; one that scores lower doesn't join, however fast. The builds of the first round solved nearly every task (`evals/results/`), so at the top coding alone can't tell them apart: conformance decides, and where the best build is near 50 of 50, speed does. The gate comes first, so that no model joins below the rules the catalog's models are held to, also in a tier where no build passes yet. The 10 % margins keep the small differences between runs from deciding.

**Turned down.** A strictly higher score: one lucky try would decide. Winning on two separate runs: it doubles each candidate's GPU cost. One sum of the parts: it hides what a candidate trades away. Admitting any candidate that passes the gate in a tier where no build does: it could code worse than what the tier has. Only the first way, with a 95 % speed margin: after the first round, a budget candidate would have needed 50 of 50 conformance cases. A faster model that scores lower: a tier is chosen for what its model gets right first.

## D92: The agent's questions are buttons

**Decision.** (2026-12-31) The app shows the questions of opencode's question tool above the message box, one at a time, with a button for each answer. The message box takes an answer in the person's own words. Until now the app denied the tool, and the agent asked in its text.

**Why.** An agent that asks in its text ends its turn there, and the person has to write what a click can say. With the tool the same turn goes on with the answer.

- **One click answers.** A question with one answer goes on at the click, and **Back** changes an earlier one. A question with several answers has boxes to tick, and a button that goes on.
- **Skip** tells the agent to go on with its own judgment. A message with a picture or a skill can't be an answer: it skips the question and goes out as a message.
- **The task needs the person** while it waits, as with an approval: in the sidebar, in the notification and on the other computers.
- **Tasks from before** had a rule that denies the tool. It goes when the person writes to them again.

**Known limit.** Antigravity has no form for a question, and goes on asking in its text.

## D93: A project's CLAUDE.md is followed in full

**Decision.** (2026-12-31) When a task starts, the app gives the agent the instructions of the project that it wouldn't read by itself: an `AGENTS.md` or `CLAUDE.md` that isn't committed, the files that `CLAUDE.md` imports with `@`, and all of `CLAUDE.md` for Antigravity. They go as a note that the conversation doesn't show.

**Why.** Many projects are set up for Claude Code, and their rules have to hold here too. opencode reads `CLAUDE.md` when there is no `AGENTS.md`, also the one of a subfolder and `~/.claude/CLAUDE.md`. Checked on 2026-12-31 with opencode 2.5.1 and 2.6.7, and with a pretend Claude Code that was given its text. It doesn't follow imports, and a task's copy has only what is committed.

- **Only inside the project.** An import that leads out of it, also by a link, isn't read: the `CLAUDE.md` of a cloned project could else name any file of the person's. Neither are files with the names of secrets.
- **Limits:** 256 KiB in all, and imports of imports up to five deep.

**Known limits.** Subagents don't get the note. When a long conversation is summed up, the note is summed up with it, while opencode gives the files it reads itself again.

**Turned down.** Copying the files into the task's folder: they would be among its changes, and in its pull request. Claude Code's MCP servers, hooks and memory: they are its own.

## D94: An answer shows pictures, videos and pages

**Decision.** (2026-12-31) An agent shows a file by writing `![what it is](path)`. The app tells opencode's agents so with a short file among its `instructions`, and a Google account's with a note at the start of a task. What isn't part of the project goes in `~/.vramless/shown`.

**Why this form.** It is the Markdown that every model knows, so no tool has to be added and small models manage it too. In another program the answer still reads well.

**What may be shown.** PNG, JPEG, GIF, WebP, AVIF, SVG, MP4, WebM and HTML files in the project, the task's copy of it, the folder for it and the temporary folder. Nothing else: words that an agent read somewhere shouldn't make the window open any file there is, or sign in to another computer's share. Pictures on the web stay links, because loading one tells its server that it was read.

**A page is a stranger.** It runs its own scripts, in a frame without network, cookies or storage, and it can't read the app or call it. Both the frame and the server's answer say so, because the app's server can run commands on the computer.

**An address that is a key.** A video's player and a page's frame don't send the cookie in every system's window. The address holds a signature that only this server can make.

**Not chosen.** Making photos or videos from a description needs a model for it, which the user's GPU and accounts mostly don't have. The agent says so when it is asked.

## D95: The app watches a pull request

**Decision.** (2027-01-01) A switch on a pull request has the app look at it every minute. What went wrong goes to the task's agent as a message: failed checks with the end of their logs, conflicts, and what reviewers wrote. The agent fixes it, commits and pushes. A second switch, off by default, merges the pull request once it is ready.

**The server watches, not the window.** So it goes on when the window is closed, and the tray says what for (D74). It needs the computer to be on. GitHub can't reach the computer, so the app asks, with the person's own `gh`.

**Who is heard.** On a public repository anyone can comment, and an agent with full access would do what it reads. Only people who may change the repository are passed on, and bots where they review. All of it is marked as other people's words. What the person's own account writes while the agent works is the agent's, and isn't sent back to it.

**It can't go on for ever.** The agent gets failed checks three times in a row, and bots' comments three times without a person's between them. Then, or when it ended without a commit, the person is told. It waits in Plan mode, and when the day's limit is reached.

**Merging.** Only when GitHub says that nothing is left, every check passed, no review is missing and the task's copy has nothing that isn't pushed, and when that was so at the look before too, since checks take a moment to appear. It merges exactly the commit it looked at. It never goes around a repository's rules.

**The task's permissions stay.** With "Ask before commands" the agent waits for the person's approval, and the page says so.

**Turned down.** GitHub's own auto-merge: a repository has to allow it, and it doesn't know about work that isn't pushed. Answering on GitHub in the person's name: people should know who they talk to.

## D96: Nothing hidden on Windows

**Decision.** (2027-01-01) The tasks that start Vramless at sign-in are no longer hidden in Task Scheduler. The Windows programs say their name and version in their properties. The install guide says what to do when an antivirus removes Vramless, and a [code signing policy](code-signing.md) says who may sign a release.

**Why.** On 2027-01-01 Bitdefender stopped v0.10.0 on a person's PC for "suspicious behavior", about ten minutes after they let their other computer in. It put the programs, the settings and the sign-in task in quarantine, and the app didn't open any more. It doesn't say what it minded. A program without a version or a signature that starts itself through a hidden task, listens on the network and runs commands looks like malware, and the first three are ours to change.

**What is left.** The programs do what they did: agents run commands, and a host listens. Only a signature and the antivirus makers' own lists change how that is judged. A signature needs a certificate (D44), which is the person's to ask for.

**Turned down.** Doing the same things less visibly, such as another way to start at sign-in: a person should be able to see and stop it. Telling people to turn their antivirus off.

## D97: Starting at login is a choice of its own

**Decision.** (2027-01-01) "Let my other computers use this one" no longer has the system start Vramless at each login. A second switch under it does, and it is off at first. Turning the first one off ends both. `vramless host --install` still does both: a computer without a screen needs it.

**Why.** Someone who uses their desktop from the sofa now and then got a program that always runs, and the switch didn't say so. A program that adds itself to the login is also what an antivirus looks at (D96). Who needs it after a restart can say so.

**Who had the first switch on keeps both,** since the system still starts it, and the second switch shows that.

**Turned down.** Asking at the first switch: one more question before the address and the code, for something most people can decide later.

## D98: "! " runs a command, as in Claude Code

**Decision.** (2027-01-01) A message that begins with `! ` is a command of the person's own. opencode runs it in the task's folder, shows what it says while it runs, and gives that to the agent with the next message. The message box says so before it is sent. Agents are told to ask for a command this way when it needs the person, such as a sign-in.

**Why.** An agent whose AWS sign-in has ended can't sign in for the person, and said "run `! aws sso login`", which did nothing here. Claude Code and opencode's own terminal both have it, so people know it and models write it. The terminal next to the task is in the project's folder rather than the task's copy, and the agent doesn't see it.

**The space counts.** `!important` and `![picture](a.png)` stay messages: a message that runs by mistake is worse than a command that is sent as a message.

**No permission is asked.** The person typed it. A computer that may open a task's conversation from elsewhere has the terminal already, so this gives it nothing new.

**Known limits.** A command can't read what is typed while it runs. Antigravity has no such call, and its tasks say so. opencode forgets what a stopped command said, so the agent only learns that it was stopped.

**Turned down.** Sending it to the terminal: the agent would have to be told what came out. Any leading `!`, as Claude Code takes it.

## D99: A message sent while the agent works waits, and can be steered

**Decision.** (2027-01-01) A message sent while the agent works is gray with a dotted outline until the agent reads it. It waits for the end of the work. **Steer** under it gives it to the agent before its next step, and the cross takes it back into the message box. Ctrl+Enter (⌘Enter on a Mac) steers as it sends. After **Stop**, what waits stays there with **Send** under it.

**Why.** Every message went to the agent before its next step and looked as if it had been read already, so nobody could tell whether the agent knew of it, or say that it could wait. opencode keeps such messages in a list with both ways of delivering them, so the app only shows that list.

**It waits unless told otherwise.** A next task in the middle of this one is worse than a correction that takes one more click.

**An answer never waits.** A message written in place of an answer to the agent's question goes to it at once: the agent asked for it.

**Known limits.** Steering doesn't interrupt a command or an answer that is under way: the agent reads the message after it. Antigravity has no such list, and reads every message during its work, as before. The note that names a message's pull requests is read before the message itself.

**Turned down.** Steering by default, as opencode does. A list of its own above the message box: the message belongs where it will be in the conversation.

## D100: Tab writes what comes next

**Decision.** (2027-01-01) After an answer, the empty message box shows in gray what the person may write next, and Tab writes it. Nothing is sent until they press Enter. While the agent's question waits, it is the answer that the agent recommends.

**Who is asked.** The task's own model, through opencode's call that reads the conversation and adds nothing to it. That request begins with the same text as the last one, so a provider that caches conversations has it ready. A small model of its own would have to read everything anew, or guess from the last answer alone. For a question no model is asked: the recommended answer is known.

**Only where it is free, unless told otherwise.** Each suggestion is one more request with the whole conversation. By default only a GPU that is on, the person's own hardware and a Claude or ChatGPT plan are asked. GitHub Copilot's plan counts requests, so it is left out. **Always** also asks a model that is billed by use, and **Never** turns it off.

**Once, and only while it helps.** The model is asked once per answer, for the task on screen, and within five minutes of the answer. Sending something else drops the request. None is made for a finished plan, which has its own button, or for a task that failed or was stopped.

**Known limits.** Google accounts through Antigravity have no such call. A suggestion can be wrong, which is why Tab never sends it.

**Turned down.** Having the agent end each answer with a suggestion: it costs words in every answer, and models forget it or show it.

## D101: No terminal flashes on Windows

**Decision.** (2027-01-01) On Windows nothing Vramless starts opens a terminal window. The app keeps the console without a window that `vramless-app.exe` gives it, and every program it starts shares that one. The tasks that start at sign-in run `vramless-app.exe --service`, which runs `vramless.exe` the same way and ends with it.

**Why.** A terminal that opens for a moment looks like malware. The app gave its console up as it started, as the gateway's task needs, so Windows opened a window for each console program it then ran without a flag against it. A flag on every call is easily forgotten, so the console itself stays. The calls that the task makes have the flag too.

**This isn't hiding (D96).** The task is still listed in Task Scheduler, under Vramless, and names the program it runs. A program without a window is how Windows apps start at sign-in.

**It says why it doesn't start.** An antivirus that stopped Vramless can keep its files shut until the computer starts again. The app then ended without a word, since the first thing it does is open its log. Now a dialog names the file and says what to do.

**Known limits.** A task from before this opens a terminal until it is set up again: turn **Start Vramless when I log in to this computer** off and on, or run `vramless up` for the gateway's.

## D102: Mistral 5 Nano on every tier, for its intelligence

**Decision.** (2027-01-01) **Mistral 5 Nano** is offered on Budget, Premium and Team as one more choice, without D91's comparison with the tier's best build: it may write slower than Qwen4. On each tier it joins once its live check passes; until then the entry can't be deployed. It reads pictures on every tier, like the other models (D59). Its evals are run and published, and don't block it: on Premium and on Team it missed D91's gate by one valid-json case. Qwen4 stays every tier's default.

- **Budget and Premium** run IST Austria's 3-bit GSQ-RCO build (IQ3_S) on Strata, at 1,048,576 tokens: one L4 (g6.4xlarge, gr6.4xlarge) and one RTX PRO 4500 (g7.4xlarge). The model is a mixture of experts bigger than either GPU: Strata keeps the experts used most on the GPU and the rest in RAM.
- **Team** keeps its entry from Phase 12B, the original weights on vLLM, now with pictures.

**Why.** The maintainer chose it for its intelligence: [Artificial Analysis's Intelligence Index](https://artificialanalysis.ai/models/comparisons/mistral-5-0-nano-vs-muse-glimmer-1-5-vs-qwen4-35b-a3b) ranks it above Muse Glimmer 1.5 and Qwen4 35B-A3B (read 2027-01-01). On Terminal-Bench, the coding score `vramless models` shows, it is above Qwen4 and just below Glimmer (`bench/results/coding-2026-12-24.json`). Qwen4 is there for whoever wants speed, so a slower model that knows more is a real choice.

**What was measured on Premium** (2027-01-01, `bench/results/premium-mistral-5-nano-g7-4xlarge-2027-01-01.json`): 1,048,576 tokens served, a password found in a prompt of 962,123 tokens, a picture read, and opencode's three tasks done without a failed tool call. It writes prose at 176.1 tokens/s and code at 203.3. In the evals it passed 30 of 30 coding tries and 49 of 50 conformance cases, at 162.6 tokens/s: as good as the tier's best build and faster, which is D91's second way in. The case it missed (`json-edit-multiline`) was a look at the project's files before the edit, not broken JSON; Qwen4 and Muse Glimmer 1.5 each have 14 of those 15 cases on Premium too (`evals/results/`).

**What was measured on Team** (2027-01-01, one g7e.2xlarge): a made-up label found in a prompt of 952,617 tokens, a picture read, and the three tasks done without a failed tool call (`bench/results/team-opencode-mistral-5-nano-team-1m-2027-01-01.json`). It holds 3 people with full 1M contexts, and 8 when all have 512K (`bench/results/team-capacity-mistral-5-nano-team-1m-2027-01-01.json`): 6 context units, one or two people fewer at 1M than the other models. With conversations of 100,000 tokens it answers 8 people at 73.6 tokens/s each and passes with 24; 32 fail (`bench/results/team-everyday-mistral-5-nano-team-1m-2027-01-01.json`, measured with the picture reader off). In the evals it passed 30 of 30 coding tries and 49 of 50 conformance cases, at 90.3 tokens/s, about half of Qwen4's speed there. By D91 it wouldn't have joined; this decision lets it.

**Known limits.** Not run on an L4 yet, nor on a g7e.4xlarge, which has the same GPU as the g7e.2xlarge and more RAM. A fourth person at 1M makes vLLM read whole contexts again, and everyone waits for minutes. While a teammate loads a 1M context (188 s), the others fall to a few tokens/s, as with the other models. Asked for a password hidden in a long prompt, it refused once to repeat it. Strata's engine for this model reads only Strata's own drafter, picture reader and tokenizer, which are in another repository than the weights: Strata fetches them from Hugging Face at each start, checksummed, as vLLM does Glimmer's drafter.

**Turned down.** The g6.2xlarge and g7.2xlarge (32 GiB of RAM is tight for the experts that don't fit the GPU). The g6e's 48 GB GPU, which holds the whole build: another GPU type to check, not in ca-central-1, and for later. Changing D91 for every model: this is one model, chosen for a reason the evals don't measure.

## D103: A connection that fails says why

**Decision.** (2027-01-01) When two computers don't find each other, the message names the likely reason and what to do: Tailscale isn't on here, the other computer doesn't let others in, the two are on different networks, or macOS keeps the app off the network. The addresses say where they work, **At home** or **Anywhere, with Tailscale**. An IPv6 address is only shown when there is no shorter one. Settings shows the version on each computer and which one to update.

**Why.** All of these had the same message, "no Vramless answers at that address". Someone with three addresses in front of them can't know that one of them needs another program on both sides, or that a Mac has a switch for this.

**What it can't know.** macOS gives the same error for a missing permission and for a computer that is off, so the message names both. A private address is taken for one at home, also when it is another VPN's.

## D104: Typing draws only the message box

**Decision.** (2027-01-01) The page is described whole and drawn again on every change, as before, with two exceptions. A letter in the message box only draws that box. The line of a tool call is only made again when the call changes.

**Why.** Every letter went through the whole conversation, and worked out again what each of its tool calls had given. In a long task the letters came late.

**What follows from it.** Nothing outside the box may show what is being written. While the agent waits for an answer to a question, its card does, so then the whole page is drawn. A call's fields are replaced and never changed inside, since that is how the page sees that a call is another.

## D105: A pull request is edited in the app

**Decision.** (2027-01-01) The title and the description of a pull request can be changed in the app, and the boxes of its checklists ticked. Each change names the text it started from. When GitHub has another one by then, nothing is written: a tick looks for its line in the new text and tries once more, and an edit tells the person.

**Why.** A description with a list of tests to do is made to be ticked while trying the change, and that is where the person is. GitHub's API replaces the whole description, so two people, or the person and the agent, could take back each other's changes without noticing. There is still a moment between the look and the write, which GitHub's API leaves no way to close.

**The checks** of the pull request on screen are read every 10 seconds while they run, and only that pull request is. Reading all projects that often would use up what GitHub allows.

## D106: A GPU that was never started says so

**Decision.** (2027-01-01) While the stack isn't in AWS and no gateway runs, the message box says that the GPU isn't started, with Start and "Choose another model". Nothing is sent to Vramless's models until then. The status says it with `no_gateway`. While the first Start sets the stack up, the box says that too. The picker calls the model "Your GPU in AWS, not started", and a refused connection in the conversation is said in words.

**Why.** The app starts a gateway only for a stack that is in AWS. A GPU that was saved and never started, or was deleted, left its model in the picker with nothing behind it: the task said "Connecting to your models" until opencode gave up, then showed "ECONNREFUSED". The same model on the person's own hardware can have nearly the same name, so the picker has to say which one is in AWS.

**Start stays a click.** A message starts a GPU that is only off, because the person set it up and started it once. The first Start makes resources in their AWS account, so a message alone doesn't do it.

---

## D103: The site shows the coding scores as a chart

**Decision.** (2027-01-01) The website's models page shows D34's scores as a chart at the top of the page, before the models list: every model with a score in the newest `bench/results/coding-<date>.json`, in three groups — frontier open weights, frontier closed weights, and the models on your GPU. Each bar sits on a fixed 0–100 scale, carries its score, and under it the provider's logo and the model's name. Models without a score are left out, and the note under the chart says so for the backups. (2027-01-02) Frontier models the chart compares with but the catalog does not serve sit in a separate committed file, `bench/results/aa-frontier-coding-<date>.json`, under the same source and license; the CLI ignores it, so `coding-<date>.json` keeps exactly the catalog's keys (D34's coverage test).

**Why.** The models page is where a person compares what Vramless serves, and D34's score is the one scale that runs from the GPU models to the frontier ones. The chart is plain HTML and CSS — the site's CSP blocks style attributes and third-party scripts, so each bar's height is a class in `site.css`, and every score carries its `data-source` like every other figure, read by `site/check.mjs`. On a phone the columns become rows, logo and name beside the bar, so the page never scrolls sideways.

**The logos** are the providers' marks, inlined in the page so they take its color in both themes, small and monochrome so they sit in the site's look (D82): six from simple-icons (CC0) — including DeepSeek, from its develop branch, where it is not yet on the CDN — and Amazon's and OpenAI's from Font Awesome Free (CC BY 4.0, credited where they sit; OpenAI is not in simple-icons).

**Turned down.** Prices on the page: they change with AWS's price list, and `vramless models` shows today's. A chart generated at build time: every other figure on the site is written by hand next to its `data-source`, and this follows that. The backups' "not tested" bars: D34's scores don't cover them on this version, and empty bars would say less than the note.

---

## Research behind the decisions

What was checked, and when. These are notes of their date, not today's state: prices, quotas and the models on offer have changed since.

### Models and hardware (2026-12-13 to 2026-12-15)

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

### Sources

- EC2 instance types by region: https://docs.aws.amazon.com/ec2/latest/instancetypes/ec2-instance-regions.html
- G7e instance sizes: https://aws.amazon.com/ec2/instance-types/g7e/
- Qwen4 35B-A3B vLLM recipe: https://recipes.vllm.ai/Qwen/Qwen4-35B-A3B
- Qwen4 35B-A3B architecture and KV cache size: https://vllm.ai/blog/2026-12-04-qwen4-35b-a3b
- Amazon Ergo on Bedrock: https://aws.amazon.com/about-aws/whats-new/2026/11/amazon-ergo-open-weight-foundation-model-amazon-bedrock/
- Bedrock model cards: [Claude Sonnet 5.5](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-anthropic-claude-sonnet-5-5.html), [Claude Opus 5.5](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-anthropic-claude-opus-5-5.html), [Kimi K3](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-moonshot-ai-kimi-k3.html), [GPT-6.1 Sol](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-openai-gpt-6-1-sol.html), [Ergo 1.0](https://docs.aws.amazon.com/bedrock/latest/userguide/model-card-amazon-ergo-1-0.html)
- Bedrock open-weight models and OpenAI-compatible endpoints: https://aws.amazon.com/about-aws/whats-new/2026/02/amazon-bedrock-adds-support-six-open-weights-models
- vLLM Run:ai Model Streamer: https://docs.vllm.ai/en/stable/models/extensions/runai_model_streamer/
- opencode providers: https://opencode.ai/docs/providers
- The person's own accounts (checked 2026-12-30): [opencode's Claude Agent](https://opencode.ai/docs/claude-agent), [Claude Code: legal and compliance](https://code.claude.com/docs/en/legal-and-compliance), [Claude Agent SDK](https://code.claude.com/docs/en/agent-sdk/overview), [the SDK with a Claude plan](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan), [what is known of opencode's permission](https://cellcog.ai/blog/opencode-claude-subscription/), [Gemini CLI: terms](https://github.com/google-gemini/gemini-cli/blob/main/docs/resources/tos-privacy.md), [Agent Client Protocol: agents](https://agentclientprotocol.com/get-started/agents)
- OpenRouter (checked 2026-12-16): [connect flow, OAuth with PKCE](https://openrouter.ai/docs/use-cases/oauth-pkce), [zero data retention](https://openrouter.ai/docs/features/zdr), [provider routing](https://openrouter.ai/docs/features/provider-routing), [limits and key info](https://openrouter.ai/docs/api-reference/limits), [errors](https://openrouter.ai/docs/api-reference/errors), [app attribution](https://openrouter.ai/docs/app-attribution), [FAQ: credits, fees, logging](https://openrouter.ai/docs/faq)
- Epoch AI benchmark data, CC BY 4.0 (checked 2026-12-16): https://epoch.ai/benchmarks/use-this-data
- Alternatives checked 2026-12-16 (D20): [Fireworks on AWS Marketplace](https://aws.amazon.com/marketplace/pp/prodview-xjyibdnkmirz6), [OpenCode Zen terms](https://opencode.ai/legal/terms-of-service), [Hugging Face Inference Providers](https://huggingface.co/docs/inference-providers/index), [Vercel AI Gateway zero retention](https://vercel.com/docs/ai-gateway/security-and-compliance/zdr), [Cloudflare AI Gateway Unified Billing](https://developers.cloudflare.com/ai-gateway/features/unified-billing/index.md), [Arena terms](https://help.arena.ai/articles/5629909088-terms-of-use)
