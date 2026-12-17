# Only created when var.domain_name is set.
#
# Hosted zone: by default Terraform creates it (domains bought outside Route 53, e.g. Namecheap).
# Point the registrar's nameservers at the `name_servers` output, then the certificate can validate.
# If the domain was bought in Route 53, a zone already exists: set create_hosted_zone = false.
#
# www: www.<domain> is on the certificate and the distribution, and the router function
# (cloudfront.tf) answers it with a 301 to the bare domain, so there is one canonical address.

resource "aws_route53_zone" "site" {
  #checkov:skip=CKV2_AWS_38:DNSSEC needs a KMS key and a DS record at the registrar; it can be added later.
  #checkov:skip=CKV2_AWS_39:DNS query logging needs a log group in us-east-1; the site has no DNS secret to watch for.
  count   = local.use_domain && var.create_hosted_zone ? 1 : 0
  name    = local.zone_name
  comment = "Managed by Terraform (${var.project})"

  # Deleting the zone changes its nameservers and takes the site offline until the registrar is updated.
  lifecycle {
    prevent_destroy = true
  }
}

data "aws_route53_zone" "site" {
  count        = local.use_domain && !var.create_hosted_zone ? 1 : 0
  name         = local.zone_name
  private_zone = false
}

locals {
  zone_id = one(concat(aws_route53_zone.site[*].zone_id, data.aws_route53_zone.site[*].zone_id))

  # every hostname x record type that points at CloudFront
  alias_records = {
    for pair in setproduct(local.aliases, ["A", "AAAA"]) : "${pair[0]}-${pair[1]}" => { name = pair[0], type = pair[1] }
  }
}

resource "aws_acm_certificate" "site" {
  count                     = local.use_domain ? 1 : 0
  provider                  = aws.us_east_1
  domain_name               = var.domain_name
  subject_alternative_names = local.www_enabled ? ["www.${var.domain_name}"] : []
  validation_method         = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

# Keyed by hostname (known at plan time); the record values only exist once the certificate does.
resource "aws_route53_record" "cert_validation" {
  for_each = toset(local.aliases)

  zone_id         = local.zone_id
  name            = one([for o in aws_acm_certificate.site[0].domain_validation_options : o.resource_record_name if o.domain_name == each.key])
  type            = one([for o in aws_acm_certificate.site[0].domain_validation_options : o.resource_record_type if o.domain_name == each.key])
  records         = [one([for o in aws_acm_certificate.site[0].domain_validation_options : o.resource_record_value if o.domain_name == each.key])]
  ttl             = 60
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "site" {
  count                   = local.use_domain ? 1 : 0
  provider                = aws.us_east_1
  certificate_arn         = aws_acm_certificate.site[0].arn
  validation_record_fqdns = [for r in aws_route53_record.cert_validation : r.fqdn]
}

resource "aws_route53_record" "site" {
  for_each = local.alias_records

  zone_id = local.zone_id
  name    = each.value.name
  type    = each.value.type

  alias {
    name                   = aws_cloudfront_distribution.site.domain_name
    zone_id                = aws_cloudfront_distribution.site.hosted_zone_id
    evaluate_target_health = false
  }
}
