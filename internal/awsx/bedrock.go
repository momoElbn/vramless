package awsx

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
)

// BedrockControl reads Bedrock's inference profiles and the account's data
// retention mode. Vramless never changes either.
type BedrockControl interface {
	GetInferenceProfile(context.Context, *bedrock.GetInferenceProfileInput, ...func(*bedrock.Options)) (*bedrock.GetInferenceProfileOutput, error)
	GetAccountDataRetention(context.Context, *bedrock.GetAccountDataRetentionInput, ...func(*bedrock.Options)) (*bedrock.GetAccountDataRetentionOutput, error)
}

// bedrockService is the Service Quotas code of Bedrock's quotas.
const bedrockService = "bedrock"

// ProfileRegions returns, sorted, the Regions an inference profile may send
// a request to, read from its models' ARNs. anywhere is true when one of
// them names no Region: a global profile lists the model as
// arn:aws:bedrock:::foundation-model/<id>, for any Region Bedrock serves it
// in, next to the source Region; regions then holds only the named ones and
// isn't the whole list.
func ProfileRegions(ctx context.Context, c *Clients, profileID string) (regions []string, anywhere bool, err error) {
	out, err := c.BedrockControl.GetInferenceProfile(ctx, &bedrock.GetInferenceProfileInput{InferenceProfileIdentifier: aws.String(profileID)})
	if err != nil {
		return nil, false, fmt.Errorf("read inference profile %s: %w", profileID, err)
	}
	for _, m := range out.Models {
		a, err := arn.Parse(aws.ToString(m.ModelArn))
		switch {
		case err != nil:
			continue
		case a.Region == "":
			anywhere = true
		case !slices.Contains(regions, a.Region):
			regions = append(regions, a.Region)
		}
	}
	slices.Sort(regions)
	if len(regions) == 0 && !anywhere {
		return nil, false, fmt.Errorf("inference profile %s names no Region", profileID)
	}
	return regions, anywhere, nil
}

// DataRetention returns the account's Bedrock data retention mode in the
// clients' Region, for the runtime endpoint: none, default, aws_review,
// provider_data_share or inherit.
func DataRetention(ctx context.Context, c *Clients) (string, error) {
	out, err := c.BedrockControl.GetAccountDataRetention(ctx, &bedrock.GetAccountDataRetentionInput{})
	if err != nil {
		return "", fmt.Errorf("read Bedrock's data retention mode: %w", err)
	}
	return string(out.Mode), nil
}

// RetentionMeaning says in a few words what a data retention mode keeps
// (Bedrock's data retention page).
func RetentionMeaning(mode string) string {
	switch mode {
	case "none":
		return "Bedrock keeps nothing"
	case "inherit":
		return "each model's own default; for most, abuse detection may keep flagged requests"
	case "default":
		return "abuse detection may keep flagged requests"
	case "aws_review":
		return "requests may be kept for AWS to review"
	case "provider_data_share":
		return "flagged requests may be kept and shared with the model's maker"
	default:
		return "unknown mode"
	}
}

// BedrockQuotaCheck checks that a frontier model's tokens-per-minute quota
// for its routing isn't 0. name is the model's name; code the quota's.
func BedrockQuotaCheck(ctx context.Context, c *Clients, name, code string) Check {
	check := Check{Name: "Bedrock quota for " + name}
	if code == "" {
		check.Detail = "not checked: the catalog doesn't name its quota"
		return check
	}
	url := "https://" + c.Region + ".console.aws.amazon.com/servicequotas/home/services/bedrock/quotas/" + code + "?region=" + c.Region
	have, err := serviceQuotaValue(ctx, c.Quotas, bedrockService, code)
	if err != nil {
		check.Problem, check.Fix, check.Warning = "can't read it: "+apiMessage(err), "look at "+url, true
		return check
	}
	if have > 0 {
		check.Detail = fmt.Sprintf("%s tokens per minute", strings.TrimSuffix(fmt.Sprintf("%.0f", have), ".0"))
		return check
	}
	check.Problem = "the account's tokens-per-minute quota is 0 (" + code + ")"
	check.Fix = "request an increase at " + url + " (it can take days), choose another frontier model (`vramless models`), or use `--fallback off`"
	if open, ok := openServiceRequest(ctx, c.Quotas, bedrockService, code); ok {
		check.Pending = true
		check.Fix = fmt.Sprintf("wait for AWS's answer to the request for %.0f (it can take days), or choose another frontier model; the request is at %s", aws.ToFloat64(open.DesiredValue), url)
	}
	return check
}
