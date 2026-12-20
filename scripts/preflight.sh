#!/usr/bin/env bash
# preflight: can this AWS account and region run Vramless? (PLAN.md, Phase 0)
#
# Usage: scripts/preflight.sh [region]          (default: ca-central-1)
#        AWS_PROFILE=name scripts/preflight.sh  (another CLI profile)
#
# Prints, for the region:
#   1. instance type offerings per AZ;
#   2. the current Spot price of each type in each AZ;
#   3. the G and VT vCPU quotas (Spot and On-Demand) and open increase requests;
#   4. for the Bedrock fallback (Claude Sonnet 5.5): the in-region model ID if
#      the region offers one, the geo and global inference profiles with the
#      regions they route to, the tokens-per-minute quotas, and a one-token
#      Converse call through the configured routing (geo by default; the geo
#      profile that stays in the region's geography wins, e.g. ca.* over us.*);
#   5. the routes that keep requests inside the region's geography (ca-* for
#      ca-central-1): text models invocable in-region, and inference profiles
#      whose every destination region is in that geography;
# then a summary of the conditions PLAN.md says to stop on. Exits 1 if any
# check failed or a stop condition was hit.
#
# Everything is read-only except the test call: one one-token Bedrock request,
# billed per token. No resources are created. The output leaves out the
# account ID and caller ARN, so it can be pasted into docs/live-checks.md.
#
# Needs AWS CLI v2 with credentials for the account.
# Overrides: PREFLIGHT_INSTANCE_TYPES, FALLBACK_MATCH (a model name substring),
# FALLBACK_ROUTING (in-region | geo | global).
set -uo pipefail

REGION="${1:-ca-central-1}"
read -r -a TYPES <<<"${PREFLIGHT_INSTANCE_TYPES:-g7e.2xlarge g7e.4xlarge g6.2xlarge g6.4xlarge gr6.4xlarge g7.2xlarge g7.4xlarge g5.xlarge m7i.xlarge}"
FALLBACK_MATCH="${FALLBACK_MATCH:-Sonnet 5.5}"
FALLBACK_ROUTING="${FALLBACK_ROUTING:-geo}"
SPOT_QUOTA_CODE=L-3819A6DF     # All G and VT Spot Instance Requests
ONDEMAND_QUOTA_CODE=L-DB2E81BA # Running On-Demand G and VT instances
GPU_TYPE=g7e.2xlarge           # the default profile's instance type
TAB=$'\t'
NL=$'\n'

FAILED=0   # a check could not run
STOPS=""   # stop conditions, one per line
SUMMARY="" # summary lines

awsr() { aws --no-cli-pager --region "$REGION" "$@"; }
section() { printf '\n== %s ==\n' "$1"; }
fail() {
  printf '  ERROR: %s\n' "$1"
  [[ $# -gt 1 ]] && printf '%s\n' "$2" | sed 's/^/    /'
  FAILED=1
}
summary() { SUMMARY+="  $1$NL"; }
stop() {
  STOPS+="  $1$NL"
  summary "STOP  $1"
}

# --- prerequisites ---------------------------------------------------------

case $FALLBACK_ROUTING in
  in-region | geo | global) ;;
  *) echo "preflight: FALLBACK_ROUTING must be in-region, geo or global" >&2; exit 2 ;;
esac
command -v aws >/dev/null || { echo "preflight: aws CLI v2 not found" >&2; exit 2; }
if ! account=$(awsr sts get-caller-identity --query Account --output text 2>&1); then
  {
    printf 'preflight: AWS rejected the credentials the CLI found:\n'
    sed '/^[[:space:]]*$/d; s/^/  /' <<<"$account"
    printf '\nSee which credentials the CLI uses: aws configure list\n'
    printf 'InvalidClientTokenId means the access key is deleted, deactivated or mistyped.\n'
    printf 'With IAM Identity Center: aws sso login --profile NAME, then AWS_PROFILE=NAME %s\n' "$0"
  } >&2
  exit 2
fi

printf 'Vramless preflight\n'
printf '  region:  %s\n' "$REGION"
printf '  account: ********%s\n' "${account: -4}"
printf '  date:    %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
printf '  aws:     %s\n' "$(aws --version 2>&1)"

# --- 1. instance type offerings --------------------------------------------

section "1. Instance type offerings per AZ"
types_csv=$(IFS=,; printf '%s' "${TYPES[*]}")
gpu_azs=""
if ! azs=$(awsr ec2 describe-availability-zones \
  --filters Name=zone-type,Values=availability-zone Name=state,Values=available \
  --query 'AvailabilityZones[].ZoneName' --output text 2>&1); then
  fail "describe-availability-zones failed" "$azs"
elif ! offerings=$(awsr ec2 describe-instance-type-offerings --location-type availability-zone \
  --filters "Name=instance-type,Values=$types_csv" \
  --query 'InstanceTypeOfferings[].[InstanceType,Location]' --output text 2>&1); then
  fail "describe-instance-type-offerings failed" "$offerings"
else
  printf '  %-14s' type
  for az in $azs; do printf ' %-16s' "$az"; done
  printf '\n'
  for t in "${TYPES[@]}"; do
    printf '  %-14s' "$t"
    for az in $azs; do
      if grep -qxF "$t$TAB$az" <<<"$offerings"; then
        printf ' %-16s' yes
        [[ $t == "$GPU_TYPE" ]] && gpu_azs+="$az "
      else
        printf ' %-16s' -
      fi
    done
    printf '\n'
  done
  if [[ -n $gpu_azs ]]; then
    summary "OK    $GPU_TYPE is offered in: ${gpu_azs% }"
  else
    stop "$GPU_TYPE is not offered in $REGION"
  fi
fi

# --- 2. Spot prices ----------------------------------------------------------

section "2. Current Spot price (Linux/UNIX, USD per hour)"
if ! prices=$(awsr ec2 describe-spot-price-history --instance-types "${TYPES[@]}" \
  --product-descriptions Linux/UNIX --start-time "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --query 'SpotPriceHistory[].[InstanceType,AvailabilityZone,SpotPrice,Timestamp]' \
  --output text 2>&1); then
  fail "describe-spot-price-history failed" "$prices"
else
  for t in "${TYPES[@]}"; do
    rows=$(awk -F'\t' -v t="$t" '$1 == t' <<<"$prices" | sort -k2,2)
    if [[ -z $rows ]]; then
      printf '  %-14s no Spot price in this region\n' "$t"
      continue
    fi
    while IFS=$TAB read -r type az price since; do
      printf '  %-14s %-16s %-10s (since %s)\n' "$type" "$az" "$price" "$since"
    done <<<"$rows"
  done
fi

# --- 3. quotas ---------------------------------------------------------------

section "3. EC2 vCPU quotas"
spot_quota=""
for code in "$SPOT_QUOTA_CODE" "$ONDEMAND_QUOTA_CODE"; do
  if ! q=$(awsr service-quotas get-service-quota --service-code ec2 --quota-code "$code" \
    --query 'Quota.[QuotaName,Value]' --output text 2>&1); then
    fail "get-service-quota $code failed" "$q"
    continue
  fi
  name=${q%%"$TAB"*}
  value=${q##*"$TAB"}
  printf '  %s (%s): %s vCPUs\n' "$name" "$code" "$value"
  [[ $code == "$SPOT_QUOTA_CODE" ]] && spot_quota=${value%%.*}
  if open=$(awsr service-quotas list-requested-service-quota-change-history-by-quota \
    --service-code ec2 --quota-code "$code" \
    --query "RequestedQuotas[?Status=='PENDING' || Status=='CASE_OPENED'].[DesiredValue,Status,Created]" \
    --output text 2>&1) && [[ -n $open ]]; then
    while IFS=$TAB read -r desired status created; do
      printf '    open request: %s vCPUs, %s since %s\n' "$desired" "$status" "$created"
    done <<<"$open"
  fi
done
# PLAN.md: 8 vCPUs to start (one g7e.2xlarge); 32 so that a new g7e.4xlarge
# can launch while the old one is still terminating (Phase 9, live check 4).
if [[ -n $spot_quota ]]; then
  if ((spot_quota >= 32)); then
    summary "OK    G and VT Spot quota: $spot_quota vCPUs"
  elif ((spot_quota >= 8)); then
    summary "OK    G and VT Spot quota: $spot_quota vCPUs (raise it to 32: below that, a wake soon after the GPU stops waits for the old instance to terminate)"
  else
    summary "WAIT  G and VT Spot quota: $spot_quota vCPUs; Phase 9 needs 8"
  fi
fi

# --- 4. Bedrock fallback ----------------------------------------------------

section "4. Bedrock fallback (models whose name contains \"$FALLBACK_MATCH\")"

FOUNDATION_MODELS="" PROFILES="" BEDROCK_QUOTAS=""
# shellcheck disable=SC2016 # backticks are JMESPath literals, not shell
if ! FOUNDATION_MODELS=$(awsr bedrock list-foundation-models \
  --query 'modelSummaries[].[modelId,modelName,join(`","`,inferenceTypesSupported || `[]`),modelLifecycle.status,join(`","`,outputModalities || `[]`)]' \
  --output text 2>&1); then
  fail "bedrock list-foundation-models failed" "$FOUNDATION_MODELS"
  FOUNDATION_MODELS=""
fi
# shellcheck disable=SC2016 # backticks are JMESPath literals, not shell
if ! PROFILES=$(awsr bedrock list-inference-profiles --type-equals SYSTEM_DEFINED \
  --query 'inferenceProfileSummaries[].[inferenceProfileId,inferenceProfileName,join(`" "`,models[].modelArn)]' \
  --output text 2>&1); then
  fail "bedrock list-inference-profiles failed" "$PROFILES"
  PROFILES=""
fi
if ! BEDROCK_QUOTAS=$(awsr service-quotas list-service-quotas --service-code bedrock \
  --query 'Quotas[].[QuotaName,Value]' --output text 2>&1); then
  fail "service-quotas list-service-quotas (bedrock) failed" "$BEDROCK_QUOTAS"
  BEDROCK_QUOTAS=""
fi

# In-region: ON_DEMAND means the bare model ID can be invoked in this region.
inregion=""
matches=$(awk -F'\t' -v m="$FALLBACK_MATCH" 'index($2, m)' <<<"$FOUNDATION_MODELS")
if [[ -n $matches ]]; then
  printf '  foundation models (model ID | name | inference types | lifecycle):\n'
  printf '%s\n' "$matches" | cut -f1-4 | sed "s/$TAB/  |  /g; s/^/    /"
  inregion=$(awk -F'\t' '$3 ~ /ON_DEMAND/ && $4 == "ACTIVE" { print $1; exit }' <<<"$matches")
else
  printf '  foundation models: none listed in %s\n' "$REGION"
fi
printf '  routes from %s:\n' "$REGION"
printf '    in-region  %s\n' "${inregion:-not offered}"

# Profiles listed here are the ones usable from this region: geo profiles stay
# in one geography, global profiles may route to any commercial region.
geo_prefix="${REGION%%-*}-" # ca- for ca-central-1
# geo_rank DESTINATIONS: 2 if every destination is in this region's
# geography, 1 if they include this region, 0 otherwise.
geo_rank() {
  local r all=yes
  for r in $1; do [[ $r == "$geo_prefix"* ]] || all=no; done
  if [[ $all == yes ]]; then echo 2; elif [[ " $1 " == *" $REGION "* ]]; then echo 1; else echo 0; fi
}
geo="" geo_dest="" geo_best=-1 global="" global_dest=""
while IFS=$TAB read -r pid _ arns; do
  [[ -z $pid ]] && continue
  dest=$(tr ' ' '\n' <<<"$arns" | awk -F: '{ print ($4 == "" ? "any region" : $4) }' | sort -u | paste -sd ' ' -)
  if [[ $pid == global.* ]]; then
    printf '    global     %s -> %s\n' "$pid" "$dest"
    if [[ -z $global ]]; then global=$pid global_dest=$dest; fi
  else
    printf '    geo        %s -> %s\n' "$pid" "$dest"
    # Prefer the geo profile that stays in this region's geography.
    rank=$(geo_rank "$dest")
    if ((rank > geo_best)); then geo=$pid geo_dest=$dest geo_best=$rank; fi
  fi
done < <(awk -F'\t' -v m="$FALLBACK_MATCH" 'index($2, m)' <<<"$PROFILES")

# Tokens-per-minute quotas. Bedrock names them by routing:
# "On-demand ..." (in-region), "Cross-region ..." (geo), "Global cross-region ..." (global).
rows=$(awk -F'\t' -v m="$FALLBACK_MATCH" 'index($1, m) && tolower($1) ~ /token/' <<<"$BEDROCK_QUOTAS")
if [[ -n $rows ]]; then
  printf '  token quotas:\n'
  while IFS=$TAB read -r qname qvalue; do
    printf '    %s: %s\n' "$qname" "$qvalue"
  done <<<"$rows"
else
  printf '  token quotas: none found\n'
fi

case $FALLBACK_ROUTING in
  in-region) target=$inregion target_dest=$REGION quota_prefix="On-demand" ;;
  geo) target=$geo target_dest=$geo_dest quota_prefix="Cross-region" ;;
  global) target=$global target_dest=$global_dest quota_prefix="Global cross-region" ;;
esac
tpm=$(awk -F'\t' -v p="$quota_prefix" 'index($1, p) == 1 && tolower($1) ~ /tokens per minute/ { print $2; exit }' <<<"$rows")
if [[ -n $target && -n $tpm && ${tpm%%.*} == 0 ]]; then
  summary "WAIT  fallback: the $FALLBACK_ROUTING tokens-per-minute quota is 0; request an increase"
fi

if [[ -z $target ]]; then
  stop "fallback: no $FALLBACK_ROUTING route to \"$FALLBACK_MATCH\" from $REGION"
else
  printf '  test call (%s routing): %s\n' "$FALLBACK_ROUTING" "$target"
  if out=$(awsr bedrock-runtime converse --model-id "$target" \
    --messages '[{"role":"user","content":[{"text":"Reply with OK."}]}]' \
    --inference-config '{"maxTokens":1}' \
    --query '[stopReason,usage.inputTokens,usage.outputTokens]' --output text 2>&1); then
    printf '    converse: OK (stop reason, input tokens, output tokens: %s)\n' "${out//$TAB/, }"
    summary "OK    fallback: $target answers; requests may be processed in: $target_dest"
  else
    printf '    converse: FAILED\n'
    printf '%s\n' "$out" | sed '/^[[:space:]]*$/d; s/^/      /'
    stop "fallback: $target did not answer from $REGION"
  fi
fi

# --- 5. routes that stay in the geography -----------------------------------

# Destination regions are read from each profile, as AWS advises, not guessed
# from the profile's prefix.
section "5. Bedrock routes that keep requests in ${geo_prefix}* regions"
local_models=$(awk -F'\t' '$3 ~ /ON_DEMAND/ && $5 ~ /TEXT/ && tolower($1) !~ /rerank/ { print $1 "  |  " $2 "  |  " $4 }' <<<"$FOUNDATION_MODELS")
if [[ -n $local_models ]]; then
  printf '  text models invocable in-region in %s (model ID | name | lifecycle):\n' "$REGION"
  printf '%s\n' "$local_models" | sed 's/^/    /'
else
  printf '  text models invocable in-region in %s: none\n' "$REGION"
fi
local_profiles=""
while IFS=$TAB read -r pid pname arns; do
  [[ -z $pid ]] && continue
  dest=$(tr ' ' '\n' <<<"$arns" | awk -F: '{ print ($4 == "" ? "any-region" : $4) }' | sort -u | paste -sd ' ' -)
  if [[ -n $dest && $(geo_rank "$dest") == 2 ]]; then
    local_profiles+="    $pid  |  $pname -> $dest$NL"
  fi
done <<<"$PROFILES"
if [[ -n $local_profiles ]]; then
  printf '  inference profiles that route only to %s* regions:\n%s' "$geo_prefix" "$local_profiles"
else
  printf '  inference profiles that route only to %s* regions: none\n' "$geo_prefix"
fi
summary "INFO  routes that stay in ${geo_prefix}*: $(grep -c . <<<"$local_models") in-region text models, $(printf '%s' "$local_profiles" | grep -c .) inference profiles (section 5)"

# --- summary -----------------------------------------------------------------

section "Summary"
printf '%s' "$SUMMARY"
if [[ $FAILED -ne 0 ]]; then
  printf '  Some checks could not run (see ERROR above).\n'
fi
if [[ -n $STOPS ]]; then
  printf '\nPLAN.md says to stop and ask the person before Phase 9 because of:\n%s' "$STOPS"
fi
if [[ $FAILED -ne 0 || -n $STOPS ]]; then
  exit 1
fi
