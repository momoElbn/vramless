> Part of the [Vramless documentation](../README.md#documentation). The short version is in the README.

# Frontier models: fallback and hybrid

`vramless init` asks, with arrow keys, whether a frontier model should help your GPU model:

- **Fallback** (recommended): a frontier model answers while the GPU starts, when AWS reclaims the Spot machine, and when the GPU is full.
- **Fallback and hybrid**: hybrid also sends opencode's *plan* agent to a frontier model, while the *build* agent stays on your GPU. Planning never wakes the GPU, is billed per token, and `vramless status` and `vramless cost` show it apart from the fallback. It needs opencode 2.5.1 or later; `vramless up --hybrid <model>` or `--hybrid off` changes it.
- **Hybrid only**, or **neither** (every request waits for your GPU).

Then it asks where frontier models run:

| | Amazon Bedrock (recommended) | OpenRouter | Your own API |
|---|---|---|---|
| **What you need** | The AWS account Vramless already uses, with nothing to request from AWS for the default model, Amazon Ergo 1.0, its backups (DeepSeek V3.2 and MiniMax M2.5) or Kimi K3.1. Claude Haiku 5.5 and Sonnet 5.5 are listed too, marked red: a new account's quota for them is 0, so ask AWS to raise it first | An [OpenRouter](https://openrouter.ai) account with credits | Any OpenAI-compatible endpoint (HTTPS) and its key |
| **Setup** | `init` checks the quota and, if you agree, makes one small billed call | `init` opens your browser: sign in, click *Authorize*. No key to copy. | `init` asks for the URL, the model, where it runs requests, and the key (not shown as you type) |
| **Limits** | A new account's limits run out under steady use; the backups have their own and take over at once ([Kimi K3.1 alone](../bench/results/bedrock-agentic-2026-12-16.json), [with backups](../bench/results/bedrock-pool-2026-12-17.json)) | OpenRouter's, for each model; new accounts are limited for their first days | Your provider's |
| **Who bills you** | AWS, on the same bill | OpenRouter, from prepaid credits: a second bill next to AWS | Your provider |
| **Where requests go** | Bedrock in your account, which doesn't train on them or share them with the model's maker; Ergo runs in US Regions, the backups in us-east-1 only; only Claude Haiku 5.5 and Sonnet 5.5 have a Canada route, so `routing: country` from Canada turns frontier models off unless you name one of them (`--fallback haiku`) | Only to providers that keep nothing (zero data retention) and don't collect data: every request requires it, and fails rather than going elsewhere | Wherever your provider runs them, under its terms |
| **Spending limits** | AWS Budgets | You can set a cap for the Vramless key on the authorize page (or prefill one: `init --spending-cap <USD>`) | Your provider's |

**When the GPU takes over.** Once the GPU is ready again, the gateway sends a desktop notification (macOS and Linux): "GPU model is ready; new requests now use the GPU instead of the fallback." It appears only when the fallback answered a request while the GPU was unavailable, and once per handover. A fallback answer that is already streaming finishes on the frontier model; hybrid plan-agent requests stay on their chosen frontier model.

**Spot reclaim.** When AWS takes the GPU back, the gateway sends a second kind of notification after the fallback starts answering: "AWS reclaimed the GPU; new requests now use the fallback through Amazon Bedrock until the replacement is ready." It names OpenRouter or your API when that is where the fallback runs, and it appears once per reclaim. The replacement becoming ready produces the GPU-ready notification above.

**macOS notifications.** Vramless uses its own small helper app, `~/.vramless/Vramless.app`, so the banner has Vramless's name and icon rather than Script Editor's. macOS asks for notification permission the first time it runs; if notifications were denied, allow Vramless in System Settings → Notifications. Test both messages without AWS or a GPU with `vramless notify-test`. On Linux, install `notify-send` (libnotify).

**Backups (Bedrock).** When the frontier model refuses a request (its limit, or throttling), the gateway sends it at once to the next model in the stack's `backups`, DeepSeek V3.2, then MiniMax M2.5, and stays on the one that answered for a minute. Only when all of them refuse does it wait, at most 30 s, before the request waits for the GPU. `init --backups off` turns them off; `init --backups <models>` names others from `vramless models`, where backups are marked. AWS retires Kimi K2.5 and GLM 5 from Bedrock on 2027-04-25, so Vramless doesn't offer them from v0.5.4: a stack that still lists them skips them.

**`vramless models`** shows each frontier model with a green circle when your account can call it as it is (red when it needs a request to AWS, such as a quota of 0), a coding score, a cost level and the price per 1M tokens.

The GPU models in the boxes above it have the same score, so the two compare. It is of the models as released; Vramless runs compressed builds of them, which may do a little worse.

Bedrock with its backups suits a developer's fallback. For a team, or hybrid mode all day, OpenRouter, your own API, or higher Bedrock limits from AWS may suit better.

The keys are stored only in SSM in your AWS account (`/vramless/<stack>/openrouter-key`, `/vramless/<stack>/api/<name>/key`), never in a file, a log or opencode's config. `vramless down --remove` deletes them; an OpenRouter key also has to be revoked at [openrouter.ai/settings/keys](https://openrouter.ai/settings/keys).

On OpenRouter, also turn on **ZDR endpoints only** at [openrouter.ai/settings/privacy](https://openrouter.ai/settings/privacy): Vramless already asks for zero retention on every request, and this makes it the account's rule.

Choose a model with `vramless models`. Its Frontier box shows, for each model:
- a coding score: Terminal-Bench 4.1, the share of its terminal tasks the model finished, as run by [Artificial Analysis](https://artificialanalysis.ai/evaluations/terminalbench-4-1), or "not tested" (the backups haven't been run on it);
- a cost level, low, medium or high: the model's price for a typical request as a multiple of the cheapest model listed (on Bedrock, the cheapest that works on a new account; low under 2×, medium under 5×, high from 5×), weighed by your own last 30 days of use;
- the price per 1M tokens.

`--sort coding` and `--sort cost` reorder it, and `--provider` shows the other provider's box. The scores come from the newest `coding-<date>.json` in [bench/results/](../bench/results/).

**Context size.** On a stack with no GPU (`gpu: "off"`), `context` and `max_output` in `~/.vramless/config.yaml` set the token limits opencode is told for the model, in place of the catalog's. A smaller `context` makes opencode compact a session sooner, and on a model billed per token that makes each request cheaper. Run `vramless up` after editing the file: it rewrites opencode's config.

```yaml
stacks:
  dev:
    gpu: "off"
    fallback: kimi-k3.1
    context: 200000    # at most the model's own context, from its model card
    max_output: 32768  # below context; needed too when the card states no maximum, as for Kimi K3.1
```

Without these, a model whose card states no maximum output (Kimi K3.1) gets no limit in opencode's config, and opencode uses its own default. The gateway doesn't enforce the limits: they are what opencode plans around.

**Images.** Not every model reads them. Kimi K3.1, Claude Haiku 5.5 and Claude Sonnet 5.5 do; Amazon Ergo 1.0, DeepSeek V3.2 and MiniMax M2.5 don't (their Bedrock model cards list no image input, read 2026-12-18 and 2026-12-23). Bedrock refuses a whole request that carries an image to a model that can't read one, and opencode keeps the image in the conversation, so every later request would fail too. The gateway leaves the image out for those models and puts a note in its place, "an image was attached here, but this model can't read images", so the model can say so, and logs a warning. For work with screenshots, choose a model that reads them: `vramless init --gpu off --fallback kimi-k3.1`. The gateway doesn't pass documents either: send a PDF as text or as images. (Kimi K3.1's card also says Converse rejects PDF and HTML attachments.)

When the frontier provider still refuses a request after the backups and the short retry (credits used up, the key's cap reached, a new account's limit, throttling), the request waits for the GPU instead of failing, and the provider gets a rest of up to its `Retry-After`. `vramless status` shows the month's OpenRouter spend, the key's cap, and each refusal with its fix.

```sh
vramless init                         # the questions; Bedrock is the default
vramless init --provider openrouter --no-browser   # over SSH: open the link elsewhere, paste the code
pbpaste | vramless init --yes --provider api --api-name my-model --api-url https://api.example.com/v1 \
  --api-model their-model-name --api-location "where it runs" --fallback my-model --key-stdin
vramless models --sort coding
vramless status
```
