package awsx

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// OpenRouterKeyParam is the SSM parameter holding a stack's OpenRouter key
// (PLAN.md, Contracts: AWS names).
func OpenRouterKeyParam(stack string) string { return "/vramless/" + stack + "/openrouter-key" }

// ProviderAPIKeyParam is the SSM parameter holding the key of the person's
// own API named name (the config's apis.<name>).
func ProviderAPIKeyParam(stack, name string) string {
	return "/vramless/" + stack + "/api/" + name + "/key"
}

// PutSecret stores value as a SecureString parameter. A new parameter gets
// the stack's tags; an existing one is overwritten and keeps its tags (AWS
// takes tags only when a parameter is created). The value is never logged.
func PutSecret(ctx context.Context, c SSM, name, description, stack, version, value string) error {
	in := &ssm.PutParameterInput{
		Name:        aws.String(name),
		Description: aws.String(description),
		Value:       aws.String(value),
		Type:        ssmtypes.ParameterTypeSecureString,
	}
	tags := Tags(stack, version)
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		in.Tags = append(in.Tags, ssmtypes.Tag{Key: aws.String(k), Value: aws.String(tags[k])})
	}
	_, err := c.PutParameter(ctx, in)
	if hasCode(err, "ParameterAlreadyExists") {
		in.Tags, in.Overwrite = nil, aws.Bool(true)
		_, err = c.PutParameter(ctx, in)
	}
	if err != nil {
		return fmt.Errorf("store %s: %w", name, err)
	}
	return nil
}

// ReadSecret returns a SecureString parameter's value, or an error wrapping
// ErrNotFound when there is none.
func ReadSecret(ctx context.Context, c SSM, name string) (string, error) {
	out, err := c.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name), WithDecryption: aws.Bool(true)})
	if hasCode(err, "ParameterNotFound") {
		return "", fmt.Errorf("%s: %w", name, ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name, err)
	}
	if out.Parameter == nil || aws.ToString(out.Parameter.Value) == "" {
		return "", fmt.Errorf("%s is empty: %w", name, ErrNotFound)
	}
	return aws.ToString(out.Parameter.Value), nil
}
