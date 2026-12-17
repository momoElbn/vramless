output "site_url" {
  value = "https://${local.site_hostname}"
}

output "name_servers" {
  description = "Set these as custom nameservers at the registrar, or the certificate can't validate."
  value       = one(aws_route53_zone.site[*].name_servers)
}

output "bucket_name" {
  value = aws_s3_bucket.site.bucket
}

output "distribution_id" {
  value = aws_cloudfront_distribution.site.id
}

output "deploy_role_arn" {
  value = aws_iam_role.deploy.arn
}

output "github_variables_commands" {
  description = "Run these once (GitHub CLI) so the deploy workflow knows where to publish. None of them is a secret."
  value       = <<-EOT
    gh variable set AWS_REGION                 --repo ${var.github_repo} --body "${var.region}"
    gh variable set AWS_DEPLOY_ROLE_ARN        --repo ${var.github_repo} --body "${aws_iam_role.deploy.arn}"
    gh variable set S3_BUCKET                  --repo ${var.github_repo} --body "${aws_s3_bucket.site.bucket}"
    gh variable set CLOUDFRONT_DISTRIBUTION_ID --repo ${var.github_repo} --body "${aws_cloudfront_distribution.site.id}"
    gh variable set SITE_URL                   --repo ${var.github_repo} --body "https://${local.site_hostname}"
  EOT
}
