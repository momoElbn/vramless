# The team table (Phase 12): the shared state of a Team-tier stack — the
# members, the context each reserves and what each has used. Made only when
# team = true, and destroyed with the stack. There is no per-member IAM here:
# the AWS account is the trust boundary, and every member uses their own
# existing credentials (PLAN.md, Phase 12). The API keys are not in this table:
# they stay in SSM, so no secret enters Terraform state.

resource "aws_dynamodb_table" "team" {
  count = var.team ? 1 : 0

  name         = "${local.prefix}-team"
  billing_mode = "PAY_PER_REQUEST" # on-demand: nothing bills while the team is idle
  hash_key     = "pk"

  attribute {
    name = "pk"
    type = "S"
  }

  # The rows are membership and usage counts, not secrets; the default
  # encryption at rest covers them, and a customer-managed key would bill every
  # month for a table of counters. The table is small and its rows can be
  # rebuilt from the usage database, so it carries no point-in-time recovery.
  server_side_encryption {
    enabled = true
  }

  tags = local.tags
}