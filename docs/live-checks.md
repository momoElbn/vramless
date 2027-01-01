# Live checks

Results of the 🟠 live checks in [PLAN.md](../PLAN.md), run by a person against a real AWS account. Add one section per run, newest last:

```markdown
## Phase N: <check> (YYYY-MM-DD)

- Result: pass | fail | blocked, with one line on why
- Run by: <name>
- Files: <link to bench/results/... or evals/results/..., if any>

<details><summary>Output</summary>

    <pasted output>

</details>
```

Never mark a live check done without running it. Spend for each run goes in [spend.md](spend.md).

## Phase 0: `scripts/preflight.sh ca-central-1` (2026-12-13)

- Result: **blocked**. g7e.2xlarge is offered, but only in ca-central-1a. The G and VT Spot quota is 0 (an 8-vCPU request is open). The configured fallback, Claude Opus 5.5 over the US geo profile, was refused: "not available for this account".
- What changed because of it: section 5 found Canada-only profiles (`ca.*`) for Claude Sonnet 5.5, Claude Haiku 5.5 and Nova Lite. The fallback is now Sonnet 5.5 through `ca.anthropic.claude-sonnet-5-5` (docs/decisions.md, D8). Its cross-region TPM quota is 0, so a quota request is needed; then re-run this check.
- Run by: momoElbn
- Files: none

<details><summary>Output</summary>

    Vramless preflight
      region:  ca-central-1
      account: ********3452
      date:    2026-12-13T21:34:04Z
      aws:     aws-cli/2.34.24 Python/3.14.3 Darwin/24.6.0 source/arm64

    == 1. Instance type offerings per AZ ==
      type           ca-central-1a    ca-central-1b    ca-central-1d
      g7e.2xlarge    yes              -                -
      g7e.4xlarge    yes              -                -
      g6.xlarge      yes              yes              yes
      g6.2xlarge     yes              yes              yes
      g5.xlarge      yes              yes              -
      c7i.xlarge     yes              yes              yes

    == 2. Current Spot price (Linux/UNIX, USD per hour) ==
      g7e.2xlarge    ca-central-1a    2.067900   (since 2026-12-13T21:00:00+00:00)
      g7e.4xlarge    ca-central-1a    2.012900   (since 2026-12-13T19:00:00+00:00)
      g6.xlarge      ca-central-1a    0.893600   (since 2026-12-13T18:00:00+00:00)
      g6.xlarge      ca-central-1b    0.893600   (since 2026-12-13T20:00:00+00:00)
      g6.xlarge      ca-central-1d    0.893600   (since 2026-12-13T13:00:00+00:00)
      g6.2xlarge     ca-central-1a    1.085500   (since 2026-12-13T21:00:00+00:00)
      g6.2xlarge     ca-central-1b    0.555100   (since 2026-12-13T20:00:00+00:00)
      g6.2xlarge     ca-central-1d    1.085500   (since 2026-12-13T19:00:00+00:00)
      g5.xlarge      ca-central-1a    0.284000   (since 2026-12-13T16:00:00+00:00)
      g5.xlarge      ca-central-1b    0.947300   (since 2026-12-13T17:00:00+00:00)
      c7i.xlarge     ca-central-1a    0.071800   (since 2026-12-13T18:00:00+00:00)
      c7i.xlarge     ca-central-1b    0.073200   (since 2026-12-13T15:00:00+00:00)
      c7i.xlarge     ca-central-1d    0.077500   (since 2026-12-13T18:00:00+00:00)

    == 3. EC2 vCPU quotas ==
      All G and VT Spot Instance Requests (L-3819A6DF): 0.0 vCPUs
        open request: 8.0 vCPUs, CASE_OPENED since 2026-12-13T14:46:10.120000-05:00
      Running On-Demand G and VT instances (L-DB2E81BA): 0.0 vCPUs

    == 4. Bedrock fallback (models whose name contains "Opus 5.5") ==
      foundation models (model ID | name | inference types | lifecycle):
        anthropic.claude-opus-5-5  |  Claude Opus 5.5  |  INFERENCE_PROFILE  |  ACTIVE
      routes from ca-central-1:
        in-region  not offered
        geo        us.anthropic.claude-opus-5-5 -> ca-central-1 us-east-1 us-east-2 us-west-2
        global     global.anthropic.claude-opus-5-5 -> any region ca-central-1
      token quotas:
        Global cross-region model inference tokens per minute for Anthropic Claude Opus 5.5: 0.0
        Cross-region model inference tokens per minute for Anthropic Claude Opus 5.5: 0.0
      test call (geo routing): us.anthropic.claude-opus-5-5
        converse: FAILED
          aws: [ERROR]: An error occurred (AccessDeniedException) when calling the Converse operation: anthropic.claude-opus-5-5 is not available for this account. You can explore other available models on Amazon Bedrock. For additional access options, contact AWS Sales at https://aws.amazon.com/contact-us/sales-support/
          Additional error details:
          message: anthropic.claude-opus-5-5 is not available for this account. You can explore other available models on Amazon Bedrock. For additional access options, contact AWS Sales at https://aws.amazon.com/contact-us/sales-support/

    == 5. Bedrock routes that keep requests in ca-* regions ==
      text models invocable in-region in ca-central-1 (model ID | name | lifecycle):
        amazon.rerank-v1:0  |  Rerank 1.0  |  ACTIVE
        cohere.rerank-v3-5:0  |  Rerank 3.5  |  ACTIVE
        meta.llama3-8b-instruct-v1:0  |  Llama 3 8B Instruct  |  LEGACY
        meta.llama3-70b-instruct-v1:0  |  Llama 3 70B Instruct  |  LEGACY
        mistral.mistral-7b-instruct-v0:2  |  Mistral 7B Instruct  |  LEGACY
        mistral.mixtral-8x7b-instruct-v0:1  |  Mixtral 8x7B Instruct  |  LEGACY
        mistral.mistral-large-2402-v1:0  |  Mistral Large (24.02)  |  ACTIVE
      inference profiles that route only to ca-* regions:
        ca.amazon.nova-lite-v1:0  |  CA Nova Lite -> ca-central-1 ca-west-1
        ca.anthropic.claude-haiku-5-5  |  CA Anthropic Claude Haiku 5.5 -> ca-central-1 ca-west-1
        ca.anthropic.claude-sonnet-5-5  |  CA Anthropic Claude Sonnet 5.5 -> ca-central-1 ca-west-1

    == Summary ==
      OK    g7e.2xlarge is offered in: ca-central-1a
      WAIT  G and VT Spot quota: 0 vCPUs; Phase 9 needs 8
      WAIT  fallback: the geo tokens-per-minute quota is 0; request an increase
      STOP  fallback: us.anthropic.claude-opus-5-5 did not answer from ca-central-1
      INFO  routes that stay in ca-*: 7 in-region text models, 3 inference profiles (section 5)

    PLAN.md says to stop and ask the person before Phase 9 because of:
      fallback: us.anthropic.claude-opus-5-5 did not answer from ca-central-1

</details>

## Phase 5: opencode reads and edits a file through the gateway (2026-12-13)

- Result: **pass**. opencode 2.3.2, with its provider written by `vramless opencode configure`, completed "read README.md and add a line" through the gateway.
- Run by: momoElbn (Claude Code ran the commands at their request). Laptop only: no AWS resources.
- Setup, on a Windows 11 desktop, commit `e5b3149`:
  - `vramless opencode configure` and opencode ran natively, on a scratch copy of the existing opencode config, with `--standalone`.
  - `vramless serve` ran in a Linux container, because it can't open its usage database on native Windows.
  - The backend was Ollama serving `qwen38-agent:v2` under the name `dev-tiny`, reached through a loopback port forwarder. It was not the compose file's 1.5B model, which writes tool calls out as text.
- `make e2e-local` (the compose file's vLLM, `TestLocalBackend`) also passed, in a Linux container on the same machine.
- Files: none

<details><summary>Output</summary>

    $ opencode run --standalone -m vramless/dev-tiny "read README.md and add a line"

    > build · dev-tiny
    → Read README.md
    > build · dev-tiny
    ← Edit README.md
    Index: README.md
    ===================================================================
    --- README.md
    +++ README.md
    @@ -1,3 +1,4 @@
     # Demo project

     A tiny project used to check that the agent can read and edit a file.
    +This line was added by the agent.

    > build · dev-tiny
    → Read README.md
    > build · dev-tiny
    Done. I read `README.md` and added a new line at the end:

    ```
    # Demo project

    A tiny project used to check that the agent can read and edit a file.
    This line was added by the agent.
    ```

    $ diff README.orig.md README.md
    3a4
    > This line was added by the agent.

    $ gateway log, chat requests (timings removed)
    {"time":"2026-12-14T04:20:08.143035772Z","level":"INFO","msg":"request","method":"POST","path":"/v1/chat/completions","status":200,"model":"dev-tiny","stream":true,"backend":"gpu","cold_wait_ms":0,"session":"s-f2c78bb9d83c74a5","prompt_tokens":8668,"completion_tokens":49,"outcome_status":200}
    {"time":"2026-12-14T04:20:11.091655569Z","level":"INFO","msg":"request","method":"POST","path":"/v1/chat/completions","status":200,"model":"dev-tiny","stream":true,"backend":"gpu","cold_wait_ms":0,"session":"s-f2c78bb9d83c74a5","prompt_tokens":8770,"completion_tokens":115,"outcome_status":200}
    {"time":"2026-12-14T04:20:12.580574665Z","level":"INFO","msg":"request","method":"POST","path":"/v1/chat/completions","status":200,"model":"dev-tiny","stream":true,"backend":"gpu","cold_wait_ms":0,"session":"s-f2c78bb9d83c74a5","prompt_tokens":8907,"completion_tokens":57,"outcome_status":200}
    {"time":"2026-12-14T04:20:14.72107357Z","level":"INFO","msg":"request","method":"POST","path":"/v1/chat/completions","status":200,"model":"dev-tiny","stream":true,"backend":"gpu","cold_wait_ms":0,"session":"s-f2c78bb9d83c74a5","prompt_tokens":9028,"completion_tokens":84,"outcome_status":200}

</details>

## Phase 6: `terraform apply` with nothing running, then `destroy` (2026-12-14)

- Result: **pass** for `apply` and `destroy` (26 resources destroyed). Looking at the resources in the console is not confirmed yet.
- `scripts/cloud-leaks.sh` still listed 5 resources afterwards. EC2 reports that none of them exists, so they are stale entries in the Resource Groups Tagging API, which the script reads.
- Run by: momoElbn (Claude Code ran the read-only EC2 checks and repeated the leak check)
- Setup: Windows PowerShell, Terraform 1.15.1, the module at commit `c1a087c`, the inputs in `live-check.tfvars.example` with the runner's own `/32`.
- Files: none

<details><summary>Output</summary>

    Destroy complete! Resources: 26 destroyed.

    $ scripts/cloud-leaks.sh ca-central-1   (account ID removed; the same when repeated)
    ca-central-1:
      arn:aws:ec2:ca-central-1:<account>:security-group-rule/sgr-0817085c13be162bd
      arn:aws:ec2:ca-central-1:<account>:security-group/sg-07150c2f468ce846b
      arn:aws:ec2:ca-central-1:<account>:security-group-rule/sgr-06fddc8dcd774eaf6
      arn:aws:ec2:ca-central-1:<account>:subnet/subnet-0d4ff5f5e1324cf92
      arn:aws:ec2:ca-central-1:<account>:vpc-endpoint/vpce-01083e83c16751164
    5 resource(s) tagged vramless:managed=true still exist.

    $ aws ec2 describe-... for each of the 5
    InvalidGroup.NotFound                 sg-07150c2f468ce846b
    InvalidSecurityGroupRuleId.NotFound   sgr-0817085c13be162bd
    InvalidSecurityGroupRuleId.NotFound   sgr-06fddc8dcd774eaf6
    InvalidSubnetID.NotFound              subnet-0d4ff5f5e1324cf92
    InvalidVpcEndpointId.NotFound         vpce-01083e83c16751164

    $ aws ec2 describe-vpcs --filters Name=tag:vramless:managed,Values=true
    (no VPCs)

</details>

## Phase 8: `up`, `down` and `status` on a CPU instance (2026-12-15)

- Result: **pass** for the six checks, after one fix found by the first attempt (below). The `Done when` boxes are the person's to tick.
- Run by: momoElbn (Claude Code ran the commands and the read-only AWS checks the person asked for in the session).
- Setup: macOS, ca-central-1, `dev-tiny`, the branch `phase-08-up-down-status` plus the commit that moves the `cpu` profile to 16 GiB instances (below); the gateway ran as a launchd service under the `vramless` SSO profile.
- Fix found by the first attempt: vLLM was killed by the kernel's out-of-memory killer on every start on `c7i.xlarge` / `c6i.xlarge` (8 GiB; the worker process alone was about 5.7 GiB; seen in the instance's console output). The `cpu` profile now uses `m7i.xlarge` / `m6i.xlarge` (16 GiB, same 4 vCPUs) in `models/catalog.yaml`, PLAN.md, the tests and `scripts/preflight.sh`.

| Check | Result | Evidence |
|---|---|---|
| `up --model dev-tiny` from a clean account (`down --purge` first), no manual steps | pass | Created the 25 resources, copied the weights from Hugging Face, model ready, exit 0. opencode opened in the person's own earlier run; the clean run used `--no-code`. |
| Streamed reply and forced tool call | pass | opencode's streamed chats answered by backend `gpu`; `tool_choice: required` returned `finish_reason: "tool_calls"` with a `get_weather` call, three times. |
| Wake from zero, cold policy `wait` | pass | One `waking the GPU` log line and exactly one `Launching a new EC2 instance` activity; the request got 200 from backend `gpu` with `X-Vramless-Cold-Wait-Ms` set. |
| Scale to zero with the laptop closed | pass | `pmset` shows `Clamshell Sleep` from 23:50:53 (only 2-second background wakes after that); the ASG history shows the group set from 1 to 0 at 04:59:29 UTC (23:59:29 local), 15 minutes after the last request; the gateway first noticed at 00:22 local. |
| Switching networks updates the SG rule | pass | Home network to phone hotspot: the gateway logged `security group updated`, and the group held only the new `/32`. See the finding below. |
| `down` keeps the stack, the next `up` reuses it | pass | ASG min 0, max 1, desired 0; VPC, bucket and API key kept; the gateway service removed. The next `up` printed "nothing to create" and the model was ready. |
| `down --remove`, then `make cloud-leaks` | pass | Only the bucket is real. The script listed 17 entries; EC2 reports the other 16 (volumes, network interfaces, security group and rules, VPC endpoint) as not found, the same stale tagging entries as in Phase 6. |

Findings, and what happened to them:
- After the network switch, a request in flight hung until the client gave up, and the next one failed with 502 (`can't assign requested address`, from a pooled connection bound to the old address); the one after that worked. **Changed afterwards, with unit tests and not yet run on AWS:** the gateway drops its idle backend connections when it moves the security group rule and after any connection error to the instance, and its connections to the instance send keep-alive probes, so a dead one fails within about half a minute. A request that is in flight when the network goes still fails, and the client has to ask again.
- The gateway service uses the SSO profile, so once the SSO session expires (overnight) it can't read the group or wake the GPU; its log shows 403s. `status` reports the expired session. Not changed.
- The first copy of the weights printed nothing until each file was done, so a slow download looked stuck. **Changed afterwards, with unit tests and not yet seen on AWS:** the agent reports the bytes copied in `/healthz` (`mirror`), `up` shows a progress bar (a line per ten percent when the output isn't a terminal) and `status` prints the percentage.

## Phase 9: Qwen4 35B-A3B on a GPU Spot instance (2026-12-15, checks 1 to 3)

- Result: **pass** for checks 1 to 3, after two fixes found by the first attempts (below). The cold starts, billing and weights checks are in the next entry; the budget model's check moved to Phase 9B.
- Run by: momoElbn (Claude Code read the gateway log and ran read-only AWS checks during the session).
- Setup: macOS, ca-central-1, `qwen4-35b` (revision `96ea0a85…`, image `vllm/vllm-openai:qwen4@sha256:63a160da…`), the branch `phase-09-qwen-gpu`, opencode 2.5.1. AWS chose `g7e.4xlarge` in ca-central-1a for both GPU boots.
- Every figure below comes from [bench/results/phase9-live-2026-12-15.json](../bench/results/phase9-live-2026-12-15.json), which says where each was read, or from [bench/results/context-qwen4-35b-2026-12-15.json](../bench/results/context-qwen4-35b-2026-12-15.json).

| Check | Result | Evidence |
|---|---|---|
| 1. `up --model qwen4-35b` copies the weights on a CPU instance, starts a g7e and ends with `Model ready` | pass | The copy took 805 s on `m7i.xlarge`. The g7e was ready 551 s after its launch: agent at 107 s, weights (already in S3) at 107 s, vLLM image at 202 s. |
| 1. `GPU state` log line with `READY` and a `boot_s` breakdown | pass | The gateway logged it, with the instance, type and zone, for both boots. |
| 2. The context is measured and written to the catalog | pass | vLLM's `--max-model-len auto` chose 1,048,576 tokens on the g7e. The catalog has `--max-model-len 1048576`, `context 1048576` and `max_output 32768` (commit ee0384b). |
| 2. The next `up` applies it and the model is ready again | pass | Ready 550 s after the launch, in ca-central-1a. |
| 3. opencode does real tasks with tool calls: a multi-file edit, writing tests and a refactor | pass | Four tasks on a copy of this repository: an explanation of the repo and its request flow, table-driven tests for `thousands`, a `status --json` flag with tests and the PLAN.md contract line, and a helper split out of `mirrorWeights`. Tool calls worked throughout (reads, searches, edits, `go test`, `make lint`). Afterwards `go build`, `go vet`, `go test -race ./cmd/vramless` and `make lint` passed on its copy. opencode showed 232 to 249 tokens per second for the four answers (its own figure); the session used 176,467 tokens of the 1M context. |

Findings, and what happened to them:
- After the weights copy, `up` set the group to 0 and then straight back to 1 to wake the GPU. AWS hadn't yet acted on the 0, so it kept the CPU instance; its agent answered, vLLM never started, and `up` waited on "pulling the vLLM image". **Fixed (80bb5df):** the copy waits until its instance is gone, and `up` replaces an instance of a type the group no longer uses. Tested with a fake that keeps instances for a few reads after a scale-in; the next run on AWS worked.
- ca-central-1 offers g7e only in 1a, but the group spanned three zones, so launches failed in 1b and 1d with `InvalidFleetConfiguration`. **Fixed (806b666):** the group launches only in zones that offer every instance type of its profile. The next run on AWS launched in 1a at once.
- One launch failed with `UnfulfillableCapacity` while the zones were wrong. With 1a the only zone for g7e, a Spot shortage there has no other zone to go to. Not changed; an on-demand fallback would cover it.
- The model reported the size of its refactor's diff wrongly (+63/−57 lines; git shows +10). The code was right. Noted for the evals (Phase 16).

## Phase 9: cold starts, billed time and weights (2026-12-15)

- Result: billed time and weights **pass**. Cold starts **2 of the 5** the check asks for: momoElbn stopped the run after two cycles that showed the same thing, since the cause (below) wasn't the boot, and chose to move on to Phase 9B. The 5-cycle check can be completed once the quota is raised.
- Run by: momoElbn, with `go run ./bench/coldstart -stack dev -n 5` and opencode closed. Claude Code read the group's activity and the quota afterwards (read-only) and requested the quota increase on momoElbn's say-so.
- Setup: as in the entry above; the commit was 74f987d. Both cycles got a `g7e.4xlarge` in ca-central-1a.
- Figures from [bench/results/coldstart-2026-12-15.json](../bench/results/coldstart-2026-12-15.json) (the benchmark's own file; its third cycle is the one cut short by Ctrl-C) and [bench/results/coldstart-2026-12-15-activity.json](../bench/results/coldstart-2026-12-15-activity.json) (the group's activity and the Spot quota).

| Check | Result | Evidence |
|---|---|---|
| At least 5 cold starts with the full breakdown | 2 of 5 | From the wake to the first token: 1,463 s and 1,462 s. Of that, 913 s and 912 s passed before AWS launched the instance; from the launch, the first token came after 550 s and 551 s (ready at 548 s both times: agent at 106 and 104 s, weights from S3 at the same moment, vLLM image at 198 s). |
| GPU time billed matches the agent's uptime within 2 minutes per cycle | pass (2 cycles) | Billed 562.3 s against an uptime of 549 s, and 562.4 s against 550 s: 13 s and 12 s apart. |
| No Hugging Face traffic on boots after the first | pass | `mirrored` is false in both cycles: the weights came from the bucket. |

Findings:
- **A wake soon after the GPU stops waits for the old instance.** Each cycle woke the group right after the previous instance had been told to stop. A g7e took 363 to 403 s to terminate. The account's G Spot quota is 16 vCPUs, all of one g7e.4xlarge, and the stopping instance still counts against it. Every launch until then failed with `UnfulfillableCapacity`, four per cycle, with AWS waiting longer each time; the try that worked came 8 minutes after the one before. Some failures also came up to a minute after the old instance had left, so the quota is the likely cause, not a proven one: the next run with a 32-vCPU quota will tell. It hits real use too: anyone who wakes the GPU within minutes of an idle stop waits the same way.
- **What changed:** a request to raise the quota to 32 vCPUs (pending since 2026-12-15); the preflight (`init`, `up`, `status`) and `scripts/preflight.sh` warn when the quota is under twice the profile's largest type; `bench/coldstart` wakes the group only once it lists no instance, and records each cycle's failed launches and when its instance left.
- The launch-to-first-token time (550 s) is the boot itself. The time from a wake to the launch with no quota in the way isn't in a result file yet; the next cold-start run measures it.

## Phase 9B: the context sweep (2026-12-15)

- Result: **blocked**. No L4 or T4 Spot instance could be launched in ca-central-1, so no context was measured. momoElbn chose to merge the code and leave Phase 9B's live checks open until Spot capacity returns.
- Run by: momoElbn, with `scripts/check-budget-model.sh` (commits 36a069f to a9de60c). Claude Code read the group's launch errors and AWS's Spot placement scores afterwards (read-only).
- Files: [bench/results/spot-budget-gpu-2026-12-15.json](../bench/results/spot-budget-gpu-2026-12-15.json)

What happened:
- The stack was rebuilt (it had been removed after Phase 9), and the budget model's `UD-Q4_K_XL` files were mirrored from Hugging Face into the bucket on a CPU Spot instance: that part works, and the next try starts from the bucket.
- Every launch of the GPU failed with `UnfulfillableCapacity`: 16 of 16 attempts between 23:08 and 23:47 UTC, in ca-central-1a, 1b and 1d. The first ones offered g6.4xlarge, g6.2xlarge and gr6.4xlarge in 1a and 1b; after the profile gained g4dn.4xlarge and the group gained 1d (below), the same.
- AWS's Spot placement score (1 to 10, one instance) was 1 for every L4 and T4 type in every zone, and for g7e.2xlarge; g7e.4xlarge, the type Phase 9 ran on, scored 9.
- No G instance was running, so the 16-vCPU Spot quota wasn't the cause this time. The pools of the cheap GPUs had no Spot capacity for this account.

What changed in the code (PR #15):
- The profile became `budget-gpu`: g6.4xlarge, g6.2xlarge, gr6.4xlarge and g4dn.4xlarge (a T4).
- When a profile's types aren't all in every zone, the group lists them as allowed types and each zone launches those it has, so 1d's g6 pools are used.
- The sweep stops at the first failed `up`, and says when its contexts ran on different types.

Next: try again when an L4 or T4 pool scores well (`aws ec2 get-spot-placement-scores --instance-types g6.4xlarge g4dn.4xlarge --target-capacity 1 --single-availability-zone --region-names ca-central-1`), then run the four checks in order. Until then solo mode's default stays `qwen4-35b` on g7e.

## Phase 10B: hybrid mode on Bedrock (2026-12-17)

- Result: **pass** for Bedrock; the OpenRouter halves of the two checks are not run (momoElbn will run them after v0.1).
- Run by: momoElbn (Claude Code read the gateway log, `status`, `cost` and the group's activity history, and sent one of the `curl` requests of check 1).
- Setup: macOS, ca-central-1, branch `phase-10b-hybrid` (PR #20), opencode, `dev-tiny` on an `m7i.xlarge` CPU instance in place of the GPU, `--hybrid ergo`, the fallback Kimi K3.1 on Bedrock. The budget model could not be used: its Spot capacity was out (placement score 1 in every zone) and the Phase 10B build still had llama.cpp's flags that `--fit` refuses (fixed in PR #21).
- Files: none.

| Check | Result | Evidence |
|---|---|---|
| 1. Plan agent on Bedrock, GPU off | pass | `curl` to `vramless/ergo` answered with `X-Vramless-Backend: bedrock`; `status` showed the GPU off and the hybrid requests counted under `Planning`. |
| 2. The fallback called in us-east-1 (the `call_in` fix) | pass | A request for the GPU's model with the GPU off answered with `X-Vramless-Backend: bedrock` and a 200, and the group started an instance. |
| 3. In opencode: Plan on Ergo, Build on the GPU | pass | The gateway log has the plan requests with `"backend":"bedrock"` and `"hybrid":true`. A build request while the instance was starting has `"fallback_reason":"warming"`; the next, once `status` said READY, has `"backend":"gpu"` and no fallback reason, and the model answered as `dev-tiny` (Qwen) instead of Kimi. |
| 4. `cost --by model` splits hybrid from the fallback | pass | The `vramless/ergo` row has its requests under `HYBRID` and none under `FALLBACK`; the `Hybrid` line is apart from the `Frontier` line. |
| 5. OpenRouter | not run | After v0.1. |

Findings, and what happened to them:
- **`up` throws away an instance that is already warming.** After a request had woken the group, `up` set the desired capacity to 0 and back to 1, so the boot started again (issue #22).
- **Nothing noticed that an instance had been reclaimed or that an engine was crash-looping** in the budget-tier attempt the same morning (issue #22).
- `cost` and `status` print plain text; their layout is part of the UI work in issue #23.

## Phase 11D: the Terraform state in S3, on two computers (2026-12-19)

Run by the person on the MacBook (macOS, Homebrew) and the Windows PC (Scoop), both signed in to one account, stack `dev` (`qwen4-35b-budget`) in ca-central-1. First with a build of the branch (`phase11d-test`), then with the released v0.3.0. What each run showed is copied from the terminal; what was not run is said so.

| Check | Result | Evidence |
|---|---|---|
| 1. The MacBook, which set the stack up with an older version, updates and runs `up` | pass, in part | `~/.vramless/stacks/dev/` holds `terraform.tfstate.moved-to-s3` and no `terraform.tfstate`. With v0.3.0 `status` shows `dev · qwen4-35b-budget` and `up` asks nothing and builds nothing. Not captured: the line that says the state moved, and the `aws s3 ls` listing of `dev/`. |
| 2. The Windows PC, same account: `status`, `up`, `down` | pass, in part | The PC had no record of the stack, and `status` showed it with its model; its `stack.tfvars.json` held `served_name` `vramless/qwen4-35b-budget`. With v0.3.0 from Scoop, `up --budget` printed "AWS setup ready 18s" with no setup question, opencode opened, `down` turned the instance off. `aws ec2 describe-vpcs` with the stack's tag listed one VPC afterwards. Not captured: a request through the gateway. |
| 3. `down --remove` from the PC, then `up` on the Mac sets it up again | not run | The PC's `down --remove` ran once, in the clean-up of an old failed attempt (it moved that attempt's state to S3 and destroyed it). The Mac was not then set up again from nothing. |
| 4. Two `up`s at the same time | not run | The command line for it failed in PowerShell (an array that was passed on as single letters, not a vramless fault). |
| 5. `down --remove --purge` and `make cloud-leaks` | not run | |
| 6. A computer with no stack: the bucket is made only after the question; its four settings | not run | The bucket was made by the first run on this account, with no error from AWS, so AWS accepted the bucket policy next to the public-access block. The settings themselves were not read back. |

Findings:
- The "Instance starting" line printed `%!(EXTRA string=Bedrock)` on a terminal, on both computers. It dates from Phase 10; the fix is in pull request #39.
- The fallback and the plan agent are per computer: the PC showed Ergo 1.0 and the Mac Kimi K3.1 for the same stack, as `docs/multiple-computers.md` says for the config.

## Budget tier on G7 and the CUDA 13 image (2026-12-20)

- Result: **g7.4xlarge passes, the gr6.4xlarge regression passes, g7.2xlarge fails at 1M** and is dropped from the budget profile; the budget image moved to Strata's CUDA 13 flavor (D28). A follow-up check passed the g7.2xlarge at 524,288 (below), which is the Premium tier's compact variant (D29).
- Run by: Claude Code, on throwaway stacks (`g7x2`, `g7x4`, `gr6check`) beside the running `dev` stack, each on one instance type via `VRAMLESS_INSTANCE_TYPE` with a unique build version; the test stacks were removed with `down --remove` (never `--purge`) and the dev stack was not touched by the tests.
- Files: [budget-strata-g7-4xlarge-cuda13-2026-12-20.json](../bench/results/budget-strata-g7-4xlarge-cuda13-2026-12-20.json), [budget-strata-gr6-4xlarge-cuda13-2026-12-20.json](../bench/results/budget-strata-gr6-4xlarge-cuda13-2026-12-20.json), [budget-strata-g7-2xlarge-failed-2026-12-20.json](../bench/results/budget-strata-g7-2xlarge-failed-2026-12-20.json)

| Check | Result | Evidence |
|---|---|---|
| g7.4xlarge loads the budget model (`0.2.33-cuda13`) | pass | ready 4m55s after launch; 1,048,576 served; prefill 7,179.7 and decode 242.9 tokens/s (three runs each, ~16k-token prompt and 512 tokens) |
| gr6.4xlarge regression on `0.2.33-cuda13` | pass | ready 6m09s; 1,048,576 served; prefill 3,138.1 and decode 103.7 tokens/s — D24's CUDA 12 speeds on the same type were 3,168.5 / 102.6 |
| g7.2xlarge loads on `0.2.33-cuda12` | fail | the engine hung at "Loading the model… 30 s" and stayed silent 33m+; stopped by the operator |
| g7.2xlarge loads on `0.2.33-cuda13` | fail | the same hang, silent 35m+; the engine (0.1.84) is downloaded from Strata's signed update feed at boot, so the image flavor changed nothing |

Findings:
- **The g7.2xlarge hangs loading at 1M context on both image flavors**: the g7.4xlarge has the same GPU and loads at 1M in about two minutes; why 1M fails on the g7.2xlarge isn't established (32 GiB of RAM against the g7.4xlarge's 64 GiB and the gr6.4xlarge's 128 GiB is a hypothesis only). The g7.2xlarge **passes at 524,288** (below), so the Premium tier serves it at that context.
- **The Premium tier's live checks (D29), 2026-12-20:** the g7.2xlarge on a throwaway `g7x2` stack beside the running dev stack, `VRAMLESS_INSTANCE_TYPE=g7.2xlarge`, `VRAMLESS_CONTEXT=524288`: model ready 6m6s after launch, 524,288 served, prefill 6,977.2 and decode 245.7 tokens/s (`bench/results/budget-strata-g7-2xlarge-512k-2026-12-20.json`); the stack was removed with `down --remove` and the dev stack untouched. The g7.4xlarge's 1M result is in the check above.
- **The image flavor does not pin the engine**: the container downloads engine 0.1.84 from Strata's feed at boot. Pinning the image pins the base layer, not the engine that runs.
- The dev stack's instance was replaced during the session by its own idle timer (20:37 UTC) and a normal wake (20:52) — not by the tests, which only touched the throwaway stacks' groups.

## Phase 12: a team on one GPU, from two networks (2026-12-24)

- Result: **pass**
- Run by: Claude Code, at the person's request, on the stack `team-check` in ca-central-1. Laptop 1 was the MacBook, with a home folder of its own for the test. Laptop 2 was a temporary Linux machine (t3.small, us-east-1) with its own public address, home folder, gateway and opencode, deleted afterwards. Not covered: two people coding for hours, and a laptop that sleeps or changes network.
- The GPU: a g7e.2xlarge On-Demand, set by hand on the instance group, as AWS had no Spot capacity for it.
- Files: [team-capacity-2026-12-24.json](../bench/results/team-capacity-2026-12-24.json), [team-everyday-2026-12-24.json](../bench/results/team-everyday-2026-12-24.json), [team-coldstart-2026-12-24.json](../bench/results/team-coldstart-2026-12-24.json)

| Check | Result | Evidence |
|---|---|---|
| Laptop 2 joins with another `idle_timeout`, and again with a newer build | pass | the launch template's version and the recorded variables didn't change; its config took the team's 15m |
| Both are let in | pass | port 443 open to exactly the two addresses; laptop 2's rule, deleted by hand, was back in about 35 s |
| Both code at the same time | pass | an opencode session on each, started in the same second; the tests each one wrote pass |
| `status` and `team usage` | pass | both members, each with their own requests and tokens |
| `down` on laptop 2 while the GPU serves | pass | the instance stayed in service; `up` reconnected |
| The GPU turns off only when both are idle | pass | laptop 1's last request at about 04:29 UTC, laptop 2's at 04:37:45; the instance group went to 0 at 04:52:53 and stayed there with both gateways running |
| `team context`, `team leave`, joining again | pass | the address left the security group; a `down` after leaving kept the GPU |
| Refusals: a solo `up`, `--tier budget`, `--gpu off`, a second team, `--team-update` with a member connected, `down --remove` answered no | pass | each named what to run, and changed nothing |

Findings:
- Everyone who wasn't asked for a name joined as "member" on macOS and Linux. The default is the login name now.
- `bench/team` replaced a conversation's last message instead of adding to it, which no coding agent does, and the engine then read the whole context again. Its conversations grow now; the thresholds weren't changed.
- A teammate who opens a 1M context slows the others to about 11 tokens/s while it is read (49 s). Nothing limits that yet.

## Phase 12B: Muse Glimmer 1.5 on the Premium tier (2026-12-24)

- Result: **pass**. The model is enabled in the Premium tier at 1,048,576 tokens (D32).
- Run by: Claude Code, at momoElbn's request, on a throwaway stack (`glimmer`), Spot, ca-central-1a, removed afterwards with `down --remove` (never `--purge`).
- Files: [premium-glimmer-g7-4xlarge-2026-12-24.json](../bench/results/premium-glimmer-g7-4xlarge-2026-12-24.json), [context-muse-glimmer-1.5-premium-1m-2026-12-24.json](../bench/results/context-muse-glimmer-1.5-premium-1m-2026-12-24.json)

| Check | Result | Evidence |
|---|---|---|
| Ready on a g7.4xlarge | pass | ready 555 s after launch, on a first boot |
| Context | pass | vLLM's `/v1/models` says 1,048,576 |
| Three opencode tasks (an edit across files, tests, a refactor) | pass | 39 tool calls, none failed; `go vet` and `go test` pass after each |
| Speed | measured | 4885.0 to 4994.4 tokens/s reading an 18k-token prompt, 94.1 to 103.2 writing prose and 229.0 to 261.3 writing code |
| Password found in 91,471 tokens | pass | first token after 25.175 s |
| Password found in 247,793 tokens | pass | first token after 107.625 s |
| Password found in 496,297 tokens | pass | first token after 340.627 s |
| Password found in 946,714 tokens | pass | first token after 1078.3 s |
| Nothing left running | pass | no instance, volume, VPC or security group of `glimmer` remains; `make cloud-leaks` still lists the `dev` and `team-check` stacks, and stale tag entries of `glimmer` |

Findings:
- The gateway's user service didn't start on this test rig: launchd doesn't pass on the `HOME` the rig had changed, so the service read the real config, which has no `glimmer` stack. `vramless serve` was run by hand instead. A normal setup isn't affected.
- Reading slows as the prompt grows, so a prompt near 1M tokens takes minutes before its first token.

## Phase 12B: Muse Glimmer 1.5 at 512K on the Premium tier (2026-12-25)

- Result: **pass**. `muse-glimmer-1.5-premium-512k` is enabled (D37).
- Run by: Claude Code, at momoElbn's request, on a throwaway stack (`glimmer512`), Spot, ca-central-1d, removed afterwards with `down --remove` (never `--purge`).
- Files: [premium-glimmer-g7-2xlarge-512k-2026-12-25.json](../bench/results/premium-glimmer-g7-2xlarge-512k-2026-12-25.json), [context-muse-glimmer-1.5-premium-512k-2026-12-25.json](../bench/results/context-muse-glimmer-1.5-premium-512k-2026-12-25.json)

| Check | Result | Evidence |
|---|---|---|
| Ready on a g7.2xlarge | pass | ready 599 s after `up` began waiting, on a first boot |
| Context | pass | vLLM serves 524,288 |
| Three opencode tasks (an edit across files, tests, a refactor) | pass | 40 tool calls, none failed; `go vet` and `go test` pass after each |
| Speed | measured | 4881.7 to 5041.8 tokens/s reading an 18k-token prompt, 88.5 to 109.5 writing prose and 221.4 to 251.5 writing code |
| Password found in 98,409 tokens | pass | first token after 27.479 s |
| Password found in 247,635 tokens | pass | first token after 106.118 s |
| Password found in 475,317 tokens | pass | first token after 312.703 s |

## Phase 12B: Muse Glimmer 1.5 on the Team tier (2026-12-25)

- Result: **pass**. `muse-glimmer-1.5-team-1m` is enabled (D37).
- Run by: Claude Code, at momoElbn's request, on a throwaway stack (`team-ohio`), a g7e.2xlarge on Spot in us-east-2c: the first GPU Vramless ran in a US region. AWS refused five times before it started one.
- Files: [team-capacity](../bench/results/glimmer-team-first-settings-capacity-2026-12-25.json), [team-everyday](../bench/results/glimmer-team-first-settings-everyday-2026-12-25.json), [team-opencode](../bench/results/glimmer-team-first-settings-opencode-2026-12-25.json)

| Check | Result | Evidence |
|---|---|---|
| Ready, with a 1M context | pass | ready in 11m41s on a first boot; prompts of up to 1,007,533 tokens answered |
| Three opencode tasks | pass | 39 tool calls, none failed; `go vet` and `go test` pass after each |
| Full contexts | measured | 4 people at 1M, 9 at 512K: 8 context units. One more fails on the wait for the first token, over 10 s |
| Conversations of 100,000 tokens | measured | passes with 24 people, fails with 32 |

Findings:
- `bench/team` read some answers as 0 tokens/s: vLLM's parser held back text after the first piece. Speeds now come from the engine's own token counts, each answer has exactly 512 tokens, and the thresholds weren't changed. Two earlier runs were thrown away.
- While a teammate loaded 471,754 tokens (105 s), four others fell from 113 to 5 tokens/s.
- Not checked in a US region: the default model, and a fallback through a `us` profile (Phase 11B).

## Phase 12B: Muse Glimmer 1.5 at 512K on the Budget tier (2026-12-25)

- Result: **pass**. `muse-glimmer-1.5-budget-512k` is enabled (D38).
- Run by: Claude Code, at momoElbn's request, on a throwaway stack (`glimmer-oh`), a g6.2xlarge on Spot in us-east-2a. The g6.4xlarge and gr6.4xlarge, with the same GPU, weren't tested.
- Files: [budget-glimmer-g6-2xlarge-512k-2026-12-25.json](../bench/results/budget-glimmer-g6-2xlarge-512k-2026-12-25.json), [context-muse-glimmer-1.5-budget-512k-2026-12-25.json](../bench/results/context-muse-glimmer-1.5-budget-512k-2026-12-25.json), and with an uncompressed cache, in us-east-1a: [budget-glimmer-g6-2xlarge-512k-fp16-2026-12-25.json](../bench/results/budget-glimmer-g6-2xlarge-512k-fp16-2026-12-25.json)

| Check | Result | Evidence |
|---|---|---|
| Ready on a g6.2xlarge | pass | ready 320 s after the launch request |
| Context | pass | Strata serves 524,288 |
| Three opencode tasks (an edit across files, tests, a refactor) | pass | 40 tool calls, none failed; `go vet` and `go test` pass after each |
| Speed | measured | 1203.9 to 1219.3 tokens/s reading an 18k-token prompt, 27.1 to 31.0 writing prose and 58.7 to 65.9 writing code |
| Password found in 98,398 tokens | pass | first token after 104.082 s |
| Password found in 247,624 tokens | pass | first token after 377.385 s |
| Password found in 475,306 tokens | pass | first token after 1056.949 s |

Findings:
- Strata warns that 512K is more than the model was trained on. It isn't: Meta's `config.json` has 1,048,576.
- `up` called every Budget model Qwen4 35B-A3B. It now says the family of the model it deploys.
- With the uncompressed cache the three tasks passed too, and prompts of up to 247,624 tokens. The run was stopped before the 475,000-token prompt finished.

## Phase 12B: Muse Glimmer 1.5 on the Team tier, faster settings (2026-12-25)

- Result: **pass**. The Team entry has the new settings (D39).
- Run by: Claude Code, at momoElbn's request, on a throwaway stack (`team-va`), a g7e.2xlarge on Spot in us-east-1c, in two sessions.
- Files: [team-capacity](../bench/results/team-capacity-muse-glimmer-1.5-team-1m-2026-12-25.json), [team-everyday](../bench/results/team-everyday-muse-glimmer-1.5-team-1m-2026-12-25.json), [team-opencode](../bench/results/team-opencode-muse-glimmer-1.5-team-1m-2026-12-25.json)

| Check | Result | Evidence |
|---|---|---|
| Three opencode tasks | pass | 35 tool calls, none failed; `go vet` and `go test` pass after each |
| Full contexts | measured | 4 people at 1M, 8 at 512K: 8 context units. A fifth at 1M fails on the wait for the first token, over 10 s. The run's time limit came during the ninth at 512K |
| Conversations of 100,000 tokens | measured | passes with 24 people, the most tried |
| Still answers correctly | pass | one simple question, before and after each benchmark |

Findings:
- A teammate loading a huge conversation still slows the others to a few tokens/s.
- A 4-bit KV cache was tried first and broke the model with 16 people: no text in any answer, with a healthy health check.

## Phase 11E: notifications on Windows (2026-12-27)

- Result: **pass** for `notify-test`. The handover from the Scheduled Task and the Do Not Disturb check are still open.
- Run by: Claude Code, on momoElbn's Windows 11 PC (build 26300), with a build of the branch `phase-11e-windows-notifications`. Nothing ran on AWS.

| Check | Result | Evidence |
|---|---|---|
| `vramless notify-test` shows both toasts, headed "Vramless" with its icon | pass | seen by momoElbn |
| Both stay in the notification center | pass | after two runs, Windows' history for `Vramless.Gateway` listed four toasts, two of each |
| No console window opens when the program has no console, like the gateway | pass | no new window while it ran; the same watch did see PowerShell started in a window of its own |

## Phase 12B: Mistral 5 Nano on the Premium and Team tiers (2027-01-01)

- Result: **pass** on both. `mistral-5-nano-premium-1m` and `mistral-5-nano-team-1m` are enabled (D102). Budget wasn't tested.
- Run by: Claude Code, at momoElbn's request, on two throwaway stacks, both on Spot and removed afterwards with `down --remove` (never `--purge`): `nano-prem`, a g7.4xlarge in ca-central-1a, and `nano-team`, g7e.2xlarge in us-east-1b, 1c and 1d.
- Files: [premium](../bench/results/premium-mistral-5-nano-g7-4xlarge-2027-01-01.json), [team-opencode](../bench/results/team-opencode-mistral-5-nano-team-1m-2027-01-01.json), [team-capacity](../bench/results/team-capacity-mistral-5-nano-team-1m-2027-01-01.json), [team-everyday](../bench/results/team-everyday-mistral-5-nano-team-1m-2027-01-01.json), and both models' evals in `evals/results/`

| Check | Premium | Team |
|---|---|---|
| Ready, on a first boot | 313 s after launch | first answer 745 s and 756 s after the wake |
| Context served | 1,048,576 | 1,048,576 |
| Speed | 3844.6 to 3916.1 tokens/s reading a 19k-token prompt, 165.0 to 178.4 writing prose, 188.7 to 204.1 writing code | 9275.3 to 9743.5 reading, 91.7 to 101.6 writing prose, 101.0 to 110.8 writing code |
| A made-up picture | pass, read on the CPU | pass |
| Hidden text found | 100,163, 470,869 and 962,123 tokens; the last after 366.359 s | 100,171, 470,855 and 952,617 tokens; the last after 173.006 s |
| Three opencode tasks | pass, 42 tool calls, none failed | pass, 38 tool calls, none failed |
| Evals | coding 30 of 30, conformance 49 of 50 | coding 30 of 30, conformance 49 of 50 |
| Full contexts | one person | 3 people at 1M; 8 at 512K, when the run's time limit came during the ninth |
| Conversations of 100,000 tokens | one person | passes with 24 people, fails with 32 |

Findings:
- Team was first started for text only, and everyday use was measured then. The rest was run again with pictures on, which takes about 3 GiB from the contexts.
- At 944,723 tokens the text-only Team start refused to repeat a hidden password. Team's recall was then checked with a harmless build label.
- A fourth person at 1M on Team makes vLLM read whole contexts again: that step was stopped by hand.
- The evals' one miss on each tier was a valid-json case where the model looked at the project's files first. So neither passes D91's gate.
- The test programs were killed once when the app restarted. The GPU turned itself off after its 20 idle minutes, and the evals went on from their file with `-resume`.
