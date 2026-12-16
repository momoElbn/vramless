package awsx_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

func TestProfileRegions(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.ProfileRegions = map[string][]string{"us.moonshotai.kimi-k3.1": {"us-west-2", "ca-central-1", "us-east-1", "us-west-2"}}
	got, anywhere, err := awsx.ProfileRegions(context.Background(), cloud.Clients(), "us.moonshotai.kimi-k3.1")
	if want := []string{"ca-central-1", "us-east-1", "us-west-2"}; err != nil || anywhere || !slices.Equal(got, want) {
		t.Errorf("regions = %v, %v, %v; want %v, sorted and once each", got, anywhere, err, want)
	}
	// A global profile, as Bedrock lists it (read 2026-12-15): a Region-less
	// ARN for any Region, and the source Region. It is not "ca-central-1".
	got, anywhere, err = awsx.ProfileRegions(context.Background(), cloud.Clients(), "global.amazon.ergo-1.0")
	if err != nil || !anywhere || !slices.Equal(got, []string{"ca-central-1"}) {
		t.Errorf("global profile: %v, %v, %v; want anywhere", got, anywhere, err)
	}
	cloud.ProfileRegions["empty"] = nil
	if _, _, err := awsx.ProfileRegions(context.Background(), cloud.Clients(), "empty"); err == nil {
		t.Error("a profile without Regions was taken")
	}
	if _, _, err := awsx.ProfileRegions(context.Background(), cloud.Clients(), "eu.x.y"); err == nil || !strings.Contains(err.Error(), "eu.x.y") {
		t.Errorf("an unknown profile: %v", err)
	}
}

func TestDataRetention(t *testing.T) {
	cloud := awsfake.New(region)
	if mode, err := awsx.DataRetention(context.Background(), cloud.Clients()); err != nil || mode != "inherit" {
		t.Errorf("mode = %q, %v", mode, err)
	}
	cloud.Errors["GetAccountDataRetention"] = errors.New("denied")
	if _, err := awsx.DataRetention(context.Background(), cloud.Clients()); err == nil {
		t.Error("an error was hidden")
	}
	for _, mode := range []string{"none", "inherit", "default", "aws_review", "provider_data_share"} {
		if m := awsx.RetentionMeaning(mode); m == "" || m == "unknown mode" {
			t.Errorf("%s has no meaning", mode)
		}
	}
}

func TestBedrockQuotaCheck(t *testing.T) {
	cloud := awsfake.New(region)
	const code = "L-B37A8021"
	if c := awsx.BedrockQuotaCheck(context.Background(), cloud.Clients(), "Kimi K3.1", code); c.Problem != "" || !strings.Contains(c.Detail, "tokens per minute") {
		t.Errorf("a quota above 0: %+v", c)
	}

	cloud.Quotas[code] = 0
	c := awsx.BedrockQuotaCheck(context.Background(), cloud.Clients(), "Kimi K3.1", code)
	if !c.Failed() || c.Pending || !strings.Contains(c.Problem, code) || !strings.Contains(c.Fix, "--fallback off") || !strings.Contains(c.Fix, "servicequotas") {
		t.Errorf("a quota of 0: %+v", c)
	}

	cloud.QuotaRequests = map[string][]quotatypes.RequestedServiceQuotaChange{code: {
		{Status: quotatypes.RequestStatusCaseOpened, DesiredValue: aws.Float64(100000)},
	}}
	if c := awsx.BedrockQuotaCheck(context.Background(), cloud.Clients(), "Kimi K3.1", code); !c.Pending || !strings.Contains(c.Fix, "100000") {
		t.Errorf("an open request: %+v", c)
	}

	cloud.Errors["GetServiceQuota"] = errors.New("denied")
	if c := awsx.BedrockQuotaCheck(context.Background(), cloud.Clients(), "Kimi K3.1", code); !c.Warning || c.Problem == "" {
		t.Errorf("a quota that can't be read: %+v, want a warning", c)
	}
	if c := awsx.BedrockQuotaCheck(context.Background(), cloud.Clients(), "X", ""); c.Problem != "" || !strings.Contains(c.Detail, "not checked") {
		t.Errorf("no quota code: %+v", c)
	}
}
