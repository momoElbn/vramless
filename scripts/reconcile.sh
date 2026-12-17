#!/usr/bin/env bash
# reconcile: compare `vramless cost --by day` with AWS Cost Explorer.
#
# Usage: scripts/reconcile.sh [--days N] [--stack NAME] [--out FILE]
#   --days   how many whole UTC days back from today to compare (default 3).
#            Today is left out: Cost Explorer lags about 24 hours.
#   --stack  the stack (default $VRAMLESS_STACK, else dev).
#   --out    write the comparison as JSON (commit it as
#            bench/results/cost-reconciliation-<date>.json).
#
# What is compared. Cost Explorer, filtered by the vramless:stack cost
# allocation tag, has what AWS bills for the stack's resources: the instance's
# Spot time, its disk, its public IPv4 address and the models bucket. The CLI
# adds the same from its own records: the GPU's hours at the Spot price
# recorded with each instance, plus the "fixed" costs. Token costs are shown in
# the output but not compared: Bedrock tokens carry no vramless:stack tag, so
# Cost Explorer can't attribute them to the stack.
#
# Needs: the vramless:stack tag activated as a cost allocation tag in the
# Billing console (it applies from the day it is activated, and takes up to 24
# hours), AWS CLI v2, jq, a vramless binary, and credentials with ce:GetCostAndUsage.
# Read-only. Cost Explorer API calls cost $0.01 each; this makes one.
#
# Exit status: 0 when every day is within 10 % (or $0.05, so a day of
# pennies doesn't fail on rounding), 1 when one is not, 2 on an error.
set -euo pipefail

days=3
stack="${VRAMLESS_STACK:-dev}"
out=""
vramless="${VRAMLESS_BIN:-vramless}"
tolerance="0.10"
floor="0.05"

while [[ $# -gt 0 ]]; do
  case $1 in
    --days) days=${2:?--days needs a number}; shift 2 ;;
    --stack) stack=${2:?--stack needs a name}; shift 2 ;;
    --out) out=${2:?--out needs a file}; shift 2 ;;
    -h | --help) sed -n '2,26p' "$0"; exit 0 ;;
    *) echo "reconcile: unknown argument $1" >&2; exit 2 ;;
  esac
done
if ! [[ $days =~ ^[0-9]+$ ]] || ((days < 1)); then
  echo "reconcile: --days wants a positive number" >&2
  exit 2
fi
for tool in aws jq "$vramless"; do
  command -v "$tool" >/dev/null || { echo "reconcile: $tool is not installed" >&2; exit 2; }
done

# Whole UTC days: from the start of the first one to the start of today.
if date -u -v-1d +%F >/dev/null 2>&1; then
  day_back() { date -u -v-"$1"d +%F; } # BSD date
else
  day_back() { date -u -d "$1 days ago" +%F; } # GNU date
fi
start=$(day_back "$days")
end=$(day_back 0)

# The CLI's side. --since counts back from now, so ask for a little more and
# keep the whole days in range.
cli=$(VRAMLESS_STACK="$stack" "$vramless" cost --by day --since "$((days + 1))d" --json)

# Cost Explorer's side: the stack's tagged resources, by day. UnblendedCost is
# what the invoice lists; credits and refunds are not in it.
ce=$(aws --no-cli-pager --region us-east-1 ce get-cost-and-usage \
  --time-period "Start=$start,End=$end" --granularity DAILY --metrics UnblendedCost \
  --filter "{\"Tags\":{\"Key\":\"vramless:stack\",\"Values\":[\"$stack\"]}}")

report=$(jq -n --argjson cli "$cli" --argjson ce "$ce" --arg stack "$stack" --arg start "$start" --arg end "$end" \
  --argjson tol "$tolerance" --argjson floor "$floor" '
  ($ce.ResultsByTime | map({key: .TimePeriod.Start, value: (.Total.UnblendedCost.Amount | tonumber)}) | from_entries) as $aws
  | ($cli.groups | map({key: .key, value: .}) | from_entries) as $mine
  | [ $aws | keys[] | select(. >= $start and . < $end) ] as $dates
  | {
      stack: $stack, start: $start, end: $end, tolerance: $tol,
      note: "vramless is the GPU hours at the recorded Spot prices plus the fixed costs; token costs are listed apart: Bedrock tokens carry no vramless:stack tag, so Cost Explorer cannot attribute them.",
      days: [ $dates[] as $d
        | ($mine[$d] // null) as $g
        | ((($cli.until | fromdateiso8601) - ($cli.since | fromdateiso8601)) / 86400) as $span
        | (if ($cli.gpu.hours // 0) > 0 then (($cli.fixed.disk_usd // 0) + ($cli.fixed.ipv4_usd // 0)) * (($g.gpu.hours // 0) / $cli.gpu.hours) else 0 end) as $running
        | ((($g.gpu.cost_usd // 0) + $running + (($cli.fixed.storage_usd // 0) / $span))) as $v
        | ($aws[$d]) as $a
        | { day: $d, cost_explorer_usd: $a, vramless_usd: ($v * 1e4 | round / 1e4),
            token_cost_usd: ($g.frontier_cost_usd // 0),
            difference_usd: (($v - $a) * 1e4 | round / 1e4),
            within_tolerance: ((($v - $a) | fabs) <= ([$a * $tol, $floor] | max)) } ]
    }
  | .all_within_tolerance = (.days | length > 0 and all(.[]; .within_tolerance))')

if [[ -n $out ]]; then
  printf '%s\n' "$report" >"$out"
  echo "wrote $out"
fi
jq -r '.days[] | "\(.day)  Cost Explorer $\(.cost_explorer_usd | . * 100 | round / 100)  vramless $\(.vramless_usd | . * 100 | round / 100)  \(if .within_tolerance then "ok" else "OFF" end)"' <<<"$report"

if [[ $(jq '.days | length' <<<"$report") -eq 0 ]]; then
  echo "reconcile: Cost Explorer has no day in range. Is the vramless:stack tag activated for cost allocation?" >&2
  exit 2
fi
[[ $(jq '.all_within_tolerance' <<<"$report") == true ]]
