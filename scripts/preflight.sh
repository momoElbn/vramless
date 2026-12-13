#!/usr/bin/env bash
# preflight: can this AWS account and region run Vramless? (PLAN.md, Phase 0)
#
# Usage: scripts/preflight.sh [region]          (default: ca-central-1)
#
# Prints, for the region:
#   1. instance type offerings per AZ;
#   2. the current Spot price of each type in each AZ;
#   3. the G and VT vCPU quotas (Spot and On-Demand) and open increase requests;
#   4. for each Bedrock fallback (Ergo, Opus): the model IDs for in-region
#      invocation, the Geo/Global inference profiles, a one-token test call,
#      the tokens-per-minute quotas, and whether Bedrock's OpenAI-compatible
#      endpoint serves the model or only Converse does;
# then a summary of the conditions PLAN.md says to stop on. Exits 1 if any
# check failed or a stop condition was hit.
#
# Everything is read-only except the test calls: one-token Bedrock requests,
# billed per token. No resources are created. The output leaves out the
# account ID and caller ARN, so it can be pasted into docs/live-checks.md.
#
# Needs AWS CLI v2 with credentials for the account, and curl 7.75 or later.
# Overrides: PREFLIGHT_INSTANCE_TYPES, ERGO_MATCH, OPUS_MATCH.
set -uo pipefail

REGION="${1:-ca-central-1}"
read -r -a TYPES <<<"${PREFLIGHT_INSTANCE_TYPES:-g7e.2xlarge g7e.4xlarge g6.xlarge g6.2xlarge g5.xlarge c7i.xlarge}"
ERGO_MATCH="${ERGO_MATCH:-Ergo}"
OPUS_MATCH="${OPUS_MATCH:-Opus 5.5}"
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

command -v aws >/dev/null || { echo "preflight: aws CLI v2 not found" >&2; exit 2; }
command -v curl >/dev/null || { echo "preflight: curl not found" >&2; exit 2; }
if ! account=$(awsr sts get-caller-identity --query Account --output text 2>&1); then
  printf 'preflight: no usable AWS credentials:\n%s\n' "$account" >&2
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
# PLAN.md: 8 vCPUs to start (one g7e.2xlarge), 16 before Phase 10.
if [[ -n $spot_quota ]]; then
  if ((spot_quota >= 16)); then
    summary "OK    G and VT Spot quota: $spot_quota vCPUs"
  elif ((spot_quota >= 8)); then
    summary "OK    G and VT Spot quota: $spot_quota vCPUs (raise it to 16 before Phase 10)"
  else
    summary "WAIT  G and VT Spot quota: $spot_quota vCPUs; Phase 9 needs 8"
  fi
fi

# --- 4. Bedrock fallbacks ----------------------------------------------------

section "4. Bedrock fallback models"

# Credentials for the SigV4 calls to the OpenAI-compatible endpoint. They stay
# in shell variables and reach curl through its config on stdin, never argv.
ak="" sk="" st=""
if creds=$(aws configure export-credentials --format env-no-export 2>/dev/null); then
  while read -r line; do
    case ${line%%=*} in
      AWS_ACCESS_KEY_ID) ak=${line#*=} ;;
      AWS_SECRET_ACCESS_KEY) sk=${line#*=} ;;
      AWS_SESSION_TOKEN) st=${line#*=} ;;
    esac
  done <<<"$creds"
fi
unset creds

# openai_probe MODEL_ID: one-token Chat Completions call to the
# OpenAI-compatible endpoint on bedrock-runtime. Prints the HTTP status, then
# a short body on the next lines.
openai_probe() {
  local url="https://bedrock-runtime.$REGION.amazonaws.com/openai/v1/chat/completions"
  local body
  body=$(printf '{"model":"%s","messages":[{"role":"user","content":"Reply with OK."}],"max_tokens":1}' "$1")
  {
    printf 'user = "%s:%s"\n' "$ak" "$sk"
    if [[ -n $st ]]; then printf 'header = "x-amz-security-token: %s"\n' "$st"; fi
  } | curl -sS --max-time 60 -K - --aws-sigv4 "aws:amz:$REGION:bedrock" \
    -H 'content-type: application/json' -d "$body" -w '\n%{http_code}' "$url" 2>&1
}

# test_model LABEL MODEL_ID: one-token Converse call and OpenAI-compatible
# probe. Sets CONVERSE_OK and OPENAI_OK to yes or no.
test_model() {
  local label=$1 id=$2 out status
  CONVERSE_OK=no OPENAI_OK=no
  printf '  %s %s\n' "$label" "$id"
  if out=$(awsr bedrock-runtime converse --model-id "$id" \
    --messages '[{"role":"user","content":[{"text":"Reply with OK."}]}]' \
    --inference-config '{"maxTokens":1}' \
    --query '[stopReason,usage.inputTokens,usage.outputTokens]' --output text 2>&1 </dev/null); then
    CONVERSE_OK=yes
    printf '    converse:          OK (stop reason, input tokens, output tokens: %s)\n' "${out//$TAB/, }"
  else
    printf '    converse:          FAILED\n'
    printf '%s\n' "$out" | sed 's/^/      /'
  fi
  if [[ -z $ak || -z $sk ]]; then
    printf '    openai-compatible: not tested (aws configure export-credentials gave no keys)\n'
    return
  fi
  out=$(openai_probe "$id")
  status=${out##*"$NL"}
  if [[ $status == 200 ]]; then
    OPENAI_OK=yes
    printf '    openai-compatible: OK (HTTP 200)\n'
  else
    printf '    openai-compatible: no (HTTP %s)\n' "$status"
    out=${out%"$NL"*}
    printf '%s\n' "${out:0:400}" | sed 's/^/      /'
  fi
}

# check_fallback NAME MATCH: everything section 4 prints for one model.
check_fallback() {
  local name=$1 match=$2 matches inregion id rows
  printf '\n  -- %s (models whose name contains "%s") --\n' "$name" "$match"

  # Foundation models: ON_DEMAND means the model ID itself can be invoked in
  # this region, with no inference profile.
  matches=$(awk -F'\t' -v m="$match" 'index($2, m)' <<<"$FOUNDATION_MODELS")
  inregion=""
  if [[ -z $matches ]]; then
    printf '  foundation models: none listed in %s\n' "$REGION"
  else
    printf '  foundation models (model ID, name, inference types, lifecycle):\n'
    printf '%s\n' "$matches" | sed "s/$TAB/  |  /g; s/^/    /"
    inregion=$(awk -F'\t' '$3 ~ /ON_DEMAND/ && $4 == "ACTIVE" { print $1 }' <<<"$matches")
  fi

  # System-defined inference profiles route to other regions (Geo) or
  # anywhere (Global). Vramless uses them only when the config opts in.
  rows=$(awk -F'\t' -v m="$match" 'index($2, m)' <<<"$PROFILES")
  if [[ -n $rows ]]; then
    printf '  inference profiles (opt-in only; data may leave %s):\n' "$REGION"
    while IFS=$TAB read -r pid _ arns; do
      printf '    %s -> %s\n' "$pid" "$(tr ' ' '\n' <<<"$arns" | awk -F: '{ print ($4 == "" ? "any region" : $4) }' | sort -u | paste -sd ' ' -)"
    done <<<"$rows"
  else
    printf '  inference profiles: none\n'
  fi

  # Tokens-per-minute quotas.
  rows=$(awk -F'\t' -v m="$match" 'index($1, m) && tolower($1) ~ /token/' <<<"$BEDROCK_QUOTAS")
  if [[ -n $rows ]]; then
    printf '  token quotas:\n'
    while IFS=$TAB read -r qname qvalue; do
      printf '    %s: %s\n' "$qname" "$qvalue"
    done <<<"$rows"
  else
    printf '  token quotas: none found\n'
  fi

  if [[ -z $inregion ]]; then
    stop "$name: no in-region model ID in $REGION (inference profiles only); ask before Phase 9"
    # For the decision: does the opt-in routing work at all?
    if [[ -n $(awk -F'\t' -v m="$match" 'index($2, m)' <<<"$PROFILES") ]]; then
      printf '  test calls through the inference profiles (opt-in routing, for comparison):\n'
      while IFS=$TAB read -r pid _ _; do
        test_model "profile" "$pid"
      done < <(awk -F'\t' -v m="$match" 'index($2, m)' <<<"$PROFILES")
    fi
    return
  fi

  printf '  test calls with the in-region model ID:\n'
  id=$(head -n 1 <<<"$inregion")
  test_model "in-region" "$id"
  if [[ $CONVERSE_OK == yes ]]; then
    local endpoint=converse
    [[ $OPENAI_OK == yes ]] && endpoint=openai-compatible
    summary "OK    $name: in-region ID $id answers; catalog endpoint: $endpoint"
  else
    stop "$name: in-region ID $id did not answer in $REGION; ask before Phase 9"
  fi
}

FOUNDATION_MODELS="" PROFILES="" BEDROCK_QUOTAS=""
# shellcheck disable=SC2016 # backticks are JMESPath literals, not shell
if ! FOUNDATION_MODELS=$(awsr bedrock list-foundation-models \
  --query 'modelSummaries[].[modelId,modelName,join(`","`,inferenceTypesSupported || `[]`),modelLifecycle.status]' \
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

check_fallback ergo "$ERGO_MATCH"
check_fallback opus "$OPUS_MATCH"
unset ak sk st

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
