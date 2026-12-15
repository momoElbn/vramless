package awsx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// keyBytes is the size of a new API key before hex encoding.
const keyBytes = 32

// ReadAPIKey returns the stack's API key from Parameter Store, or an error
// wrapping ErrNotFound when the stack has none.
func ReadAPIKey(ctx context.Context, c SSM, stack string) (string, error) {
	name := APIKeyParam(stack)
	out, err := c.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(name), WithDecryption: aws.Bool(true)})
	if hasCode(err, "ParameterNotFound") {
		return "", fmt.Errorf("the API key %s: %w", name, ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("read the API key from %s: %w", name, err)
	}
	if out.Parameter == nil || aws.ToString(out.Parameter.Value) == "" {
		return "", fmt.Errorf("the API key %s is empty; delete it and run `vramless up` again", name)
	}
	return aws.ToString(out.Parameter.Value), nil
}

// EnsureAPIKey returns the stack's API key, making a random one as a
// SecureString with the stack's tags when there is none. Terraform doesn't
// create it, so the key never enters its state.
func EnsureAPIKey(ctx context.Context, c SSM, stack, version string) (key string, created bool, err error) {
	key, err = ReadAPIKey(ctx, c, stack)
	if err == nil {
		return key, false, nil
	}
	if !isNotFound(err) {
		return "", false, err
	}
	b := make([]byte, keyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", false, fmt.Errorf("make an API key: %w", err)
	}
	key = hex.EncodeToString(b)
	tags := Tags(stack, version)
	in := &ssm.PutParameterInput{
		Name:        aws.String(APIKeyParam(stack)),
		Description: aws.String("Vramless API key of stack " + stack),
		Value:       aws.String(key),
		Type:        ssmtypes.ParameterTypeSecureString,
	}
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		in.Tags = append(in.Tags, ssmtypes.Tag{Key: aws.String(k), Value: aws.String(tags[k])})
	}
	if _, err := c.PutParameter(ctx, in); err != nil {
		if hasCode(err, "ParameterAlreadyExists") { // another run won the race
			key, err = ReadAPIKey(ctx, c, stack)
			return key, false, err
		}
		return "", false, fmt.Errorf("store the API key in %s: %w", APIKeyParam(stack), err)
	}
	return key, true, nil
}

// DeleteParameter removes a parameter; one that isn't there is fine.
func DeleteParameter(ctx context.Context, c SSM, name string) error {
	_, err := c.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: aws.String(name)})
	if err != nil && !hasCode(err, "ParameterNotFound") {
		return fmt.Errorf("delete %s: %w", name, err)
	}
	return nil
}
