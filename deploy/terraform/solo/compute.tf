# The instance: a launch template and an Auto Scaling group of 0 or 1.

data "aws_ssm_parameter" "ami" {
  name = local.gpu ? var.ami_ssm_parameters.gpu : var.ami_ssm_parameters.cpu
}

locals {
  agent_source = var.agent_source != "" ? var.agent_source : "s3://${local.bucket}/agent/${var.vramless_version}/vramless-agent"

  # /etc/vramless/agent.env (PLAN.md, Contracts: On the instance).
  agent_env = {
    VRAMLESS_STACK          = var.stack
    VRAMLESS_REGION         = var.region
    VRAMLESS_BUCKET         = local.bucket
    VRAMLESS_MODEL          = var.served_name
    VRAMLESS_MODEL_REPO     = var.model_repo
    VRAMLESS_MODEL_REVISION = var.model_revision
    VRAMLESS_IDLE_TIMEOUT   = var.idle_timeout
    VRAMLESS_MAX_UPTIME     = var.max_uptime
    VRAMLESS_LOG_GROUP      = local.gpu_name
    VRAMLESS_API_KEY_PARAM  = "${local.ssm_prefix}/api-key"
    VRAMLESS_CERT_PARAM     = "${local.ssm_prefix}/cert-sha256"
    VRAMLESS_WEIGHTS_READY  = "/run/vramless/weights-ready"
    # Optional: the patterns of the files to mirror, and where on the
    # instance to copy them (llama.cpp reads local files).
    VRAMLESS_MODEL_FILES = join(",", var.model_files)
    VRAMLESS_MODEL_DIR   = local.model_dir
    # Optional: the file of the key the engine asks for (Strata serves
    # nothing without one); vramless-engine makes it.
    VRAMLESS_ENGINE_KEY_FILE = local.engine_key_file
  }

  # llama.cpp and Strata read the model from the instance's disk; vLLM
  # streams it from S3.
  model_dir       = contains(["llamacpp", "strata"], var.engine) ? "/opt/vramless/models" : ""
  engine_key_file = var.engine == "strata" ? "/run/vramless/engine-key" : ""

  # /etc/vramless/boot.env, for the scripts and units below.
  boot_env = {
    VRAMLESS_REGION       = var.region
    VRAMLESS_ASG          = local.gpu_name
    VRAMLESS_LOG_GROUP    = local.gpu_name
    VRAMLESS_ACCELERATOR  = local.gpu ? "gpu" : "cpu"
    VRAMLESS_ENGINE       = var.engine
    VRAMLESS_ENGINE_IMAGE = var.engine_image
    VRAMLESS_MODEL_DIR    = local.model_dir
    VRAMLESS_ENGINE_KEY   = local.engine_key_file
  }

  # Files the boot script writes. Base64 keeps every value out of the script's
  # own syntax.
  instance_files = {
    "/etc/vramless/agent.env"                         = join("", [for k, v in local.agent_env : "${k}=${v}\n"])
    "/etc/vramless/boot.env"                          = join("", [for k, v in local.boot_env : "${k}=${v}\n"])
    "/etc/vramless/engine.args"                       = join("", [for a in var.engine_args : "${a}\n"])
    "/etc/vramless/engine.links"                      = join("", [for name, p in var.engine_links : "${name} ${p}\n"])
    "/usr/local/bin/vramless-engine"                  = file("${path.module}/files/vramless-engine.sh")
    "/etc/systemd/system/vramless-agent.service"      = file("${path.module}/files/vramless-agent.service")
    "/etc/systemd/system/vramless-engine.service"     = file("${path.module}/files/vramless-engine.service")
    "/etc/systemd/system/vramless-scale-down.service" = file("${path.module}/files/vramless-scale-down.service")
  }

  user_data = templatefile("${path.module}/user_data.sh.tftpl", {
    region       = var.region
    asg_name     = local.gpu_name
    agent_source = local.agent_source
    agent_sha256 = var.agent_sha256
    model_dir    = local.model_dir
    files        = { for path, content in local.instance_files : path => base64encode(replace(content, "\r\n", "\n")) }
  })
}

resource "aws_launch_template" "gpu" {
  #checkov:skip=CKV_AWS_88:The instance is reached on its public address; the security group allows one /32 (docs/decisions.md, D4).
  #checkov:skip=CKV_AWS_341:Hop limit 2 lets the vLLM container use the instance role to stream weights from S3.
  name                   = local.gpu_name
  description            = "Vramless instance for stack ${var.stack}"
  update_default_version = true

  image_id      = data.aws_ssm_parameter.ami.insecure_value
  instance_type = local.types_share_zones ? var.instance_types[0] : null # the group chooses among all of them
  user_data     = base64encode(replace(local.user_data, "\r\n", "\n"))

  # No key_name: there is no SSH.

  iam_instance_profile {
    arn = aws_iam_instance_profile.gpu.arn
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2
    instance_metadata_tags      = "enabled" # the agent reads its group's name
  }

  network_interfaces {
    associate_public_ip_address = true
    delete_on_termination       = true
    security_groups             = [aws_security_group.gpu.id]
  }

  block_device_mappings {
    device_name = "/dev/xvda"

    ebs {
      volume_size           = var.root_gb
      volume_type           = "gp3"
      encrypted             = true
      delete_on_termination = true
    }
  }

  dynamic "tag_specifications" {
    for_each = toset(["instance", "volume", "network-interface"])

    content {
      resource_type = tag_specifications.value
      tags          = merge(local.tags, { Name = local.gpu_name })
    }
  }

  tags = { Name = local.gpu_name }
}

resource "aws_autoscaling_group" "gpu" {
  name                = local.gpu_name
  min_size            = 0
  max_size            = 1
  desired_capacity    = 0
  vpc_zone_identifier = [for az in local.instance_zones : aws_subnet.public[az].id]
  health_check_type   = "EC2"
  capacity_rebalance  = true

  mixed_instances_policy {
    instances_distribution {
      on_demand_base_capacity                  = 0
      on_demand_percentage_above_base_capacity = 0
      on_demand_allocation_strategy            = local.types_share_zones ? "prioritized" : "lowest-price"
      spot_allocation_strategy                 = var.spot_allocation_strategy != "" ? var.spot_allocation_strategy : local.types_share_zones ? "capacity-optimized-prioritized" : "price-capacity-optimized"
    }

    launch_template {
      launch_template_specification {
        launch_template_id = aws_launch_template.gpu.id
        version            = aws_launch_template.gpu.latest_version
      }

      # The profile's types, in its order (network.tf: types_share_zones).
      dynamic "override" {
        for_each = local.types_share_zones ? var.instance_types : []

        content {
          instance_type = override.value
        }
      }

      # Or the types each zone may launch, among those it offers.
      dynamic "override" {
        for_each = local.types_share_zones ? [] : [var.instance_types]

        content {
          instance_requirements {
            allowed_instance_types = override.value

            # Required, and at least 1 (the provider checks it only on
            # apply): the allowed types are what choose.
            vcpu_count {
              min = 1
            }

            memory_mib {
              min = 1
            }
          }
        }
      }
    }
  }

  dynamic "tag" {
    for_each = merge(local.tags, { Name = local.gpu_name })

    content {
      key                 = tag.key
      value               = tag.value
      propagate_at_launch = true
    }
  }

  # The gateway and the agent own the desired capacity: an apply must not turn
  # a running instance off.
  lifecycle {
    ignore_changes = [desired_capacity]

    precondition {
      condition     = length(local.types_in_no_zone) == 0
      error_message = "No zone of this stack's subnets offers ${join(", ", local.types_in_no_zone)}: choose types this region has."
    }
  }
}
