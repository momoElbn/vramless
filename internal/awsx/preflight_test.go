package awsx_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"
	"github.com/aws/smithy-go"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

const sonnet = "ca.anthropic.claude-sonnet-5-5"

func apiErr(code, msg string) error { return &smithy.GenericAPIError{Code: code, Message: msg} }

func find(t *testing.T, checks []awsx.Check, name string) awsx.Check {
	t.Helper()
	for _, c := range checks {
		if strings.Contains(c.Name, name) {
			return c
		}
	}
	t.Fatalf("no check named like %q in %+v", name, checks)
	return awsx.Check{}
}

// Each check passes on a healthy account, and each way it can fail says what
// is wrong and how to fix it.
func TestEveryCheckPassesAndEveryFailureNamesItsFix(t *testing.T) {
	ctx := context.Background()
	req := awsx.Requirements{InstanceTypes: []string{"m7i.xlarge", "m6i.xlarge"}, Service: true, BedrockModelID: sonnet}

	healthy := awsfake.New(region)
	_, checks := awsx.Preflight(ctx, healthy.Clients(), req)
	if len(checks) != 4 {
		t.Fatalf("%d checks on a healthy account, want credentials, instance types, quota and Bedrock: %+v", len(checks), checks)
	}
	for _, c := range checks {
		if c.Problem != "" || c.Detail == "" {
			t.Errorf("%s: problem %q, detail %q on a healthy account", c.Name, c.Problem, c.Detail)
		}
	}

	for _, tc := range []struct {
		name   string
		broken func(*awsfake.Cloud)
		check  string // the check that must fail
		want   string // what its problem says
		fix    string // what its fix says
	}{
		{"credentials expired", func(c *awsfake.Cloud) { c.Errors["GetCallerIdentity"] = errors.New("the SSO session has expired") },
			"credentials", "expired", "aws sso login"},
		{"credentials in the shell", func(c *awsfake.Cloud) { c.Source = "EnvConfigCredentials" },
			"credentials", "AWS_ACCESS_KEY_ID", "AWS_PROFILE"},
		{"instance type not offered", func(c *awsfake.Cloud) { c.Offered = nil },
			"instance types", "offers none of", "VRAMLESS_REGION"},
		{"offerings unreadable", func(c *awsfake.Cloud) { c.Errors["DescribeInstanceTypeOfferings"] = errors.New("denied") },
			"instance types", "can't list", "ec2:DescribeInstanceTypeOfferings"},
		{"quota too small", func(c *awsfake.Cloud) { c.Quotas["L-34B43A08"] = 2 },
			"Spot vCPU quota", "it is 2 vCPUs", "servicequotas"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cloud := awsfake.New(region)
			tc.broken(cloud)
			_, checks := awsx.Preflight(ctx, cloud.Clients(), req)
			c := find(t, checks, tc.check)
			if !c.Failed() || !strings.Contains(c.Problem, tc.want) || !strings.Contains(c.Fix, tc.fix) {
				t.Errorf("%s: failed=%v problem=%q fix=%q, want a failure saying %q and %q", c.Name, c.Failed(), c.Problem, c.Fix, tc.want, tc.fix)
			}
		})
	}
}

func TestQuotaSaysWhenARequestIsStillOpen(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.Quotas["L-3819A6DF"] = 0
	created := time.Date(2026, 12, 13, 14, 46, 0, 0, time.UTC)
	cloud.QuotaRequests = map[string][]quotatypes.RequestedServiceQuotaChange{"L-3819A6DF": {
		{Status: quotatypes.RequestStatusDenied, DesiredValue: aws.Float64(4)},
		{Status: quotatypes.RequestStatusCaseOpened, DesiredValue: aws.Float64(8), Created: &created},
	}}
	_, checks := awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"g7e.2xlarge"}, GPU: true})
	c := find(t, checks, "G and VT")
	if !c.Failed() || !c.Pending {
		t.Fatalf("check = %+v, want a failure marked as pending", c)
	}
	for _, want := range []string{"your request for 8 vCPUs is still open", "CASE_OPENED since 2026-12-13"} {
		if !strings.Contains(c.Problem, want) {
			t.Errorf("problem = %q, want %q", c.Problem, want)
		}
	}
	if !strings.Contains(c.Fix, "--model dev-tiny") || strings.Contains(c.Fix, "request an increase") {
		t.Errorf("fix = %q: it should offer dev-tiny and not tell the person to ask again", c.Fix)
	}

	// No open request: the person is told to make one.
	cloud.QuotaRequests = nil
	_, checks = awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"g7e.2xlarge"}, GPU: true})
	if c := find(t, checks, "G and VT"); c.Pending || !strings.Contains(c.Fix, "request an increase") {
		t.Errorf("check = %+v, want a failure that says to request an increase", c)
	}

	// A request that can't be read doesn't hide the quota problem.
	cloud.Errors["ListRequestedServiceQuotaChangeHistoryByQuota"] = errors.New("denied")
	_, checks = awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"g7e.2xlarge"}, GPU: true})
	if c := find(t, checks, "G and VT"); !c.Failed() || c.Pending {
		t.Errorf("check = %+v", c)
	}
}

// A quota that fits one instance of even the smallest type but not two passes
// with a warning: a wake soon after the GPU stopped has to wait for the old
// instance to go, whichever type Spot picks.
func TestQuotaWarnsWithoutRoomForAReplacement(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.Offered = append(cloud.Offered, "g7e.4xlarge")
	cloud.Quotas["L-3819A6DF"] = 8
	req := awsx.Requirements{InstanceTypes: []string{"g7e.2xlarge", "g7e.4xlarge"}, GPU: true}
	_, checks := awsx.Preflight(context.Background(), cloud.Clients(), req)
	c := find(t, checks, "G and VT")
	if c.Failed() || !c.Warning || !strings.Contains(c.Problem, "16 vCPUs avoid the wait") || !strings.Contains(c.Fix, "request 16 vCPUs") {
		t.Fatalf("check = %+v, want a warning asking for 16 vCPUs", c)
	}

	created := time.Date(2026, 12, 15, 22, 11, 0, 0, time.UTC)
	cloud.QuotaRequests = map[string][]quotatypes.RequestedServiceQuotaChange{"L-3819A6DF": {
		{Status: quotatypes.RequestStatusPending, DesiredValue: aws.Float64(16), Created: &created},
	}}
	_, checks = awsx.Preflight(context.Background(), cloud.Clients(), req)
	if c := find(t, checks, "G and VT"); !c.Pending || !strings.Contains(c.Problem, "your request for 16 vCPUs is still open") || strings.Contains(c.Fix, "request 16") {
		t.Errorf("check = %+v, want the open request named and no new one asked for", c)
	}

	cloud.Quotas["L-3819A6DF"] = 16
	_, checks = awsx.Preflight(context.Background(), cloud.Clients(), req)
	if c := find(t, checks, "G and VT"); c.Problem != "" {
		t.Errorf("check = %+v, want a pass at 16 vCPUs", c)
	}
}

// The budget profile lists g6.8xlarge (32 vCPUs) with smaller types. A quota
// of 32 holds two of the others, and Spot rarely picks the largest, so the
// check doesn't warn: it did, and told people their 32 vCPUs weren't enough.
func TestQuotaDoesNotWarnForTheBudgetProfileAt32(t *testing.T) {
	cloud := awsfake.New(region)
	types := []string{"g6.2xlarge", "g6.4xlarge", "gr6.4xlarge", "g6.8xlarge"}
	cloud.Offered = append(cloud.Offered, "gr6.4xlarge", "g6.8xlarge")
	cloud.VCPUs["gr6.4xlarge"], cloud.VCPUs["g6.8xlarge"] = 16, 32
	cloud.Quotas["L-3819A6DF"] = 32
	_, checks := awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: types, GPU: true})
	if c := find(t, checks, "G and VT"); c.Problem != "" || c.Warning || c.Detail != "32 vCPUs, 8 needed" {
		t.Errorf("check = %+v, want a pass: `32 vCPUs, 8 needed`", c)
	}
}

func TestBedrockCheckMakesOneCallAndOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New(region)
	req := awsx.Requirements{InstanceTypes: []string{"m7i.xlarge"}}
	awsx.Preflight(ctx, cloud.Clients(), req)
	if cloud.BedrockAnswers != 0 || slices.Contains(cloud.Calls(), "Converse "+sonnet) {
		t.Error("the preflight called Bedrock without being asked: that call is billed")
	}

	req.BedrockModelID = sonnet
	_, checks := awsx.Preflight(ctx, cloud.Clients(), req)
	if cloud.BedrockAnswers != 1 {
		t.Errorf("%d Bedrock calls, want one", cloud.BedrockAnswers)
	}
	if c := find(t, checks, "Bedrock"); c.Problem != "" || c.Detail != "it answered" || !strings.Contains(c.Name, sonnet) {
		t.Errorf("check = %+v", c)
	}
}

func TestBedrockFailuresNeverStopTheRunAndNameTheirFix(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string // in the problem
		fix  string
	}{
		{"no quota", apiErr("ThrottlingException", "Too many requests"), "tokens-per-minute quota", "servicequotas/home/services/bedrock"},
		{"quota exceeded", apiErr("ServiceQuotaExceededException", "limit"), "tokens-per-minute quota", "servicequotas/home/services/bedrock"},
		{"access denied", apiErr("AccessDeniedException", "not authorized to perform bedrock:InvokeModel"), "can't call the model yet", "bedrock:InvokeModel"},
		{"other API error", apiErr("InternalServerException", "try later"), "the call failed: try later", "scripts/preflight.sh " + region},
		{"not available", apiErr("ValidationException", "The provided model identifier is invalid"), "isn't available to this account", "#/modelaccess"},
		{"the model refuses the request", apiErr("ValidationException", "The model returned the following errors: The provided request is not valid"), "refused the check's request: The model returned the following errors: The provided request is not valid", "doesn't mean the model is missing"},
		{"not found", apiErr("ResourceNotFoundException", "no such model"), "isn't available to this account", "#/modelaccess"},
		{"something else", errors.New("connection reset"), "the call failed: connection reset", "scripts/preflight.sh " + region},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cloud := awsfake.New(region)
			cloud.Errors["Converse"] = tc.err
			_, checks := awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"m7i.xlarge"}, BedrockModelID: sonnet})
			c := find(t, checks, "Bedrock")
			switch {
			case c.Problem == "" || !c.Warning || c.Failed():
				t.Errorf("check = %+v, want a warning", c)
			case !strings.Contains(c.Problem, tc.want):
				t.Errorf("problem = %q, want %q", c.Problem, tc.want)
			case !strings.Contains(c.Fix, tc.fix) || !strings.Contains(c.Fix, "--fallback off"):
				t.Errorf("fix = %q, want %q and the way to turn the fallback off", c.Fix, tc.fix)
			}
		})
	}
}

// Amazon Ergo 1.0 refused a limit of 1 and of 8 output tokens with "The provided
// request is not valid" and answered 16, so init reported a model that worked
// as unavailable (2026-12-18).
func TestBedrockCheckAsksForEnoughTokensForAModelWithAMinimum(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.BedrockMinTokens = 16
	_, checks := awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"m7i.xlarge"}, BedrockModelID: sonnet})
	if c := find(t, checks, "Bedrock"); c.Problem != "" || c.Detail != "it answered" || cloud.BedrockAnswers != 1 {
		t.Errorf("check = %+v, answers %d: want the model to answer a limit of 16", c, cloud.BedrockAnswers)
	}
}

func TestBedrockIsNotCalledWithoutCredentials(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.Errors["GetCallerIdentity"] = errors.New("expired")
	account, checks := awsx.Preflight(context.Background(), cloud.Clients(), awsx.Requirements{InstanceTypes: []string{"m7i.xlarge"}, BedrockModelID: sonnet})
	if account != "" || len(checks) != 1 || cloud.BedrockAnswers != 0 {
		t.Errorf("account %q, checks %+v, calls %d: want only the credentials check and no call", account, checks, cloud.BedrockAnswers)
	}
}

func TestCredentialsCheck(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New(region)
	account, c := awsx.Credentials(ctx, cloud.Clients(), true)
	if account != awsfake.Account || c.Failed() || !strings.Contains(c.Detail, "********") || strings.Contains(c.Detail, awsfake.Account) {
		t.Errorf("account %q, check %+v: want the account hidden but for its last four digits", account, c)
	}
	cloud.Errors["GetCallerIdentity"] = errors.New("expired")
	if account, c := awsx.Credentials(ctx, cloud.Clients(), true); account != "" || !c.Failed() || !strings.Contains(c.Fix, "aws sso login") {
		t.Errorf("account %q, check %+v", account, c)
	}
}
