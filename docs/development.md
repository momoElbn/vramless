# Development

> Part of the [Vramless documentation](../README.md#documentation).

Needs Go (the version in `go.mod`), `make` and `shellcheck`. The scripts also need AWS CLI v2.

```sh
make build        # bin/vramless, bin/vramless-agent, and the agent that `up` uploads
make agent        # the static linux/amd64 agent that runs on the GPU instance (bin/linux-amd64/)
make lint         # golangci-lint (installed into bin/tools on first run), shellcheck, docs copies
make test         # go test -race ./...
VRAMLESS_SYSTEMD_TEST=1 go test -run Systemd ./internal/service   # Linux: the gateway's service on your real systemd session
make tf-lint      # terraform fmt and validate, tflint, checkov (needs Terraform, tflint and checkov)
make tf-test      # plans the Terraform module against a fake AWS; no account needed
make cloud-leaks  # lists AWS resources tagged vramless:managed=true (read-only)
make e2e-local    # gateway + opencode config against a local CPU model (Docker; see below)
make eval-smoke   # CI conformance subset against local dev-tiny, then the wrong tool-call parser
make bench-overhead  # what the gateway adds, measured with the mock backend
export VRAMLESS_API_KEY=$(openssl rand -hex 32)            # clients send it as a bearer key; serve won't start without it
bin/vramless serve --backend-url http://127.0.0.1:8000/v1   # the gateway in front of any OpenAI-compatible server
scripts/preflight.sh ca-central-1   # can this account and region run Vramless?
```

## Local end-to-end

Everything except AWS can be tried on a laptop, with no cloud account and at no cost.

```sh
docker compose -f deploy/dev/docker-compose.yml up -d    # vLLM on the CPU, serving the catalog's dev-tiny on 127.0.0.1:8000
export VRAMLESS_API_KEY=$(openssl rand -hex 32)
bin/vramless serve --backend-url http://127.0.0.1:8000/v1 &
bin/vramless opencode configure                          # adds the "vramless" provider to opencode's config
opencode --standalone                                    # its own server, so it sees this shell's VRAMLESS_API_KEY
```

Plain `opencode` talks to a background service that keeps the environment it was started with. If that service was started without the key, the gateway answers 401 (`missing API key`): use `--standalone` as above, or run `opencode service restart` from the shell that has the key.

`dev-tiny` proves the connection, not the agent: a 1.5B model tends to write a tool call out as text instead of making it. For real work, serve a larger tool-capable model under the same name (see below).

`vramless opencode configure` edits opencode's global config (`~/.config/opencode/opencode.json`; `--project` edits the `opencode.json` in the current directory instead). It copies an existing file to `<file>.vramless-backup-<time>` first, keeps your other settings, and does nothing when run twice. The file holds `{env:VRAMLESS_API_KEY}`, never the key, and the model's token limits from the catalog. It supports opencode 2.x and stops with the block to paste for another major version, or for a `.jsonc` file with comments (rewriting it would drop them). The first start downloads the model weights into a Docker volume.

`VRAMLESS_OPENCODE_TEST=1 go test -run OpencodeKeeps ./internal/app` runs the real opencode, the version the app pins, first on `PATH`, against a pretend OpenRouter and checks that every request asks for zero data retention (D88).

`make e2e-local` does the same without opencode: it starts the compose file, configures a throwaway home directory, starts the gateway, sends a chat request that includes a tool definition (streamed and not) and checks that a well-formed tool call comes back. `go test ./test/e2e` runs the same checks against a fake backend, without Docker, as part of `make test`.

**If vLLM CPU doesn't run on your machine**, the gateway only needs an OpenAI-compatible URL ending in `/v1`. Use [llama.cpp's server](https://github.com/ggml-org/llama.cpp) or [Ollama](https://ollama.com), and give the model the name the gateway forwards, `dev-tiny` (the gateway sends the client's `model` as written):

```sh
llama-server -m <model.gguf> --alias dev-tiny --jinja -c 32768 --port 8000   # llama.cpp
ollama cp <model> dev-tiny                                                    # Ollama (serves http://127.0.0.1:11434/v1)
E2E_BACKEND_URL=http://127.0.0.1:8000/v1 make e2e-local                       # starts nothing, tests your server
```

Give the server at least 32768 tokens of context, which is what opencode is told `dev-tiny` has. Ollama's default can be much smaller: set `OLLAMA_CONTEXT_LENGTH=32768` for `ollama serve`, or `num_ctx` in the model's Modelfile. The model must support tool calls. `make e2e-local` asks for one with `tool_choice: required`; set `E2E_TOOL_CHOICE=auto` to leave the choice to the model.


## Try a build on AWS (CPU test model)

This creates resources that AWS bills. Sign in to AWS with a profile (`aws sso login` or `aws configure`), have [opencode](https://opencode.ai) 2.x installed, and run on macOS, Linux or Windows 11 (PowerShell). On Windows, `make` needs Git Bash or WSL; `go test ./...` and `go build ./...` run in PowerShell as they are.

```sh
make build                              # bin/vramless, and the agent it uploads
bin/vramless up --model dev-tiny --dry-run   # checks the account, shows the plan and what is billed; changes nothing
bin/vramless up --model dev-tiny        # creates what is missing, wakes the instance, opens opencode
bin/vramless status                     # the instance, the gateway, what to fix
bin/vramless down                       # turns the instance off now; the setup stays
bin/vramless down --remove              # deletes the setup, keeps the weights bucket (--purge deletes it too)
```

The instance turns itself off after 15 minutes without a request (`idle_timeout`), also when your laptop is closed. The gateway runs as a user service on 127.0.0.1:4141 and reads the API key from SSM; `up` gives the key to the opencode it starts and to nothing else. The first run installs a pinned Terraform into `~/.vramless/bin`.

## A build on a GPU (qwen4-35b)

Needs the Spot quota for G instances ("All G and VT Spot Instance Requests") at 8 vCPUs or more in the region; `vramless init` checks it.

```sh
bin/vramless up --model qwen4-35b --dry-run   # the plan, the estimate; changes nothing
bin/vramless up --model qwen4-35b             # the first run copies the weights from Hugging Face into your bucket, then starts the GPU
```

Later starts read the weights from the bucket. `--tier budget` serves the same model at 4-bit (UD-IQ4_XS, with the 8-bit n-gram table) on a much cheaper GPU (one L4) through [Strata](https://github.com/Niko1221/Strata), with 1,048,576 tokens of context; `--tier premium` serves it on one RTX PRO 4500. Its measured speed is in `bench/results/budget-strata-iq4-gemini-2026-12-17.json`.

## Evals

The runner scores a model as Vramless serves it: tool-call conformance, coding tasks, and speed. With `-stack` it reads the gateway and the API key, and changes nothing in AWS.

```sh
go run ./evals/run -base-url http://127.0.0.1:8000/v1 -model dev-tiny   # a local server
go run ./evals/run -stack eval-qwen                                      # a stack that is up
make eval-smoke                                                          # the CI subset, then the broken parser
```

`make eval-smoke` starts `deploy/dev/docker-compose.yml`, puts the gateway in front, and runs the cases in `evals/conformance/smoke`. It then starts `deploy/dev/docker-compose.broken.yml` and passes only when that run fails. The smoke cases ask for a tool call and run at temperature 0, so a small CPU model can pass them twice. They are not part of the suite hash.

A run waits for a server in trouble (a 5xx, a 429, an answer that breaks off) for about twenty minutes in all, then stops; `-resume <file>` goes on where it stopped, and refuses a file of another build, suite or output limit. Such trouble is never counted against the model; a request whose time runs out is (`docs/decisions.md`, D90).

A coding task is a folder of `evals/coding/testdata/tasks`: `task.json`, `repo/` (what the model gets), `hidden/` (the tests the check adds), `solution/`, and scripts in `right/` and `wrong/` that change the repository as a model might. `go test ./evals/coding` needs Docker: the untouched repository and every `wrong/` script have to fail the check, and the solution and every `right/` script have to pass it.
