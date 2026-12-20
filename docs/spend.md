# AWS spend

What each live check cost, taken from the AWS Billing console or Cost Explorer (filtered by the `vramless:stack` tag where possible). The cap for each phase is in the Money caps table in [PLAN.md](../PLAN.md); if a phase reaches its cap, stop and ask.

| Date | Phase | What ran | Spend (USD) | Source |
|---|---|---|---|---|
| 2026-12-20 | Budget tier live checks (D28) | Four throwaway-stack runs: two g7.2xlarge (~40 min each, hung loading), one g7.4xlarge (~7 min), one gr6.4xlarge (~10 min), plus their EBS and IPv4 | ≈ $2.1 | Computed from the instances' launch/termination times and the Spot prices `up` read at the runs ($1.31–$1.33 g7.2xlarge, $1.60–$1.72 g7.4xlarge, $0.46–$0.50 gr6.4xlarge); reconcile against Cost Explorer |
| 2026-12-20 | Premium tier live check (D29) | One throwaway-stack run: g7.2xlarge at 524,288 context, ~25 min | ≈ $0.6 | Computed from the instance's launch/termination times and the Spot price `up` read at the run ($1.31–$1.33); reconcile against Cost Explorer |
