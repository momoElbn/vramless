# What the instance may do. Each statement names its resources; where the
# service supports it, the resource must also carry this stack's tag. S3
# objects and log streams are scoped by ARN alone.

data "aws_iam_policy_document" "assume_ec2" {
  statement {
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "gpu" {
  statement {
    sid       = "ReadModelsAndAgent"
    actions   = ["s3:GetObject"]
    resources = ["${local.bucket_arn}/models/*", "${local.bucket_arn}/agent/*"]
  }

  statement {
    sid       = "ListModelsAndAgent"
    actions   = ["s3:ListBucket"]
    resources = [local.bucket_arn]

    condition {
      test     = "StringLike"
      variable = "s3:prefix"
      values   = ["models/*", "agent/*"]
    }
  }

  # For the Hugging Face mirror. Not under agent/: an instance can't replace
  # the binary the next one runs.
  statement {
    sid       = "MirrorModels"
    actions   = ["s3:PutObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"]
    resources = ["${local.bucket_arn}/models/*"]
  }

  statement {
    sid       = "ReadStackParameters"
    actions   = ["ssm:GetParameter"]
    resources = ["arn:${data.aws_partition.current.partition}:ssm:${local.arn_account}:parameter${local.ssm_prefix}/*"]

    condition {
      test     = "StringEquals"
      variable = "aws:ResourceTag/vramless:stack"
      values   = [var.stack]
    }
  }

  statement {
    sid       = "PublishCertificateHash"
    actions   = ["ssm:PutParameter"]
    resources = ["arn:${data.aws_partition.current.partition}:ssm:${local.arn_account}:parameter${local.ssm_prefix}/cert-sha256"]

    condition {
      test     = "StringEquals"
      variable = "aws:ResourceTag/vramless:stack"
      values   = [var.stack]
    }
  }

  statement {
    sid       = "WriteLogs"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["arn:${data.aws_partition.current.partition}:logs:${local.arn_account}:log-group:${local.gpu_name}:*"]
  }

  statement {
    sid     = "ScaleOwnGroup"
    actions = ["autoscaling:SetDesiredCapacity"]
    # The group's ARN holds an ID that is only known once it exists; its name
    # is this stack's alone.
    resources = ["arn:${data.aws_partition.current.partition}:autoscaling:${local.arn_account}:autoScalingGroup:*:autoScalingGroupName/${local.gpu_name}"]

    condition {
      test     = "StringEquals"
      variable = "aws:ResourceTag/vramless:stack"
      values   = [var.stack]
    }
  }
}

resource "aws_iam_role" "gpu" {
  name               = local.gpu_name
  description        = "Vramless instance for stack ${var.stack}"
  assume_role_policy = data.aws_iam_policy_document.assume_ec2.json
}

resource "aws_iam_role_policy" "gpu" {
  name   = local.gpu_name
  role   = aws_iam_role.gpu.id
  policy = data.aws_iam_policy_document.gpu.json
}

resource "aws_iam_instance_profile" "gpu" {
  name = local.gpu_name
  role = aws_iam_role.gpu.name
}
