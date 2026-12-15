// Package solo embeds the solo stack's Terraform module in the CLI
// (PLAN.md, Contracts: Terraform module).
package solo

import "embed"

// Module is everything `terraform apply` needs, the provider lock included.
//
//go:embed *.tf *.tftpl files .terraform.lock.hcl
var Module embed.FS
