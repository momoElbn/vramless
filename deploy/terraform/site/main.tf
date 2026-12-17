data "aws_caller_identity" "current" {}

locals {
  account_id    = data.aws_caller_identity.current.account_id
  use_domain    = var.domain_name != ""
  www_enabled   = local.use_domain && var.redirect_www
  aliases       = local.use_domain ? concat([var.domain_name], local.www_enabled ? ["www.${var.domain_name}"] : []) : []
  zone_name     = var.hosted_zone_name != "" ? var.hosted_zone_name : var.domain_name
  bucket_name   = "${var.project}-site-${local.account_id}"
  site_hostname = local.use_domain ? var.domain_name : aws_cloudfront_distribution.site.domain_name

  tags = {
    "vramless:site"    = "true"
    "vramless:version" = var.release
  }
}
