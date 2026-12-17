# One-time stack: creates the S3 bucket that stores the site stack's Terraform state.
# Run it once with local state, then point ../site/backend.hcl at the bucket it outputs.

terraform {
  required_version = ">= 1.15.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
  }
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      "vramless:site"    = "true"
      "vramless:version" = "site-bootstrap"
    }
  }
}

variable "region" {
  description = "Region for the state bucket. Keep it the same as the main stack."
  type        = string
  default     = "ca-central-1"
}

variable "project" {
  description = "Short name used in resource names and tags."
  type        = string
  default     = "vramless-site"
}

data "aws_caller_identity" "current" {}

resource "aws_s3_bucket" "state" {
  #checkov:skip=CKV_AWS_18:The state bucket's access is in CloudTrail; a second bucket for access logs isn't worth it for one person.
  #checkov:skip=CKV_AWS_144:State is versioned for 90 days; replication across regions isn't needed for a site that rebuilds from git.
  #checkov:skip=CKV_AWS_145:SSE-S3 encrypts the state; a KMS key costs money every month.
  #checkov:skip=CKV2_AWS_62:Nothing reacts to state changes.
  bucket = "${var.project}-tfstate-${data.aws_caller_identity.current.account_id}"

  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_s3_bucket_versioning" "state" {
  bucket = aws_s3_bucket.state.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_public_access_block" "state" {
  bucket                  = aws_s3_bucket.state.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

# Old state versions are kept 90 days so a bad apply can be rolled back.
resource "aws_s3_bucket_lifecycle_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    id     = "expire-old-state-versions"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration {
      noncurrent_days = 90
    }

    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

output "state_bucket" {
  value = aws_s3_bucket.state.bucket
}

output "backend_hcl" {
  description = "Paste into infra/backend.hcl"
  value       = <<-EOT
    bucket       = "${aws_s3_bucket.state.bucket}"
    key          = "${var.project}/terraform.tfstate"
    region       = "${var.region}"
    encrypt      = true
    use_lockfile = true
  EOT
}
