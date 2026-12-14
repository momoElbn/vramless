# Optional: an AWS Fault Injection Service experiment that gives the stack's
# Spot instance the two-minute interruption notice (Phase 10). Creating the
# template costs nothing; starting an experiment is billed per action.

data "aws_iam_policy_document" "assume_fis" {
  count = var.enable_chaos ? 1 : 0

  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["fis.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }
}

data "aws_iam_policy_document" "chaos" {
  count = var.enable_chaos ? 1 : 0

  statement {
    sid       = "InterruptTaggedSpot"
    actions   = ["ec2:SendSpotInstanceInterruptions"]
    resources = ["arn:${data.aws_partition.current.partition}:ec2:${local.arn_account}:instance/*"]

    condition {
      test     = "StringEquals"
      variable = "aws:ResourceTag/vramless:stack"
      values   = [var.stack]
    }
  }

  statement {
    sid       = "FindInstances"
    actions   = ["ec2:DescribeInstances"]
    resources = ["*"] # Describe actions can't be limited to resources
  }
}

resource "aws_iam_role" "chaos" {
  count = var.enable_chaos ? 1 : 0

  name               = "${local.prefix}-chaos"
  description        = "FIS Spot interruption for stack ${var.stack}"
  assume_role_policy = data.aws_iam_policy_document.assume_fis[0].json
}

resource "aws_iam_role_policy" "chaos" {
  count = var.enable_chaos ? 1 : 0

  name   = "${local.prefix}-chaos"
  role   = aws_iam_role.chaos[0].id
  policy = data.aws_iam_policy_document.chaos[0].json
}

resource "aws_fis_experiment_template" "spot_interruption" {
  #checkov:skip=CKV_AWS_364:Experiment logging isn't needed: the agent logs the notice it receives.
  count = var.enable_chaos ? 1 : 0

  description = "Interrupt the Vramless Spot instance of stack ${var.stack}"
  role_arn    = aws_iam_role.chaos[0].arn

  stop_condition {
    source = "none"
  }

  action {
    name      = "interrupt"
    action_id = "aws:ec2:send-spot-instance-interruptions"

    parameter {
      key   = "durationBeforeInterruption"
      value = "PT2M"
    }

    target {
      key   = "SpotInstances"
      value = "stack"
    }
  }

  target {
    name           = "stack"
    resource_type  = "aws:ec2:spot-instance"
    selection_mode = "ALL"

    resource_tag {
      key   = "vramless:stack"
      value = var.stack
    }

    filter {
      path   = "State.Name"
      values = ["running"]
    }
  }

  tags = { Name = "${local.prefix}-spot-interruption" }
}
