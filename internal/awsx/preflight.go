package awsx

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
)

// Requirements are what a stack needs from the account and region.
type Requirements struct {
	// InstanceTypes are the profile's types, most preferred first.
	InstanceTypes []string
	// GPU says which Spot vCPU quota applies.
	GPU bool
	// Service is set when the gateway will run as a user service, which can't
	// see credentials exported in the shell.
	Service bool
}

// Check is one result of the preflight.
type Check struct {
	Name string
	// Problem is what is wrong; empty when the check passed.
	Problem string
	// Fix is what to do about it: a command or a console link.
	Fix string
	// Warning marks a problem that doesn't stop `up`: the check itself could
	// not run.
	Warning bool
	// Detail says what was found, for a check that passed.
	Detail string
}

// Failed reports whether the check must be fixed before going on.
func (c Check) Failed() bool { return c.Problem != "" && !c.Warning }

// EC2 vCPU quotas for Spot instances, by family.
const (
	standardSpotQuota = "L-34B43A08" // All Standard (A, C, D, H, I, M, R, T, Z) Spot Instance Requests
	gpuSpotQuota      = "L-3819A6DF" // All G and VT Spot Instance Requests
)

// quotaURL is the console page of an EC2 quota.
func quotaURL(region, code string) string {
	return "https://" + region + ".console.aws.amazon.com/servicequotas/home/services/ec2/quotas/" + code + "?region=" + region
}

// Preflight checks that the credentials work and that the region can run the
// stack: it offers one of the instance types and the account's Spot quota
// covers it. It only reads. It returns the account ID when the credentials
// work; without them the other checks are skipped.
func Preflight(ctx context.Context, c *Clients, req Requirements) (account string, checks []Check) {
	account, err := Account(ctx, c.STS)
	if err != nil {
		return "", []Check{{
			Name:    "AWS credentials",
			Problem: err.Error(),
			Fix:     "sign in with `aws sso login`, or set up a profile with `aws configure` (AWS_PROFILE picks one)",
		}}
	}
	cred := Check{Name: "AWS credentials", Detail: "account ********" + last4(account)}
	if req.Service && c.CredentialsFromEnv(ctx) {
		cred.Problem = "they come from AWS_ACCESS_KEY_ID in this shell, which the gateway (a user service) can't see"
		cred.Fix = "put them in a profile (`aws configure sso`, or `aws configure`), unset the variables and set AWS_PROFILE"
	}
	checks = append(checks, cred)

	offered, check := offerings(ctx, c, req.InstanceTypes)
	checks = append(checks, check)
	if check.Failed() {
		return account, checks
	}
	if len(offered) == 0 {
		offered = req.InstanceTypes // the offerings could not be read
	}
	return account, append(checks, quota(ctx, c, offered, req.GPU))
}

func last4(s string) string {
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}

// offerings returns the profile's types that some zone of the region offers.
func offerings(ctx context.Context, c *Clients, types []string) ([]string, Check) {
	check := Check{Name: "instance types in " + c.Region}
	var offered []string
	in := &ec2.DescribeInstanceTypeOfferingsInput{
		LocationType: ec2types.LocationTypeAvailabilityZone,
		Filters:      []ec2types.Filter{{Name: aws.String("instance-type"), Values: types}},
	}
	for {
		out, err := c.EC2.DescribeInstanceTypeOfferings(ctx, in)
		if err != nil {
			check.Problem = fmt.Sprintf("can't list what %s offers: %v", c.Region, err)
			check.Fix = "check that the region is enabled for the account and that your credentials may call ec2:DescribeInstanceTypeOfferings"
			return nil, check
		}
		for _, o := range out.InstanceTypeOfferings {
			if t := string(o.InstanceType); !slices.Contains(offered, t) {
				offered = append(offered, t)
			}
		}
		if out.NextToken == nil {
			break
		}
		in.NextToken = out.NextToken
	}
	if len(offered) == 0 {
		check.Problem = fmt.Sprintf("%s offers none of %s", c.Region, strings.Join(types, ", "))
		check.Fix = "use a region that does: set `region` in ~/.vramless/config.yaml, or VRAMLESS_REGION for one run"
		return nil, check
	}
	// Keep the profile's order.
	offered = slices.DeleteFunc(slices.Clone(types), func(t string) bool { return !slices.Contains(offered, t) })
	check.Detail = strings.Join(offered, ", ")
	return offered, check
}

// quota checks that the Spot vCPU quota covers the smallest offered type.
func quota(ctx context.Context, c *Clients, types []string, gpu bool) Check {
	code, name := standardSpotQuota, "Spot vCPU quota (Standard instances)"
	if gpu {
		code, name = gpuSpotQuota, "Spot vCPU quota (G and VT instances)"
	}
	check := Check{Name: name}
	unknown := func(err error) Check {
		check.Problem = fmt.Sprintf("could not be checked: %v", err)
		check.Fix = "look at " + quotaURL(c.Region, code)
		check.Warning = true
		return check
	}

	in := &ec2.DescribeInstanceTypesInput{}
	for _, t := range types {
		in.InstanceTypes = append(in.InstanceTypes, ec2types.InstanceType(t))
	}
	out, err := c.EC2.DescribeInstanceTypes(ctx, in)
	if err != nil {
		return unknown(err)
	}
	need := int32(0)
	for _, t := range out.InstanceTypes {
		if t.VCpuInfo == nil {
			continue
		}
		if v := aws.ToInt32(t.VCpuInfo.DefaultVCpus); need == 0 || v < need {
			need = v
		}
	}
	if need == 0 {
		return unknown(fmt.Errorf("EC2 gave no vCPU count for %s", strings.Join(types, ", ")))
	}

	have, err := quotaValue(ctx, c.Quotas, code)
	if err != nil {
		return unknown(err)
	}
	if have < float64(need) {
		check.Problem = fmt.Sprintf("it is %.0f vCPUs in %s and the instance needs %d", have, c.Region, need)
		check.Fix = "request an increase at " + quotaURL(c.Region, code) + " (it can take days), or use `--model dev-tiny` on a CPU meanwhile"
		return check
	}
	check.Detail = fmt.Sprintf("%.0f vCPUs, %d needed", have, need)
	return check
}

// quotaValue returns the account's value of an EC2 quota: the applied one, or
// AWS's default when the account has none.
func quotaValue(ctx context.Context, q Quotas, code string) (float64, error) {
	out, err := q.GetServiceQuota(ctx, &servicequotas.GetServiceQuotaInput{ServiceCode: aws.String("ec2"), QuotaCode: aws.String(code)})
	if err == nil && out.Quota != nil && out.Quota.Value != nil {
		return *out.Quota.Value, nil
	}
	if err != nil && !hasCode(err, "NoSuchResourceException") {
		return 0, err
	}
	def, err := q.GetAWSDefaultServiceQuota(ctx, &servicequotas.GetAWSDefaultServiceQuotaInput{ServiceCode: aws.String("ec2"), QuotaCode: aws.String(code)})
	if err != nil {
		return 0, err
	}
	if def.Quota == nil || def.Quota.Value == nil {
		return 0, fmt.Errorf("quota %s has no value", code)
	}
	return *def.Quota.Value, nil
}
