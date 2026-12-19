package awsx

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// The state bucket keeps the Terraform state of every GPU stack of an account
// and region, so that any computer signed in to the account can run `up` or
// `down` on a stack another one set up (PLAN.md, Phase 11D). It is made by the
// CLI, not by Terraform: Terraform needs it before it can run, and it has to
// outlive the stacks it describes. A stack's objects are under <stack>/.

// StateTagStack is the vramless:stack tag of the state bucket: it belongs to
// no one stack.
const StateTagStack = "shared"

// StateKey is the object that holds a stack's Terraform state, and the prefix
// of the stack's other objects.
func StateKey(stack string) string { return stack + "/terraform.tfstate" }

// VarsKey is the object that holds the variables a stack was last applied
// with: what the local stack.tfvars.json records, for another computer.
func VarsKey(stack string) string { return stack + "/stack.tfvars.json" }

// StateBucket is the state bucket of one account and region.
func StateBucket(c S3, account, region string) Bucket {
	return Bucket{S3: c, Name: StateBucketName(account, region), Account: account}
}

// EnsureStateBucket makes the state bucket if it isn't there, and sets it up:
// versioned (a bad state can be put back), encrypted, closed to the public and to
// plain HTTP, and tagged, the tags last. A bucket that has the tags is finished
// and is left alone, so a second run changes nothing; one made by a run that
// stopped halfway is finished. It reports whether it made the bucket. A bucket of
// that name in another account is an error.
func EnsureStateBucket(ctx context.Context, c S3, account, region, version string) (b Bucket, created bool, err error) {
	b = StateBucket(c, account, region)
	exists, err := b.Exists(ctx)
	if err != nil {
		return b, false, stateBucketError(b, err)
	}
	if !exists {
		in := &s3.CreateBucketInput{Bucket: aws.String(b.Name)}
		if region != "us-east-1" {
			in.CreateBucketConfiguration = &s3types.CreateBucketConfiguration{LocationConstraint: s3types.BucketLocationConstraint(region)}
		}
		_, err := c.CreateBucket(ctx, in)
		switch {
		case err == nil:
			created = true
		case hasCode(err, "BucketAlreadyOwnedByYou"):
			// Another computer made it a moment ago.
		default:
			return b, false, fmt.Errorf("make the state bucket %s: %w", b.Name, err)
		}
	}
	owner := aws.String(account)
	name := aws.String(b.Name)
	if !created {
		tags, err := c.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: name, ExpectedBucketOwner: owner})
		switch {
		case err == nil:
			for _, t := range tags.TagSet {
				if aws.ToString(t.Key) == "vramless:managed" && aws.ToString(t.Value) == "true" {
					return b, false, nil
				}
			}
		case !hasCode(err, "NoSuchTagSet"):
			return b, false, fmt.Errorf("the state bucket %s: %w", b.Name, err)
		}
	}
	steps := []struct {
		what string
		do   func() error
	}{
		{"turn on versioning", func() error {
			_, err := c.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
				Bucket: name, ExpectedBucketOwner: owner,
				VersioningConfiguration: &s3types.VersioningConfiguration{Status: s3types.BucketVersioningStatusEnabled},
			})
			return err
		}},
		{"turn on encryption", func() error {
			_, err := c.PutBucketEncryption(ctx, &s3.PutBucketEncryptionInput{
				Bucket: name, ExpectedBucketOwner: owner,
				ServerSideEncryptionConfiguration: &s3types.ServerSideEncryptionConfiguration{Rules: []s3types.ServerSideEncryptionRule{{
					ApplyServerSideEncryptionByDefault: &s3types.ServerSideEncryptionByDefault{SSEAlgorithm: s3types.ServerSideEncryptionAes256},
				}}},
			})
			return err
		}},
		{"block public access", func() error {
			_, err := c.PutPublicAccessBlock(ctx, &s3.PutPublicAccessBlockInput{
				Bucket: name, ExpectedBucketOwner: owner,
				PublicAccessBlockConfiguration: &s3types.PublicAccessBlockConfiguration{
					BlockPublicAcls: aws.Bool(true), IgnorePublicAcls: aws.Bool(true),
					BlockPublicPolicy: aws.Bool(true), RestrictPublicBuckets: aws.Bool(true),
				},
			})
			return err
		}},
		{"refuse plain HTTP", func() error {
			_, err := c.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: name, ExpectedBucketOwner: owner, Policy: aws.String(stateBucketPolicy(b.Name))})
			return err
		}},
		{"tag it", func() error {
			tags := Tags(StateTagStack, version)
			var set []s3types.Tag
			for _, k := range sortedKeys(tags) {
				set = append(set, s3types.Tag{Key: aws.String(k), Value: aws.String(tags[k])})
			}
			_, err := c.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: name, ExpectedBucketOwner: owner, Tagging: &s3types.Tagging{TagSet: set}})
			return err
		}},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			return b, created, fmt.Errorf("the state bucket %s: could not %s: %w", b.Name, s.what, err)
		}
	}
	return b, created, nil
}

func stateBucketError(b Bucket, err error) error {
	if hasCode(err, "Forbidden", "AccessDenied") {
		return fmt.Errorf("the state bucket %s: this account can't open it. Is the name taken by another account, or are S3 permissions missing? %w", b.Name, err)
	}
	return err
}

// stateBucketPolicy refuses every request that doesn't use TLS.
func stateBucketPolicy(bucket string) string {
	return `{"Version":"2012-10-17","Statement":[{"Sid":"DenyPlainHTTP","Effect":"Deny","Principal":"*","Action":"s3:*",` +
		`"Resource":["arn:aws:s3:::` + bucket + `","arn:aws:s3:::` + bucket + `/*"],"Condition":{"Bool":{"aws:SecureTransport":"false"}}}]}`
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// StackKeys are the objects of one stack in the state bucket: its state, the
// state's lock file and its recorded variables.
func StackKeys(stack string) []string {
	return []string{StateKey(stack), StateKey(stack) + ".tflock", VarsKey(stack)}
}

// HasState reports whether the stack has a Terraform state object.
func (b Bucket) HasState(ctx context.Context, stack string) (bool, error) {
	return b.Has(ctx, StateKey(stack))
}

// DeleteStack removes the stack's objects. The bucket is versioned, so earlier
// states stay as versions: a state removed by mistake can be put back.
func (b Bucket) DeleteStack(ctx context.Context, stack string) error {
	var ids []s3types.ObjectIdentifier
	for _, k := range StackKeys(stack) {
		ids = append(ids, s3types.ObjectIdentifier{Key: aws.String(k)})
	}
	_, err := b.S3.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(b.Name), ExpectedBucketOwner: aws.String(b.Account),
		Delete: &s3types.Delete{Objects: ids, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return fmt.Errorf("delete the state of stack %s from s3://%s: %w", stack, b.Name, err)
	}
	return nil
}

// StacksWithState lists the stacks that have a state object in the bucket.
func (b Bucket) StacksWithState(ctx context.Context) ([]string, error) {
	var stacks []string
	var token *string
	for {
		out, err := b.S3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket: aws.String(b.Name), ExpectedBucketOwner: aws.String(b.Account), ContinuationToken: token,
		})
		if err != nil {
			return nil, fmt.Errorf("list s3://%s: %w", b.Name, err)
		}
		for _, o := range out.Contents {
			if stack, ok := strings.CutSuffix(aws.ToString(o.Key), "/terraform.tfstate"); ok {
				stacks = append(stacks, stack)
			}
		}
		if !aws.ToBool(out.IsTruncated) {
			break
		}
		token = out.NextContinuationToken
	}
	slices.Sort(stacks)
	return stacks, nil
}

// Put writes a small object, replacing the one there.
func (b Bucket) Put(ctx context.Context, key string, data []byte) error {
	_, err := b.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(b.Name), Key: aws.String(key), Body: bytes.NewReader(data), ExpectedBucketOwner: aws.String(b.Account),
	})
	if err != nil {
		return fmt.Errorf("write s3://%s/%s: %w", b.Name, key, err)
	}
	return nil
}
