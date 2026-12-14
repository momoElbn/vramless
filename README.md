# Vramless

> Big models, your cloud, zero idle cost.

> [!WARNING]
> **Under construction.** Nothing here works yet. The build follows [PLAN.md](PLAN.md), one phase per pull request.

Vramless runs open coding models such as Qwen4 35B-A3B on a GPU in **your own AWS account**, and you pay only while you use it. Coding agents like [opencode](https://opencode.ai) talk to it through an OpenAI-compatible API.

One command, `vramless up`:

1. creates a small, private stack in your AWS account: a network, a bucket for the model weights, and a Spot GPU machine that stays **off** until you need it;
2. starts a local gateway on your laptop that speaks the OpenAI API;
3. points opencode at that gateway.

The first request wakes the GPU. When you stop coding, the GPU turns itself off, even if your laptop is asleep. While the GPU is starting, or when AWS reclaims the Spot machine, requests can go to Claude Sonnet 5.5 on Amazon Bedrock in the same account, so opencode keeps working. In the default region (ca-central-1) those requests use a Canada-only route; `--fallback off` keeps everything in your stack's region.

Your prompts and code go only to machines in your own AWS account. Vramless is not a hosted service and sends no telemetry.

Small teams can share one GPU (team mode), and teams that already run EKS can install it there (cluster mode).

## Documents

- [VRAMLESS.md](VRAMLESS.md): what the product is, who it is for, and why it is designed this way.
- [PLAN.md](PLAN.md): the build plan, phase by phase.
- [docs/architecture/](docs/architecture/): diagrams.

## Development

Needs Go (the version in `go.mod`), `make` and `shellcheck`. The scripts also need AWS CLI v2.

```sh
make build        # bin/vramless and bin/vramless-agent
make lint         # golangci-lint (installed into bin/tools on first run), shellcheck, docs copies
make test         # go test -race ./...
make cloud-leaks  # lists AWS resources tagged vramless:managed=true (read-only)
export VRAMLESS_API_KEY=$(openssl rand -hex 32)            # clients send it as a bearer key; serve won't start without it
bin/vramless serve --backend-url http://127.0.0.1:8000/v1   # the gateway in front of any OpenAI-compatible server
scripts/preflight.sh ca-central-1   # can this account and region run Vramless?
```

## License

[Apache-2.0](LICENSE)
