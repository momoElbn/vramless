# Security headers CloudFront adds to every response. The CSP is site/csp.txt, the file
# the site's own tests serve the pages with, so a violation shows up before a deploy.

locals {
  csp = join("; ", compact([
    for line in split("\n", file(var.csp_file != "" ? var.csp_file : "${path.module}/../../../site/csp.txt")) : trimspace(line)
  ]))
}

resource "aws_cloudfront_response_headers_policy" "page" {
  #checkov:skip=CKV_AWS_259:HSTS is on for two years. includeSubDomains and preload would commit every future subdomain of vramless.com to HTTPS, which is the person's call to make later.
  name    = "${var.project}-site-headers"
  comment = "Security headers for the site's pages"

  security_headers_config {
    content_security_policy {
      content_security_policy = local.csp
      override                = true
    }

    content_type_options {
      override = true
    }

    frame_options {
      frame_option = "DENY"
      override     = true
    }

    referrer_policy {
      referrer_policy = "strict-origin-when-cross-origin"
      override        = true
    }

    strict_transport_security {
      access_control_max_age_sec = 63072000
      include_subdomains         = false
      preload                    = false
      override                   = true
    }
  }

  custom_headers_config {
    items {
      header   = "Permissions-Policy"
      value    = "camera=(), microphone=(), geolocation=(), payment=(), usb=()"
      override = true
    }
  }
}
