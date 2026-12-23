// Package awsx is what the CLI and the gateway do in AWS, on top of the SDK
// for Go v2: the preflight checks, the API key in SSM, the security group's
// /32 rule, finding the instance through its Auto Scaling group, and the
// objects in the models bucket. Each function takes the narrow interface it
// needs, which tests fill with awsfake.
package awsx

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/pricing"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

// STS says who the credentials belong to.
type STS interface {
	GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

// EC2 is what Vramless does with EC2.
type EC2 interface {
	DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeInstanceTypes(context.Context, *ec2.DescribeInstanceTypesInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error)
	DescribeInstanceTypeOfferings(context.Context, *ec2.DescribeInstanceTypeOfferingsInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error)
	DescribeSecurityGroups(context.Context, *ec2.DescribeSecurityGroupsInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	DescribeSecurityGroupRules(context.Context, *ec2.DescribeSecurityGroupRulesInput, ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupRulesOutput, error)
	AuthorizeSecurityGroupIngress(context.Context, *ec2.AuthorizeSecurityGroupIngressInput, ...func(*ec2.Options)) (*ec2.AuthorizeSecurityGroupIngressOutput, error)
	RevokeSecurityGroupIngress(context.Context, *ec2.RevokeSecurityGroupIngressInput, ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupIngressOutput, error)
	DescribeSpotPriceHistory(context.Context, *ec2.DescribeSpotPriceHistoryInput, ...func(*ec2.Options)) (*ec2.DescribeSpotPriceHistoryOutput, error)
	GetSpotPlacementScores(context.Context, *ec2.GetSpotPlacementScoresInput, ...func(*ec2.Options)) (*ec2.GetSpotPlacementScoresOutput, error)
}

// AutoScaling is what Vramless does with the stack's group.
type AutoScaling interface {
	DescribeAutoScalingGroups(context.Context, *autoscaling.DescribeAutoScalingGroupsInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
	DescribeScalingActivities(context.Context, *autoscaling.DescribeScalingActivitiesInput, ...func(*autoscaling.Options)) (*autoscaling.DescribeScalingActivitiesOutput, error)
	SetDesiredCapacity(context.Context, *autoscaling.SetDesiredCapacityInput, ...func(*autoscaling.Options)) (*autoscaling.SetDesiredCapacityOutput, error)
	UpdateAutoScalingGroup(context.Context, *autoscaling.UpdateAutoScalingGroupInput, ...func(*autoscaling.Options)) (*autoscaling.UpdateAutoScalingGroupOutput, error)
}

// PricingRegion is where the AWS Price List API answers. It serves the prices
// of every region; nothing but the price query goes there.
const PricingRegion = "us-east-1"

// Pricing is what Vramless reads from the AWS Price List.
type Pricing interface {
	GetProducts(context.Context, *pricing.GetProductsInput, ...func(*pricing.Options)) (*pricing.GetProductsOutput, error)
}

// SSM is what Vramless does with Parameter Store.
type SSM interface {
	GetParameter(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
	PutParameter(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
	DeleteParameter(context.Context, *ssm.DeleteParameterInput, ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error)
}

// S3 is what Vramless does with the models bucket.
type S3 interface {
	HeadBucket(context.Context, *s3.HeadBucketInput, ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
	HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error)
	DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
	ListMultipartUploads(context.Context, *s3.ListMultipartUploadsInput, ...func(*s3.Options)) (*s3.ListMultipartUploadsOutput, error)
	AbortMultipartUpload(context.Context, *s3.AbortMultipartUploadInput, ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error)
	DeleteBucket(context.Context, *s3.DeleteBucketInput, ...func(*s3.Options)) (*s3.DeleteBucketOutput, error)
	ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	// The state bucket's setup (state.go).
	CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
	PutBucketVersioning(context.Context, *s3.PutBucketVersioningInput, ...func(*s3.Options)) (*s3.PutBucketVersioningOutput, error)
	PutBucketEncryption(context.Context, *s3.PutBucketEncryptionInput, ...func(*s3.Options)) (*s3.PutBucketEncryptionOutput, error)
	PutPublicAccessBlock(context.Context, *s3.PutPublicAccessBlockInput, ...func(*s3.Options)) (*s3.PutPublicAccessBlockOutput, error)
	PutBucketPolicy(context.Context, *s3.PutBucketPolicyInput, ...func(*s3.Options)) (*s3.PutBucketPolicyOutput, error)
	PutBucketTagging(context.Context, *s3.PutBucketTaggingInput, ...func(*s3.Options)) (*s3.PutBucketTaggingOutput, error)
	GetBucketTagging(context.Context, *s3.GetBucketTaggingInput, ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error)
}

// Quotas reads the account's service quotas.
type Quotas interface {
	GetServiceQuota(context.Context, *servicequotas.GetServiceQuotaInput, ...func(*servicequotas.Options)) (*servicequotas.GetServiceQuotaOutput, error)
	GetAWSDefaultServiceQuota(context.Context, *servicequotas.GetAWSDefaultServiceQuotaInput, ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error)
	ListRequestedServiceQuotaChangeHistoryByQuota(context.Context, *servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaInput, ...func(*servicequotas.Options)) (*servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaOutput, error)
}

// Bedrock is Bedrock's runtime: the preflight's one-token call, and the
// gateway's frontier model.
type Bedrock interface {
	Converse(context.Context, *bedrockruntime.ConverseInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
	ConverseStream(context.Context, *bedrockruntime.ConverseStreamInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error)
}

// Logs reads the instance's log group.
type Logs interface {
	FilterLogEvents(context.Context, *cloudwatchlogs.FilterLogEventsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.FilterLogEventsOutput, error)
}

// Clients are the services of one region.
type Clients struct {
	Region  string
	STS     STS
	EC2     EC2
	ASG     AutoScaling
	SSM     SSM
	S3      S3
	Quotas  Quotas
	Logs    Logs
	Bedrock Bedrock
	// BedrockControl reads inference profiles and the data retention mode.
	BedrockControl BedrockControl
	// Pricing reads the AWS Price List, in PricingRegion.
	Pricing Pricing
	// DynamoDB is the team table of a Team-tier stack (Phase 12).
	DynamoDB DynamoDB
	// Credentials are what the clients sign with. CredentialSource says where
	// they came from.
	Credentials aws.CredentialsProvider

	// cfg is what Load built the clients from; zero in fakes.
	cfg aws.Config
}

// Load builds the clients for a region, with the credentials the AWS CLI would
// use: the environment, then AWS_PROFILE or the default profile (IAM Identity
// Center included).
func Load(ctx context.Context, region string) (*Clients, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("AWS configuration: %w", err)
	}
	return fromConfig(cfg), nil
}

// In returns the clients for another Region, with the same credentials: a
// frontier model the stack calls outside its own Region (D22, D23) is
// checked there. Fakes, and the clients' own Region, return c.
func (c *Clients) In(region string) *Clients {
	if region == "" || region == c.Region || c.cfg.Credentials == nil {
		return c
	}
	cfg := c.cfg.Copy()
	cfg.Region = region
	return fromConfig(cfg)
}

func fromConfig(cfg aws.Config) *Clients {
	region := cfg.Region
	return &Clients{
		cfg:            cfg,
		Region:         region,
		STS:            sts.NewFromConfig(cfg),
		EC2:            ec2.NewFromConfig(cfg),
		ASG:            autoscaling.NewFromConfig(cfg),
		SSM:            ssm.NewFromConfig(cfg),
		S3:             s3.NewFromConfig(cfg),
		Quotas:         servicequotas.NewFromConfig(cfg),
		Logs:           cloudwatchlogs.NewFromConfig(cfg),
		Bedrock:        bedrockruntime.NewFromConfig(cfg),
		BedrockControl: bedrock.NewFromConfig(cfg),
		Pricing:        pricing.NewFromConfig(cfg, func(o *pricing.Options) { o.Region = PricingRegion }),
		DynamoDB:       dynamodb.NewFromConfig(cfg),
		Credentials:    cfg.Credentials,
	}
}

// envSource is the SDK's name for credentials read from AWS_ACCESS_KEY_ID.
const envSource = "EnvConfigCredentials"

// CredentialsFromEnv reports whether the credentials are the ones exported in
// this shell, which a user service never sees.
func (c *Clients) CredentialsFromEnv(ctx context.Context) bool {
	if c.Credentials == nil {
		return false
	}
	creds, err := c.Credentials.Retrieve(ctx)
	return err == nil && creds.Source == envSource
}

// Account returns the ID of the account the credentials belong to.
func Account(ctx context.Context, c STS) (string, error) {
	out, err := c.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", fmt.Errorf("AWS credentials: %w", err)
	}
	return aws.ToString(out.Account), nil
}

// ErrNotFound is returned when a resource of the stack doesn't exist, usually
// because the stack was never deployed or has been removed.
var ErrNotFound = errors.New("not found")

// hasCode reports whether err is an AWS error with one of the codes.
func hasCode(err error, codes ...string) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, c := range codes {
		if apiErr.ErrorCode() == c {
			return true
		}
	}
	return false
}

// GroupName is the name of a stack's security group, launch template, Auto
// Scaling group, instance role and log group (PLAN.md, Contracts: AWS names).
func GroupName(stack string) string { return "vramless-" + stack + "-gpu" }

// APIKeyParam is the SSM parameter holding a stack's API key.
func APIKeyParam(stack string) string { return "/vramless/" + stack + "/api-key" }

// CertParam is the SSM parameter holding the agent's certificate hash.
func CertParam(stack string) string { return "/vramless/" + stack + "/cert-sha256" }

// BucketName is the models bucket of an account and region.
func BucketName(account, region string) string {
	return "vramless-" + account + "-" + region + "-models"
}

// StateBucketName is the bucket that keeps the Terraform state of every GPU
// stack of an account and region (state.go).
func StateBucketName(account, region string) string {
	return "vramless-" + account + "-" + region + "-state"
}

// Tags are the tags every resource of a stack carries.
func Tags(stack, version string) map[string]string {
	return map[string]string{
		"vramless:stack":   stack,
		"vramless:version": version,
		"vramless:managed": "true",
	}
}
