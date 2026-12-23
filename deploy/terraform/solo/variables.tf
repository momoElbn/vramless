# The CLI sets these from the config and the model catalog. Several end up in a
# shell script or an env file on the instance, so they are validated strictly.

variable "stack" {
  description = "Stack name, as in ~/.vramless/config.yaml."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{0,19}$", var.stack))
    error_message = "stack must be 1 to 20 lowercase letters, digits or hyphens, starting with a letter."
  }
}

variable "region" {
  description = "AWS region of the stack."
  type        = string
  default     = "ca-central-1"

  validation {
    condition     = can(regex("^[a-z]{2}(-[a-z]+)+-[0-9]+$", var.region))
    error_message = "region must be an AWS region name."
  }
}

variable "vramless_version" {
  description = "Version of the CLI applying the stack; the vramless:version tag."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9._+-]{1,128}$", var.vramless_version))
    error_message = "vramless_version must be 1 to 128 letters, digits or ._+- characters."
  }
}

variable "client_cidr" {
  description = "An address allowed to reach port 443, as a /32. Empty, the default, lets nothing in: the CLI and its gateway own the rule, and keep it on your current address."
  type        = string
  default     = ""

  validation {
    condition     = var.client_cidr == "" || (can(cidrnetmask(var.client_cidr)) && endswith(var.client_cidr, "/32") && var.client_cidr != "0.0.0.0/32")
    error_message = "client_cidr must be a single IPv4 address as a /32, such as 203.0.113.7/32."
  }
}

# --- the GPU profile, from the catalog ----------------------------------------

variable "gpu_profile" {
  description = "Catalog gpu_profile name. \"cpu\" has no GPU; every other profile does."
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9.-]*$", var.gpu_profile))
    error_message = "gpu_profile must be a catalog profile name."
  }
}

variable "instance_types" {
  description = "The profile's instance types, most preferred first."
  type        = list(string)

  validation {
    condition     = length(var.instance_types) > 0 && alltrue([for t in var.instance_types : can(regex("^[a-z][a-z0-9-]*\\.[a-z0-9-]+$", t))])
    error_message = "instance_types must list at least one EC2 instance type."
  }
}

variable "root_gb" {
  description = "The profile's encrypted root volume size in GiB."
  type        = number

  validation {
    condition     = var.root_gb >= 8 && floor(var.root_gb) == var.root_gb
    error_message = "root_gb must be a whole number of at least 8."
  }
}

variable "engine_links" {
  description = "Strata only: more names for the model's files, as local name => the repository's path of one of them. Strata finds a build's files by the names it pins."
  type        = map(string)
  default     = {}

  validation {
    condition     = alltrue([for name, p in var.engine_links : can(regex("^[A-Za-z0-9][A-Za-z0-9._-]*$", name)) && can(regex("^[A-Za-z0-9._/-]+$", p)) && !strcontains(p, "..")])
    error_message = "engine_links must map file names to repository paths."
  }
}

variable "spot_allocation_strategy" {
  description = "The group's Spot allocation strategy. Empty: capacity-optimized-prioritized (in the profile's order) when every type is offered in every zone, else price-capacity-optimized."
  type        = string
  default     = ""

  validation {
    condition     = contains(["", "price-capacity-optimized", "capacity-optimized", "capacity-optimized-prioritized", "lowest-price"], var.spot_allocation_strategy)
    error_message = "spot_allocation_strategy must be empty, price-capacity-optimized, capacity-optimized, capacity-optimized-prioritized or lowest-price."
  }
}

variable "ami_ssm_parameters" {
  description = "Public SSM parameters that hold the latest AMI ID. Both are Amazon Linux 2023 with root device /dev/xvda."
  type        = object({ cpu = string, gpu = string })
  default = {
    cpu = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"
    gpu = "/aws/service/deeplearning/ami/x86_64/base-oss-nvidia-driver-gpu-amazon-linux-2023/latest/ami-id"
  }
}

# --- what runs on the instance -------------------------------------------------

variable "model_repo" {
  description = "The model's Hugging Face repository (hf_repo)."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$", var.model_repo))
    error_message = "model_repo must be owner/name."
  }
}

variable "model_revision" {
  description = "The model's pinned commit SHA."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{40}$", var.model_revision))
    error_message = "model_revision must be the full 40-character commit SHA."
  }
}

variable "served_name" {
  description = "The model name the agent reports in /healthz."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9][A-Za-z0-9._/-]*$", var.served_name))
    error_message = "served_name must be letters, digits or ._/- characters."
  }
}

variable "engine" {
  description = "The model's engine: vllm (reads the weights from S3), llamacpp or strata (both read them from the instance's disk)."
  type        = string
  default     = "vllm"

  validation {
    condition     = contains(["vllm", "llamacpp", "strata"], var.engine)
    error_message = "engine must be vllm, llamacpp or strata."
  }
}

variable "engine_image" {
  description = "The engine's container image, pinned by digest."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9._/:-]+@sha256:[0-9a-f]{64}$", var.engine_image))
    error_message = "engine_image must be pinned as name@sha256:<64 hex digits>."
  }
}

variable "engine_args" {
  description = "The engine's arguments: for vLLM, those of `vllm serve` after the model's location and name; for llama.cpp, the catalog's args after the model's name. --host and --port are added on the instance."
  type        = list(string)

  validation {
    condition     = alltrue([for a in var.engine_args : can(regex("^[^\\r\\n]+$", a))])
    error_message = "engine_args must not be empty strings or contain line breaks."
  }
}

variable "model_files" {
  description = "Patterns of the repository's files to mirror (path.Match); empty means every file."
  type        = list(string)
  default     = []
  nullable    = false

  validation {
    condition     = alltrue([for p in var.model_files : can(regex("^[^,\\s]+$", p))])
    error_message = "model_files must not be empty or contain commas or spaces."
  }
}

variable "agent_source" {
  description = "Where the instance downloads vramless-agent: an s3:// or https:// URL. Empty means agent/<vramless_version>/vramless-agent in the models bucket."
  type        = string
  default     = ""

  validation {
    condition     = var.agent_source == "" || can(regex("^(s3|https)://[A-Za-z0-9._~/%?&=+-]+$", var.agent_source))
    error_message = "agent_source must be an s3:// or https:// URL."
  }
}

variable "agent_sha256" {
  description = "SHA-256 of the agent binary. When set, the instance refuses any other."
  type        = string
  default     = ""

  validation {
    condition     = var.agent_sha256 == "" || can(regex("^[0-9a-f]{64}$", var.agent_sha256))
    error_message = "agent_sha256 must be 64 lowercase hex digits."
  }
}

variable "idle_timeout" {
  description = "The agent turns the instance off after this long without a request."
  type        = string
  default     = "15m"

  validation {
    condition     = can(regex("^([0-9]+(\\.[0-9]+)?(ms|s|m|h))+$", var.idle_timeout))
    error_message = "idle_timeout must be a duration with units, such as 15m."
  }
}

variable "max_uptime" {
  description = "The agent turns the instance off after this long, busy or not."
  type        = string
  default     = "12h"

  validation {
    condition     = can(regex("^([0-9]+(\\.[0-9]+)?(ms|s|m|h))+$", var.max_uptime))
    error_message = "max_uptime must be a duration with units, such as 12h."
  }
}

# --- storage, alerts and chaos -------------------------------------------------

variable "create_bucket" {
  description = "Create the models bucket. False when it already exists, because another stack or an earlier one made it."
  type        = bool
  default     = true
}

variable "budget_usd" {
  description = "Monthly AWS Budget for the stack's tag, in USD. Null creates no budget."
  type        = number
  default     = null

  validation {
    condition     = var.budget_usd == null ? true : var.budget_usd > 0
    error_message = "budget_usd must be positive."
  }
}

variable "budget_email" {
  description = "Address alerted at 50, 80 and 100 % of the budget."
  type        = string
  default     = ""
}

variable "enable_chaos" {
  description = "Create the FIS experiment that interrupts the stack's Spot instance."
  type        = bool
  default     = false
}

# --- team ---------------------------------------------------------------------

variable "team" {
  description = "The stack is a Team-tier stack (Phase 12): add the DynamoDB table holding the shared state — members, their context reservations and their usage. No per-member IAM is created: the account is the trust boundary, and every member uses their own existing credentials."
  type        = bool
  default     = false
}
