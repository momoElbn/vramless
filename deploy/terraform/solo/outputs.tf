output "asg_name" {
  description = "Auto Scaling group: set its desired capacity to 1 to wake the instance."
  value       = aws_autoscaling_group.gpu.name
}

output "security_group_id" {
  description = "Security group whose port 443 rule holds the owner's address."
  value       = aws_security_group.gpu.id
}

output "bucket" {
  description = "Models bucket."
  value       = local.bucket
}

output "log_group" {
  description = "CloudWatch log group of the instance."
  value       = aws_cloudwatch_log_group.gpu.name
}

output "region" {
  description = "Region of the stack."
  value       = var.region
}

output "zones" {
  description = "The zones the group launches in: those of the stack's subnets that offer at least one instance type of the profile."
  value       = local.instance_zones
}

output "team_table" {
  description = "The DynamoDB team table of a Team-tier stack; empty for a solo stack."
  value       = var.team ? aws_dynamodb_table.team[0].name : ""
}
