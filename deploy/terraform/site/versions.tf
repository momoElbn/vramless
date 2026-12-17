# The product site (vramless.com): a private S3 bucket behind CloudFront, deployed by
# GitHub Actions through OIDC. The CLI never applies this module and `vramless down`
# never touches it: the person applies it once (PLAN.md, Phase 11).

terraform {
  required_version = ">= 1.15.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
  }

  # Partial config: the values live in backend.hcl (see backend.hcl.example).
  #   terraform init -backend-config=backend.hcl
  backend "s3" {}
}

provider "aws" {
  region = var.region

  # The site has its own tag, not vramless:stack or vramless:managed: those mark a GPU
  # setup that bills until it is deleted, which `make cloud-leaks` lists, and the site
  # is meant to stay up.
  default_tags {
    tags = local.tags
  }
}

# CloudFront only accepts ACM certificates from us-east-1.
provider "aws" {
  alias  = "us_east_1"
  region = "us-east-1"

  default_tags {
    tags = local.tags
  }
}
