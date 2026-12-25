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
- [D26: Scale mode: a pool of GPUs behind a load balancer](#d26-scale-mode-a-pool-of-gpus-behind-a-load-balancer) · *Planned for v1.0.*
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

---

## D1: Solo mode first, and the default

**Decision.** Solo mode is the default and is built first.

**Why.** The idle cost is a few dollars a month, and most users are individuals.

**Turned down.** EKS for everyone (about $73/month idle).

---

## D2: A team shares the solo stack's one GPU

> Details in D31.

**Decision.** Teams share the solo Auto Scaling group (team mode).

**Why.** No control-plane or load-balancer cost for as many people as one GPU holds (measured in Phase 13B).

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

**Decision.** Four everyday commands (`init`, `up`, `down`, `status`), guided step-by-step prompts that each have a flag, and `up` passing the API key to opencode.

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

**Turned down.** Sonnet 5.5 as the default (a quota AWS refuses); keeping "stays in Canada" as the promise; the person's own OpenAI-compatible API in Phase 10 (left to a later phase for contributors, Phase 18); vendor-reported benchmarks (each vendor picks its own). Its provider choice was superseded by D20, then restored by D21.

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

> Planned for v1.0.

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
- OpenRouter (checked 2026-12-16): [connect flow, OAuth with PKCE](https://openrouter.ai/docs/use-cases/oauth-pkce), [zero data retention](https://openrouter.ai/docs/features/zdr), [provider routing](https://openrouter.ai/docs/features/provider-routing), [limits and key info](https://openrouter.ai/docs/api-reference/limits), [errors](https://openrouter.ai/docs/api-reference/errors), [app attribution](https://openrouter.ai/docs/app-attribution), [FAQ: credits, fees, logging](https://openrouter.ai/docs/faq)
- Epoch AI benchmark data, CC BY 4.0 (checked 2026-12-16): https://epoch.ai/benchmarks/use-this-data
- Alternatives checked 2026-12-16 (D20): [Fireworks on AWS Marketplace](https://aws.amazon.com/marketplace/pp/prodview-xjyibdnkmirz6), [OpenCode Zen terms](https://opencode.ai/legal/terms-of-service), [Hugging Face Inference Providers](https://huggingface.co/docs/inference-providers/index), [Vercel AI Gateway zero retention](https://vercel.com/docs/ai-gateway/security-and-compliance/zdr), [Cloudflare AI Gateway Unified Billing](https://developers.cloudflare.com/ai-gateway/features/unified-billing/index.md), [Arena terms](https://help.arena.ai/articles/5629909088-terms-of-use)
