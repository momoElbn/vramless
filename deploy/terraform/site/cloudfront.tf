locals {
  # AWS's managed policy "Managed-CachingOptimized". Its ID is the same in every account,
  # and naming it here keeps `plan` from having to read it.
  caching_optimized_policy_id = "658327ea-f89d-4fab-a63d-7e88639e58f6"
}

resource "aws_cloudfront_origin_access_control" "site" {
  name                              = "${var.project}-site"
  description                       = "Lets CloudFront sign requests to the private site bucket"
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

# Runs at the edge on every request: www goes to the bare domain with a 301, and a
# directory or an extensionless path becomes its index.html (S3 doesn't do that
# behind a private origin). The query string is dropped on a redirect on purpose.
resource "aws_cloudfront_function" "router" {
  name    = "${var.project}-site-router"
  runtime = "cloudfront-js-2.0"
  comment = "www redirect and directory indexes"
  publish = true
  code    = <<-EOT
    function handler(event) {
      var request = event.request;
      var host = request.headers.host ? request.headers.host.value : "";
      %{if local.www_enabled}
      if (host === "www.${var.domain_name}") {
        return {
          statusCode: 301,
          statusDescription: "Moved Permanently",
          headers: {
            location: { value: "https://${var.domain_name}" + request.uri },
            "cache-control": { value: "public, max-age=3600" }
          }
        };
      }
      %{endif}
      var uri = request.uri;
      if (uri.endsWith("/")) {
        request.uri = uri + "index.html";
      } else if (uri.lastIndexOf(".") < uri.lastIndexOf("/")) {
        return {
          statusCode: 301,
          statusDescription: "Moved Permanently",
          headers: { location: { value: uri + "/" } }
        };
      }
      return request;
    }
  EOT
}

resource "aws_cloudfront_distribution" "site" {
  #checkov:skip=CKV_AWS_86:Access logging needs a log bucket; a static site's traffic is in CloudFront's reports.
  #checkov:skip=CKV_AWS_68:A WAF costs a monthly fee, and the site has no dynamic input, form or API to protect.
  #checkov:skip=CKV2_AWS_47:There is no WAF, and nothing on the site parses Log4j-style input.
  #checkov:skip=CKV_AWS_310:One origin: a private bucket. Failover would need a second bucket in another region.
  #checkov:skip=CKV_AWS_374:The site is public worldwide; blocking countries isn't a goal.
  enabled             = true
  is_ipv6_enabled     = true
  http_version        = "http2and3"
  comment             = "${var.project} product site"
  default_root_object = "index.html"
  price_class         = var.price_class
  aliases             = local.aliases

  origin {
    origin_id                = "s3-site"
    domain_name              = aws_s3_bucket.site.bucket_regional_domain_name
    origin_access_control_id = aws_cloudfront_origin_access_control.site.id
  }

  default_cache_behavior {
    target_origin_id           = "s3-site"
    viewer_protocol_policy     = "redirect-to-https"
    allowed_methods            = ["GET", "HEAD"]
    cached_methods             = ["GET", "HEAD"]
    compress                   = true
    cache_policy_id            = local.caching_optimized_policy_id
    response_headers_policy_id = aws_cloudfront_response_headers_policy.page.id

    function_association {
      event_type   = "viewer-request"
      function_arn = aws_cloudfront_function.router.arn
    }
  }

  # Without s3:ListBucket, S3 answers 403 for a missing key. Show the 404 page, with a 404.
  custom_error_response {
    error_code            = 403
    response_code         = 404
    response_page_path    = "/404.html"
    error_caching_min_ttl = 60
  }

  custom_error_response {
    error_code            = 404
    response_code         = 404
    response_page_path    = "/404.html"
    error_caching_min_ttl = 60
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = !local.use_domain
    acm_certificate_arn            = local.use_domain ? one(aws_acm_certificate_validation.site[*].certificate_arn) : null
    ssl_support_method             = local.use_domain ? "sni-only" : null
    minimum_protocol_version       = "TLSv1.2_2021" # applies to the custom domain; the default *.cloudfront.net certificate ignores it
  }
}
