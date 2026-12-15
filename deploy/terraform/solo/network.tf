# A small VPC with public subnets only: no NAT gateway, no load balancer and no
# Elastic IP, so nothing bills while the instance is off (VRAMLESS.md, D4).

data "aws_availability_zones" "available" {
  #checkov:skip=CKV_AWS_394:The stack takes whichever zones the account has, up to three.
  state = "available"

  # No Local or Wavelength Zones.
  filter {
    name   = "opt-in-status"
    values = ["opt-in-not-required"]
  }
}

locals {
  vpc_cidr = "10.42.0.0/16"
  azs      = slice(sort(data.aws_availability_zones.available.names), 0, min(3, length(data.aws_availability_zones.available.names)))

  # The group launches only in the subnets of zones that offer every type of
  # its profile: AWS refuses a type in a zone without it
  # (InvalidFleetConfiguration), and retries without trying the next zone
  # first. g7e, for one, is in ca-central-1a only.
  instance_zones = sort(tolist(setintersection(local.azs, [for o in data.aws_ec2_instance_type_offerings.profile : o.locations]...)))
}

data "aws_ec2_instance_type_offerings" "profile" {
  for_each      = toset(var.instance_types)
  location_type = "availability-zone"

  filter {
    name   = "instance-type"
    values = [each.key]
  }
}

resource "aws_vpc" "this" {
  #checkov:skip=CKV2_AWS_11:Flow logs cost money on every stack; the security group allows one /32 on one port.
  cidr_block           = local.vpc_cidr
  enable_dns_support   = true
  enable_dns_hostnames = true

  tags = { Name = "${local.prefix}-vpc" }
}

# The VPC's default security group gets no rules, so nothing can use it.
resource "aws_default_security_group" "this" {
  vpc_id = aws_vpc.this.id

  tags = { Name = "${local.prefix}-default-unused" }
}

resource "aws_subnet" "public" {
  for_each = { for i, az in local.azs : az => i }

  vpc_id            = aws_vpc.this.id
  availability_zone = each.key
  cidr_block        = cidrsubnet(local.vpc_cidr, 8, each.value)
  # The launch template asks for the public address, for its instances only.
  map_public_ip_on_launch = false

  tags = { Name = "${local.prefix}-public-${each.key}" }
}

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id

  tags = { Name = "${local.prefix}-igw" }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id

  tags = { Name = "${local.prefix}-public" }
}

resource "aws_route" "internet" {
  route_table_id         = aws_route_table.public.id
  destination_cidr_block = "0.0.0.0/0"
  gateway_id             = aws_internet_gateway.this.id
}

resource "aws_route_table_association" "public" {
  for_each = aws_subnet.public

  subnet_id      = each.value.id
  route_table_id = aws_route_table.public.id
}

# Weights are read from S3 without leaving the AWS network. Gateway endpoints
# are free.
resource "aws_vpc_endpoint" "s3" {
  vpc_id            = aws_vpc.this.id
  service_name      = "com.amazonaws.${var.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [aws_route_table.public.id]

  tags = { Name = "${local.prefix}-s3" }
}

resource "aws_security_group" "gpu" {
  #checkov:skip=CKV2_AWS_5:Attached through the launch template, which checkov doesn't follow.
  name        = local.gpu_name
  description = "Vramless instance: HTTPS from the owner address only"
  vpc_id      = aws_vpc.this.id

  tags = { Name = local.gpu_name }
}

# Only for a stack applied by hand: `vramless up` leaves client_cidr empty and
# adds the rule itself, so that a new address doesn't need a terraform run.
resource "aws_vpc_security_group_ingress_rule" "https" {
  count             = var.client_cidr == "" ? 0 : 1
  security_group_id = aws_security_group.gpu.id
  description       = "HTTPS to vramless-agent from the owner"
  cidr_ipv4         = var.client_cidr
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

resource "aws_vpc_security_group_egress_rule" "https" {
  security_group_id = aws_security_group.gpu.id
  description       = "HTTPS out: AWS APIs, container registry, Hugging Face"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}
