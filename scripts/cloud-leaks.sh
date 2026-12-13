#!/usr/bin/env bash
# cloud-leaks: list AWS resources tagged vramless:managed=true that still exist.
#
# Usage: scripts/cloud-leaks.sh [region ...]
#   With no region, checks $AWS_REGION or ca-central-1. "all" checks every
#   region enabled in the account.
#
# Covers EC2 instances that aren't terminated, Auto Scaling groups, and every
# other tagged resource the Resource Groups Tagging API can see (EC2 volumes,
# VPCs, security groups and launch templates, S3, SSM, CloudWatch Logs, ...).
#
# Read-only. Needs AWS CLI v2 and credentials for the account. Any AWS error
# stops the script: an incomplete check never reports "nothing found".
set -euo pipefail

TAG_KEY="vramless:managed"
TAG_VALUE="true"

awsr() { aws --no-cli-pager --region "$region" "$@"; }

if [[ $# -eq 0 ]]; then
  set -- "${AWS_REGION:-ca-central-1}"
fi
if [[ $1 == all ]]; then
  # shellcheck disable=SC2046 # one word per region
  set -- $(aws --no-cli-pager ec2 describe-regions --query 'Regions[].RegionName' --output text)
fi

total=0
for region in "$@"; do
  found=""

  # Instances: ask EC2 directly so that terminated ones (which keep their
  # tags for a while) are left out.
  instances=$(awsr ec2 describe-instances \
    --filters "Name=tag:$TAG_KEY,Values=$TAG_VALUE" \
    "Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped" \
    --query 'Reservations[].Instances[].[InstanceId,InstanceType,State.Name]' --output text)
  while IFS=$'\t' read -r id type state; do
    if [[ -n $id ]]; then found+="  ec2 instance       $id ($type, $state)"$'\n'; fi
  done <<<"$instances"

  # Auto Scaling groups use their own tags.
  groups=$(awsr autoscaling describe-auto-scaling-groups \
    --filters "Name=tag:$TAG_KEY,Values=$TAG_VALUE" \
    --query 'AutoScalingGroups[].[AutoScalingGroupName,DesiredCapacity,length(Instances)]' --output text)
  while IFS=$'\t' read -r name desired count; do
    if [[ -n $name ]]; then found+="  auto scaling group $name (desired $desired, $count instances)"$'\n'; fi
  done <<<"$groups"

  # Everything else. Instances and groups were listed above.
  arns=$(awsr resourcegroupstaggingapi get-resources \
    --tag-filters "Key=$TAG_KEY,Values=$TAG_VALUE" \
    --query 'ResourceTagMappingList[].ResourceARN' --output text | tr '\t' '\n')
  while read -r arn; do
    case $arn in
      "" | *:instance/* | *:autoScalingGroup:*) ;;
      *) found+="  $arn"$'\n' ;;
    esac
  done <<<"$arns"

  if [[ -n $found ]]; then
    printf '%s:\n%s' "$region" "$found"
    total=$((total + $(printf '%s' "$found" | wc -l)))
  else
    printf '%s: nothing tagged %s=%s\n' "$region" "$TAG_KEY" "$TAG_VALUE"
  fi
done

if [[ $total -gt 0 ]]; then
  printf '\n%d resource(s) tagged %s=%s still exist.\n' "$total" "$TAG_KEY" "$TAG_VALUE"
fi
