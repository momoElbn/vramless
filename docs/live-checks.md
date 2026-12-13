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
- What changed because of it: section 5 found Canada-only profiles (`ca.*`) for Claude Sonnet 5.5, Claude Haiku 5.5 and Nova Lite. The fallback is now Sonnet 5.5 through `ca.anthropic.claude-sonnet-5-5` (VRAMLESS.md, D8). Its cross-region TPM quota is 0, so a quota request is needed; then re-run this check.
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
