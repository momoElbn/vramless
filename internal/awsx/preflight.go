package awsx

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"
	"github.com/aws/smithy-go"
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
	// BedrockModelID, when set, adds the one-token Bedrock call through that
	// model or inference profile. It is billed, so the caller asks first.
	BedrockModelID string
}

// Check is one result of the preflight.
type Check struct {
	Name string
	// Problem is what is wrong; empty when the check passed.
	Problem string
	// Fix is what to do about it: a command or a console link.
	Fix string
	// Warning marks a problem that doesn't stop `up`: the check itself could
	// not run, or the account works but less well than it could.
	Warning bool
	// Detail says what was found, for a check that passed.
	Detail string
	// Pending is set on a quota check that failed while a request to raise the
	// quota is still open: the person can only wait, or use a CPU meanwhile.
	Pending bool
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

// Preflight is the one list of checks, run by init, up and status: the
// credentials work, the region offers one of the instance types, the account's
// Spot quota covers it, and, when req asks for it, Bedrock answers. It only
// reads, apart from the Bedrock call. It returns the account ID when the
// credentials work; without them the other checks are skipped.
func Preflight(ctx context.Context, c *Clients, req Requirements) (account string, checks []Check) {
	account, cred := Credentials(ctx, c, req.Service)
	checks = append(checks, cred)
	if account == "" {
		return "", checks
	}

	offered, check := offerings(ctx, c, req.InstanceTypes)
	checks = append(checks, check)
	if !check.Failed() {
		if len(offered) == 0 {
			offered = req.InstanceTypes // the offerings could not be read
		}
		checks = append(checks, quota(ctx, c, offered, req.GPU))
	}
	if req.BedrockModelID != "" {
		checks = append(checks, BedrockCheck(ctx, c, req.BedrockModelID))
	}
	return account, checks
}

// Credentials checks that the AWS credentials work, and returns the account ID
// (empty when they don't). With service set, credentials that exist only as
// variables in the shell fail the check: the gateway, a user service, can't
// see them.
func Credentials(ctx context.Context, c *Clients, service bool) (account string, check Check) {
	account, err := Account(ctx, c.STS)
	if err != nil {
		return "", Check{
			Name:    "AWS credentials",
			Problem: err.Error(),
			Fix:     "sign in with `aws sso login`, or set up a profile with `aws configure` (AWS_PROFILE picks one)",
		}
	}
	check = Check{Name: "AWS credentials", Detail: "account ********" + last4(account)}
	if service && c.CredentialsFromEnv(ctx) {
		check.Problem = "they come from AWS_ACCESS_KEY_ID in this shell, which the gateway (a user service) can't see"
		check.Fix = "put them in a profile (`aws configure sso`, or `aws configure`), unset the variables and set AWS_PROFILE"
	}
	return account, check
}

// bedrockCheckTokens is the output limit of the check's call. Some models
// refuse a smaller one: Amazon Ergo 1.0 answered "The provided request is not
// valid" to a limit of 1 and of 8 and answered 16 (2026-12-18), while the same
// model answered a limit of 1 the day before. 16 tokens cost nothing, and a
// check that fails on a model that works is worse than a check that costs a
// few more tokens.
const bedrockCheckTokens = 16

// BedrockCheck makes a tiny call to the fallback: Converse, a few output
// tokens. A failure never stops init: the fallback just can't answer, and the
// check says why and what to do.
func BedrockCheck(ctx context.Context, c *Clients, modelID string) Check {
	check := Check{Name: "Bedrock fallback (" + modelID + ")"}
	if c.Bedrock == nil {
		check.Problem, check.Fix, check.Warning = "this build has no Bedrock client", "report this as a bug", true
		return check
	}
	_, err := c.Bedrock.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(modelID),
		Messages: []bedrocktypes.Message{{
			Role:    bedrocktypes.ConversationRoleUser,
			Content: []bedrocktypes.ContentBlock{&bedrocktypes.ContentBlockMemberText{Value: "Reply with OK."}},
		}},
		InferenceConfig: &bedrocktypes.InferenceConfiguration{MaxTokens: aws.Int32(bedrockCheckTokens)},
	})
	if err == nil {
		check.Detail = "it answered"
		return check
	}
	check.Warning = true
	off := "; or keep the fallback off (`--fallback off`)"
	switch {
	case hasCode(err, "ThrottlingException", "ServiceQuotaExceededException"):
		check.Problem = "no quota: the account's tokens-per-minute quota for this model is probably 0"
		check.Fix = "request an increase at " + bedrockQuotaURL(c.Region) + " (it can take days)" + off
	case hasCode(err, "AccessDeniedException"):
		check.Problem = "this account can't call the model yet"
		check.Fix = "enable it at " + bedrockAccessURL(c.Region) + ", and allow bedrock:InvokeModel on it and its inference profile" + off
	case hasCode(err, "ResourceNotFoundException", "ModelNotReadyException") ||
		(hasCode(err, "ValidationException") && strings.Contains(strings.ToLower(apiMessage(err)), "model identifier")):
		check.Problem = "the model isn't available to this account in " + c.Region
		check.Fix = "enable it at " + bedrockAccessURL(c.Region) + off
	case hasCode(err, "ValidationException"):
		// The model was found and refused the request: say what AWS said, not that
		// the model is missing.
		check.Problem = "the model refused the check's request: " + apiMessage(err)
		check.Fix = "this doesn't mean the model is missing; run `scripts/preflight.sh " + c.Region + "` for the details, or try a request in the Bedrock playground" + off
	default:
		check.Problem = "the call failed: " + apiMessage(err)
		check.Fix = "run `scripts/preflight.sh " + c.Region + "` for the details" + off
	}
	return check
}

// apiMessage is what AWS said, without the SDK's operation and request ID
// around it.
func apiMessage(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) && api.ErrorMessage() != "" {
		return api.ErrorMessage()
	}
	return err.Error()
}

func bedrockQuotaURL(region string) string {
	return "https://" + region + ".console.aws.amazon.com/servicequotas/home/services/bedrock/quotas?region=" + region
}

func bedrockAccessURL(region string) string {
	return "https://" + region + ".console.aws.amazon.com/bedrock/home?region=" + region + "#/modelaccess"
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

// quota checks that the Spot vCPU quota covers the smallest offered type. A
// quota under twice the smallest one only warns: a wake soon after the GPU
// stopped then can't launch until the old instance is gone, whichever type
// Spot picks, as both count against the quota, and AWS retries the launch at
// growing intervals. A quota that holds two of the smaller types but not two
// of the largest one doesn't warn: Spot rarely picks the largest, and the
// check would tell most people something that isn't so.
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
		v := aws.ToInt32(t.VCpuInfo.DefaultVCpus)
		if need == 0 || v < need {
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
		// An open request means the person already asked: say so, and don't
		// tell them to ask again.
		if open, ok := openRequest(ctx, c.Quotas, code); ok {
			check.Pending = true
			since := ""
			if open.Created != nil {
				since = " since " + open.Created.Format("2006-01-02")
			}
			check.Problem += fmt.Sprintf("; your request for %.0f vCPUs is still open (%s%s)", aws.ToFloat64(open.DesiredValue), open.Status, since)
			check.Fix = "wait for AWS's answer (it can take days), or use `--model dev-tiny` on a CPU meanwhile; the request is at " + quotaURL(c.Region, code)
		}
		return check
	}
	check.Detail = fmt.Sprintf("%.0f vCPUs, %d needed", have, need)
	if room := 2 * need; have < float64(room) {
		check.Warning = true
		check.Problem = fmt.Sprintf("it is %.0f vCPUs in %s: enough for one instance, but a wake soon after the GPU stops can't launch until the old instance has terminated, which makes that cold start much longer; %d vCPUs avoid the wait", have, c.Region, room)
		check.Fix = fmt.Sprintf("request %d vCPUs at %s", room, quotaURL(c.Region, code))
		if open, ok := openRequest(ctx, c.Quotas, code); ok && aws.ToFloat64(open.DesiredValue) >= float64(room) {
			check.Pending = true
			check.Problem += fmt.Sprintf("; your request for %.0f vCPUs is still open (%s)", aws.ToFloat64(open.DesiredValue), open.Status)
			check.Fix = "wait for AWS's answer; the request is at " + quotaURL(c.Region, code)
		}
	}
	return check
}

// quotaValue returns the account's value of an EC2 quota: the applied one, or
// AWS's default when the account has none.
func quotaValue(ctx context.Context, q Quotas, code string) (float64, error) {
	return serviceQuotaValue(ctx, q, "ec2", code)
}

// serviceQuotaValue returns the account's value of a service's quota: the
// applied one, or AWS's default when the account has none.
func serviceQuotaValue(ctx context.Context, q Quotas, service, code string) (float64, error) {
	out, err := q.GetServiceQuota(ctx, &servicequotas.GetServiceQuotaInput{ServiceCode: aws.String(service), QuotaCode: aws.String(code)})
	if err == nil && out.Quota != nil && out.Quota.Value != nil {
		return *out.Quota.Value, nil
	}
	if err != nil && !hasCode(err, "NoSuchResourceException") {
		return 0, err
	}
	def, err := q.GetAWSDefaultServiceQuota(ctx, &servicequotas.GetAWSDefaultServiceQuotaInput{ServiceCode: aws.String(service), QuotaCode: aws.String(code)})
	if err != nil {
		return 0, err
	}
	if def.Quota == nil || def.Quota.Value == nil {
		return 0, fmt.Errorf("quota %s has no value", code)
	}
	return *def.Quota.Value, nil
}

// openRequest returns the account's request to raise a quota that AWS hasn't
// answered yet.
func openRequest(ctx context.Context, q Quotas, code string) (quotatypes.RequestedServiceQuotaChange, bool) {
	return openServiceRequest(ctx, q, "ec2", code)
}

func openServiceRequest(ctx context.Context, q Quotas, service, code string) (quotatypes.RequestedServiceQuotaChange, bool) {
	out, err := q.ListRequestedServiceQuotaChangeHistoryByQuota(ctx, &servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaInput{
		ServiceCode: aws.String(service), QuotaCode: aws.String(code),
	})
	if err != nil {
		return quotatypes.RequestedServiceQuotaChange{}, false
	}
	for _, r := range out.RequestedQuotas {
		if r.Status == quotatypes.RequestStatusPending || r.Status == quotatypes.RequestStatusCaseOpened {
			return r, true
		}
	}
	return quotatypes.RequestedServiceQuotaChange{}, false
}
