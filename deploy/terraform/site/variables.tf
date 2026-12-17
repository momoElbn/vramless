variable "region" {
  description = "Region for the S3 bucket and IAM. CloudFront itself is global."
  type        = string
  default     = "ca-central-1"
}

variable "project" {
  description = "Short name used in resource names."
  type        = string
  default     = "vramless"
}

variable "release" {
  description = "Goes into the vramless:version tag."
  type        = string
  default     = "site"
}

variable "github_repo" {
  description = "GitHub repository allowed to deploy, as owner/name."
  type        = string
  default     = "momoElbn/vramless"
}

variable "github_oidc_subject_prefix" {
  description = <<-EOT
    The repo part of the GitHub OIDC "sub" claim. Leave empty for the name form ("repo:owner/name").
    Repositories with immutable subjects use IDs instead; get yours with:
    gh api repos/<owner>/<repo>/actions/oidc/customization/sub --jq .sub_claim_prefix
  EOT
  type        = string
  default     = ""
}

variable "github_environment" {
  description = "GitHub Actions environment the deploy job runs in. Only that environment can assume the deploy role."
  type        = string
  default     = "production"
}

variable "create_github_oidc_provider" {
  description = "An AWS account can hold only one GitHub OIDC provider. Set to true only if the account has none yet."
  type        = bool
  default     = false
}

variable "domain_name" {
  description = "The site's domain, such as vramless.com. Empty serves the free *.cloudfront.net address."
  type        = string
  default     = ""
}

variable "redirect_www" {
  description = "Serve www.<domain_name> too, answering it with a 301 to the bare domain."
  type        = bool
  default     = true
}

variable "create_hosted_zone" {
  description = "Create the Route 53 hosted zone (a domain bought elsewhere). Set to false if Route 53 already has one, such as for a domain bought in Route 53."
  type        = bool
  default     = true
}

variable "hosted_zone_name" {
  description = "Route 53 public hosted zone that holds domain_name. Defaults to domain_name itself."
  type        = string
  default     = ""
}

variable "price_class" {
  description = "PriceClass_100 serves from North America and Europe edges only, the cheapest."
  type        = string
  default     = "PriceClass_100"
}

variable "csp_file" {
  description = "The Content-Security-Policy, one directive per line. Empty takes site/csp.txt of this repository, the file the site's tests serve the pages with."
  type        = string
  default     = ""
}
