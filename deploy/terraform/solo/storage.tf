# What stays while the instance is off: the weights, the logs, the certificate
# hash and the budget. The API key is not here: the CLI writes it to SSM, so it
# never enters Terraform state.

resource "aws_s3_bucket" "models" {
  #checkov:skip=CKV_AWS_18:Access logs would need a second bucket; the only principals are the owner and the instance.
  #checkov:skip=CKV_AWS_21:Weights can be downloaded again; versions would only add storage cost.
  #checkov:skip=CKV_AWS_144:A cache of public weights doesn't need a copy in another region.
  #checkov:skip=CKV_AWS_145:SSE-S3 is enough for public weights; a KMS key costs money every month.
  #checkov:skip=CKV2_AWS_62:Nothing consumes object events.
  count = var.create_bucket ? 1 : 0

  bucket = local.bucket
}

resource "aws_s3_bucket_public_access_block" "models" {
  count = var.create_bucket ? 1 : 0

  bucket                  = aws_s3_bucket.models[0].id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "models" {
  count = var.create_bucket ? 1 : 0

  bucket = aws_s3_bucket.models[0].id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "models" {
  count = var.create_bucket ? 1 : 0

  bucket = aws_s3_bucket.models[0].id

  # A mirror cut off by a Spot reclaim leaves parts that are billed until
  # removed.
  rule {
    id     = "abort-incomplete-multipart"
    status = "Enabled"

    filter {}

    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

resource "aws_cloudwatch_log_group" "gpu" {
  #checkov:skip=CKV_AWS_158:CloudWatch encrypts logs already; a KMS key costs money every month.
  #checkov:skip=CKV_AWS_338:Logs are for debugging a boot, not an audit trail; a week keeps them cheap.
  name              = local.gpu_name
  retention_in_days = 7
}

# Created here so that it is tagged and destroyed with the stack. The agent
# overwrites the value on every boot.
resource "aws_ssm_parameter" "cert_sha256" {
  #checkov:skip=CKV2_AWS_34:A certificate's hash is public: any client that connects can compute it.
  name        = "${local.ssm_prefix}/cert-sha256"
  description = "SHA-256 of the agent's certificate"
  type        = "String"
  value       = "unset"

  lifecycle {
    ignore_changes = [value]
  }
}

# Only spend tagged with this stack counts, once the vramless:stack cost
# allocation tag is activated in the Billing console.
resource "aws_budgets_budget" "monthly" {
  count = var.budget_usd == null ? 0 : 1

  name         = "${local.prefix}-monthly"
  budget_type  = "COST"
  time_unit    = "MONTHLY"
  limit_amount = tostring(var.budget_usd)
  limit_unit   = "USD"

  cost_filter {
    name   = "TagKeyValue"
    values = [format("user:vramless:stack$%s", var.stack)]
  }

  dynamic "notification" {
    for_each = var.budget_email == "" ? [] : [50, 80, 100]

    content {
      comparison_operator        = "GREATER_THAN"
      notification_type          = "ACTUAL"
      threshold                  = notification.value
      threshold_type             = "PERCENTAGE"
      subscriber_email_addresses = [var.budget_email]
    }
  }
}
