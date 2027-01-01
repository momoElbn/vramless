# Vramless developer commands. Rules for agents are in CLAUDE.md and PLAN.md.

SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := build

MODULE := github.com/momoElbn/vramless
# Relative: make and the shell would cut the checkout's path at a space.
BIN    := bin

# Release builds pass VERSION=vX.Y.Z. Without it the binaries report the
# version and commit the Go toolchain stamps from git.
VERSION ?=
LDFLAGS := $(if $(VERSION),-X $(MODULE)/internal/version.Version=$(VERSION))

GOLANGCI_LINT_VERSION := v2.16.0
GOLANGCI_LINT := $(BIN)/tools/golangci-lint-$(GOLANGCI_LINT_VERSION)/golangci-lint

# Terraform tools for tf-lint and tf-test. CI pins their versions (ci.yml).
TERRAFORM ?= terraform
TFLINT    ?= tflint
CHECKOV   ?= checkov
TF_SOLO   := deploy/terraform/solo
# The product site's stacks (Phase 11): checked like the solo module, never embedded in the CLI.
TF_SITE   := deploy/terraform/site deploy/terraform/site-bootstrap
TFLINT_CONFIG := $(CURDIR)/deploy/terraform/.tflint.hcl

# Regions checked by cloud-leaks. "all" checks every enabled region.
REGIONS ?= ca-central-1

# Root documents copied into docs/architecture/ (PLAN.md, Phase 0).
ARCH_DOCS := PLAN.md VRAMLESS.md
define arch_copy
{ printf '<!-- Copy of %s at the repository root. Edit that file, then run `make docs`. -->\n\n' "$(1)"; cat "$(1)"; }
endef

.PHONY: build agent lint test tf-lint tf-test e2e-local eval-smoke bench-overhead cloud-leaks docs docs-check

## build: build bin/vramless and bin/vramless-agent (static, no CGO)
build: agent
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)/ ./cmd/...

## agent: the static linux/amd64 agent the CLI uploads to the models bucket (bin/linux-amd64/)
agent:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)/linux-amd64/vramless-agent ./cmd/vramless-agent

## lint: golangci-lint, shellcheck, and the docs/architecture copies
lint: docs-check $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run ./...
	@command -v shellcheck >/dev/null || { echo "shellcheck not found: brew install shellcheck (macOS) or apt-get install shellcheck (Linux)" >&2; exit 1; }
	shellcheck scripts/*.sh packaging/publish.sh packaging/windows/*.sh

## test: unit tests with the race detector
test:
	go test -race ./...

## tf-lint: terraform fmt and validate, tflint, checkov and shellcheck on the Terraform module
tf-lint:
	$(TERRAFORM) fmt -check -recursive -diff deploy/terraform
	$(TERRAFORM) -chdir=$(TF_SOLO) init -backend=false -input=false -lockfile=readonly
	$(TERRAFORM) -chdir=$(TF_SOLO) validate
	$(TFLINT) --init --config="$(TFLINT_CONFIG)"
	$(TFLINT) --chdir=$(TF_SOLO) --config="$(TFLINT_CONFIG)"
	$(CHECKOV) --directory $(TF_SOLO) --framework terraform --compact --quiet
	for d in $(TF_SITE); do \
		$(TERRAFORM) -chdir=$$d init -backend=false -input=false -lockfile=readonly && \
		$(TERRAFORM) -chdir=$$d validate && \
		$(TFLINT) --chdir=$$d --config="$(TFLINT_CONFIG)" && \
		$(CHECKOV) --directory $$d --framework terraform --compact --quiet; \
	done
	shellcheck $(TF_SOLO)/files/*.sh

## tf-test: plan the Terraform module against a fake AWS and check the plan (no account needed)
tf-test:
	VRAMLESS_TF_TEST=1 VRAMLESS_TERRAFORM=$(TERRAFORM) go test -count=1 ./test/terraform/

## e2e-local: gateway + opencode config against a local CPU model (starts deploy/dev/docker-compose.yml; E2E_BACKEND_URL uses your own server)
e2e-local:
	scripts/e2e-local.sh

## eval-smoke: CI conformance subset against local dev-tiny, then the same model with the wrong tool-call parser
eval-smoke:
	scripts/eval-smoke.sh

## bench-overhead: measure what the gateway adds, with the mock backend (writes bench/results/gateway-overhead-<date>.json)
bench-overhead:
	go run ./bench/overhead -out bench/results/gateway-overhead-$$(date +%F).json

## cloud-leaks: list AWS resources tagged vramless:managed=true (read-only)
cloud-leaks:
	scripts/cloud-leaks.sh $(REGIONS)

## docs: refresh the copies of PLAN.md and VRAMLESS.md in docs/architecture/
docs:
	@for f in $(ARCH_DOCS); do $(call arch_copy,$$f) > docs/architecture/$$f; done

docs-check:
	@for f in $(ARCH_DOCS); do \
	  $(call arch_copy,$$f) | cmp -s - docs/architecture/$$f || { echo "docs/architecture/$$f is out of date: run make docs" >&2; exit 1; }; \
	done

$(GOLANGCI_LINT):
	GOBIN="$(CURDIR)/$(dir $@)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
