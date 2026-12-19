# The solo stack: one person, one Spot instance that scales between 0 and 1.
# The CLI embeds and applies this module (PLAN.md, Contracts: Terraform module).

terraform {
  required_version = ">= 1.15.0"

  # Partial config: the CLI fills it in at init, with the account's state bucket
  # and the stack's key (PLAN.md, Phase 11D), so that every computer sees the
  # same stack. Without a bucket the CLI takes this line out and keeps the state
  # in the stack's directory.
  backend "s3" {}

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
  }
}

provider "aws" {
  region = var.region

  # Every resource carries the three tags. The Auto Scaling group and the
  # launch template's tag_specifications set them again: default_tags don't
  # reach those.
  default_tags {
    tags = local.tags
  }
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

locals {
  tags = {
    "vramless:stack"   = var.stack
    "vramless:version" = var.vramless_version
    "vramless:managed" = "true"
  }

  prefix   = "vramless-${var.stack}"
  gpu_name = "${local.prefix}-gpu" # security group, launch template, ASG, role, log group
  gpu      = var.gpu_profile != "cpu"

  # One bucket per account and region, shared by that region's stacks.
  bucket     = "vramless-${data.aws_caller_identity.current.account_id}-${var.region}-models"
  bucket_arn = "arn:${data.aws_partition.current.partition}:s3:::${local.bucket}"

  ssm_prefix = "/vramless/${var.stack}"

  # Prefix of the ARNs that belong to this account and region.
  arn_account = "${var.region}:${data.aws_caller_identity.current.account_id}"
}
