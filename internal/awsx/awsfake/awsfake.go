// Package awsfake is one stateful AWS account and region in memory, for tests.
// Cloud implements every interface of awsx: an Auto Scaling group whose
// instances appear and go with the desired capacity, a security group,
// Parameter Store, buckets and quotas. It does only what Vramless calls.
package awsfake

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	controltypes "github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/pricing"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/servicequotas"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"github.com/momoElbn/vramless/internal/awsx"
)

// Account is the fake account's ID.
const Account = "123456789012"

// Instance is a running instance.
type Instance struct {
	ID, Type, AZ, State, TemplateVersion, IP string
	Launch                                   time.Time
}

// Group is an Auto Scaling group.
type Group struct {
	Desired         int32
	TemplateVersion string
	Types           []string
	// Allowed: the group lists Types as the allowed types of one
	// attribute-based override, not an override each.
	Allowed   bool
	Instances []Instance

	// scaleIn counts the reads left before a scale-in to 0 takes effect.
	scaleIn int
	// gone counts the reads left before terminating instances leave.
	gone int
}

// Rule is one inbound rule of the security group.
type Rule struct {
	ID, CIDR string
	Port     int32
	Tags     map[string]string
}

// BucketSettings are the settings of a bucket made with CreateBucket.
type BucketSettings struct {
	Region        string
	Versioning    bool
	Encrypted     bool
	PublicBlocked bool
	Policy        string
	Tags          map[string]string
}

// Object is an object of a bucket.
type Object struct {
	Data     []byte
	Metadata map[string]string
	Tagging  string
}

// Cloud is the fake. Set its fields before use; change them later inside
// Update.
type Cloud struct {
	mu sync.Mutex

	Region string
	// Source is where the credentials say they came from.
	Source string

	Groups     map[string]*Group // by name
	Params     map[string]string
	ParamTags  map[string]map[string]string
	ParamTypes map[string]string

	// SecurityGroups maps a group's name to its ID.
	SecurityGroups map[string]string
	Rules          []Rule

	Buckets map[string]map[string]Object // bucket, then key
	// BucketSettings are what was set on a bucket made through the S3 calls.
	BucketSettings map[string]*BucketSettings

	// Tables is the DynamoDB state: a table, then an item's partition key,
	// then the item. The team store (Phase 12) is its only user.
	Tables map[string]map[string]map[string]dynamodbtypes.AttributeValue

	Offered []string           // instance types the region offers
	VCPUs   map[string]int32   // of an instance type
	Quotas  map[string]float64 // by quota code
	// QuotaRequests are the increase requests of a quota, by code.
	QuotaRequests map[string][]quotatypes.RequestedServiceQuotaChange
	// BedrockAnswers is how many one-token calls Bedrock answered.
	BedrockAnswers int
	// BedrockMinTokens, when set, makes Converse refuse a call whose output limit
	// is smaller, as Amazon Ergo 1.0 does (2026-12-18).
	BedrockMinTokens int32
	// Retention is the account's Bedrock data retention mode.
	Retention string
	// ProfileRegions are the Regions of each inference profile. A profile
	// not in it routes as its prefix says from ca-central-1: ca to
	// ca-central-1 and ca-west-1, us to ca-central-1 and the three US
	// Regions, global to ca-central-1 and us-east-1.
	ProfileRegions map[string][]string
	// SpotPrices are the Spot prices now, by instance type and then zone,
	// as AWS writes them ("0.0880"). Tests set made-up values.
	SpotPrices map[string]map[string]string
	// SpotHistory, when set, is the price history instead: a query gets, for
	// each type and zone, the last change at or before its end time, as AWS
	// answers with the price in effect then.
	SpotHistory []ec2types.SpotPrice
	// SpotPlacementScores are the placement scores by instance type, as AWS
	// reports them; zero means the fake has none and reports no score.
	SpotPlacementScores map[string]int32
	// RegionScores are those of other Regions than the fake's, by Region and
	// instance type.
	RegionScores map[string]map[string]int32
	// PriceList is what the Price List returns, by service code: JSON
	// documents as AWS sends them.
	PriceList map[string][]string

	Activities []awsx.Activity
	Events     []cwtypes.FilteredLogEvent

	// PublicIP is the address new instances get.
	PublicIP string
	// Errors fails the named operation, such as "GetCallerIdentity".
	Errors map[string]error
	// OnDesired runs after the desired capacity changed, without the lock.
	OnDesired func(group string, n int)
	// ScaleInAfter, when set, is how many DescribeAutoScalingGroups calls
	// still show a group's instances in service after it was set to 0, as
	// AWS takes a moment to act. A group set above 0 again before then
	// keeps them, as AWS does.
	ScaleInAfter int
	// TerminatingFor, when set, is how many DescribeAutoScalingGroups calls
	// still list a terminated instance, in the state Terminating, as AWS
	// does while the instance shuts down.
	TerminatingFor int

	calls  []string
	nextID int
}

// New returns a region that offers the catalog's CPU and GPU types with
// enough quota, and holds nothing.
func New(region string) *Cloud {
	return &Cloud{
		Region:         region,
		Source:         "SharedConfigCredentials",
		Groups:         map[string]*Group{},
		Params:         map[string]string{},
		ParamTags:      map[string]map[string]string{},
		ParamTypes:     map[string]string{},
		SecurityGroups: map[string]string{},
		Buckets:        map[string]map[string]Object{},
		BucketSettings: map[string]*BucketSettings{},
		Tables:         map[string]map[string]map[string]dynamodbtypes.AttributeValue{},
		Offered:        []string{"m7i.xlarge", "m6i.xlarge", "c7i.xlarge", "c6i.xlarge", "g7e.2xlarge", "g6.2xlarge", "g6.4xlarge", "g7.2xlarge", "g7.4xlarge"},
		VCPUs: map[string]int32{
			"m7i.xlarge": 4, "m6i.xlarge": 4, "c7i.xlarge": 4, "c6i.xlarge": 4, "g7e.2xlarge": 8, "g7e.4xlarge": 16, "g6.2xlarge": 8, "g6.4xlarge": 16, "g7.2xlarge": 8, "g7.4xlarge": 16,
		},
		// The Spot quotas, and the tokens per minute of the catalog's frontier
		// models: Kimi K3.1 (US and global), Ergo (US, from us-east-1, and
		// global), then the backups on demand in us-east-1. Any other is 0.
		Quotas: map[string]float64{"L-34B43A08": 32, "L-3819A6DF": 32, "L-B37A8021": 1e6, "L-8D6762F0": 1e6,
			"L-6DEC8A2E": 1e7, "L-A0973153": 1e7, "L-B8D04761": 1e8, "L-99316427": 1e8, "L-C43703DE": 1e8, "L-359D5670": 1e8},
		// Ergo's us profile exists only from us-east-1, and routes there.
		ProfileRegions: map[string][]string{"us.amazon.ergo-1.0": {"us-east-1", "us-east-2", "us-west-1", "us-west-2"}},
		Retention:      "inherit",
		PublicIP:       "127.0.0.1",
		Errors:         map[string]error{},
	}
}

// Deploy adds what terraform apply would create for a stack: its group at 0,
// its security group and the certificate parameter.
func (c *Cloud) Deploy(stack string, types []string, templateVersion string) {
	c.Update(func() {
		name := awsx.GroupName(stack)
		c.Groups[name] = &Group{Types: slices.Clone(types), TemplateVersion: templateVersion}
		c.SecurityGroups[name] = "sg-" + stack
		if _, ok := c.Params[awsx.CertParam(stack)]; !ok {
			c.Params[awsx.CertParam(stack)] = "unset"
		}
	})
}

// Update changes the fields while no call reads them.
func (c *Cloud) Update(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

// Calls returns the names of the operations called so far, with what they
// changed, such as "SetDesiredCapacity 1".
func (c *Cloud) Calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.calls)
}

// Mutations returns the calls that changed something.
func (c *Cloud) Mutations() []string {
	return slices.DeleteFunc(c.Calls(), func(s string) bool {
		for _, read := range []string{"Get", "Describe", "Head", "List", "Filter"} {
			if strings.HasPrefix(s, read) {
				return true
			}
		}
		return false
	})
}

// Group returns a copy of the named group, and false if there is none.
func (c *Cloud) Group(name string) (Group, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g, ok := c.Groups[name]
	if !ok {
		return Group{}, false
	}
	out := *g
	out.Types, out.Instances = slices.Clone(g.Types), slices.Clone(g.Instances)
	return out, true
}

// CIDRs returns the addresses let in, in the order they were added.
func (c *Cloud) CIDRs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, r := range c.Rules {
		out = append(out, r.CIDR)
	}
	return out
}

// Clients returns the fake as awsx.Clients.
func (c *Cloud) Clients() *awsx.Clients {
	return &awsx.Clients{
		Region: c.Region, STS: c, EC2: c, ASG: c, SSM: c, S3: c, Quotas: c, Logs: c, Bedrock: c, BedrockControl: c, Pricing: c, DynamoDB: c,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test", Source: c.Source}, nil
		}),
	}
}

// begin locks, records the call and returns the error set for it.
func (c *Cloud) begin(ctx context.Context, op string, detail ...any) (func(), error) {
	c.mu.Lock()
	c.calls = append(c.calls, strings.TrimSpace(op+" "+fmt.Sprintln(detail...)))
	err := c.Errors[op]
	if err == nil {
		err = ctx.Err()
	}
	return c.mu.Unlock, err
}

func apiError(code, format string, args ...any) error {
	return &smithy.GenericAPIError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// --- STS ---

// GetCallerIdentity implements awsx.STS.
func (c *Cloud) GetCallerIdentity(ctx context.Context, _ *sts.GetCallerIdentityInput, _ ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	done, err := c.begin(ctx, "GetCallerIdentity")
	defer done()
	if err != nil {
		return nil, err
	}
	return &sts.GetCallerIdentityOutput{Account: aws.String(Account)}, nil
}

// --- Auto Scaling ---

// DescribeAutoScalingGroups implements awsx.AutoScaling.
func (c *Cloud) DescribeAutoScalingGroups(ctx context.Context, in *autoscaling.DescribeAutoScalingGroupsInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error) {
	done, err := c.begin(ctx, "DescribeAutoScalingGroups")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &autoscaling.DescribeAutoScalingGroupsOutput{}
	for _, name := range slices.Sorted(maps.Keys(c.Groups)) {
		if len(in.AutoScalingGroupNames) > 0 && !slices.Contains(in.AutoScalingGroupNames, name) {
			continue
		}
		g := c.Groups[name]
		if g.gone > 0 {
			if g.gone--; g.gone == 0 {
				g.Instances = slices.DeleteFunc(g.Instances, func(i Instance) bool { return i.State == "Terminating" })
			}
		}
		if g.scaleIn > 0 {
			if g.scaleIn--; g.scaleIn == 0 {
				c.terminate(g)
			}
		}
		lt := &asgtypes.LaunchTemplate{LaunchTemplateSpecification: &asgtypes.LaunchTemplateSpecification{
			LaunchTemplateId: aws.String("lt-" + name), LaunchTemplateName: aws.String(name), Version: aws.String(g.TemplateVersion),
		}}
		if g.Allowed {
			lt.Overrides = []asgtypes.LaunchTemplateOverrides{{InstanceRequirements: &asgtypes.InstanceRequirements{
				AllowedInstanceTypes: slices.Clone(g.Types),
			}}}
		} else {
			for _, t := range g.Types {
				lt.Overrides = append(lt.Overrides, asgtypes.LaunchTemplateOverrides{InstanceType: aws.String(t)})
			}
		}
		a := asgtypes.AutoScalingGroup{
			AutoScalingGroupName: aws.String(name),
			DesiredCapacity:      aws.Int32(g.Desired),
			MixedInstancesPolicy: &asgtypes.MixedInstancesPolicy{LaunchTemplate: lt},
		}
		for _, i := range g.Instances {
			a.Instances = append(a.Instances, asgtypes.Instance{
				InstanceId:       aws.String(i.ID),
				InstanceType:     aws.String(i.Type),
				AvailabilityZone: aws.String(i.AZ),
				LifecycleState:   asgtypes.LifecycleState(i.State),
				LaunchTemplate:   &asgtypes.LaunchTemplateSpecification{Version: aws.String(i.TemplateVersion)},
			})
		}
		out.AutoScalingGroups = append(out.AutoScalingGroups, a)
	}
	return out, nil
}

// SetDesiredCapacity implements awsx.AutoScaling: going to 1 launches an
// instance of the first type at once, and going to 0 terminates them.
func (c *Cloud) SetDesiredCapacity(ctx context.Context, in *autoscaling.SetDesiredCapacityInput, _ ...func(*autoscaling.Options)) (*autoscaling.SetDesiredCapacityOutput, error) {
	name, n := aws.ToString(in.AutoScalingGroupName), aws.ToInt32(in.DesiredCapacity)
	done, err := c.begin(ctx, "SetDesiredCapacity", n)
	g, ok := c.Groups[name]
	switch {
	case err != nil:
	case !ok:
		err = apiError("ValidationError", "no group %s", name)
	case n == 0:
		g.Desired = 0
		if c.ScaleInAfter > 0 && len(g.Instances) > 0 {
			g.scaleIn = c.ScaleInAfter
		} else {
			c.terminate(g)
		}
	default:
		g.Desired, g.scaleIn = n, 0
		live := func() int {
			return len(slices.DeleteFunc(slices.Clone(g.Instances), func(i Instance) bool { return i.State == "Terminating" }))
		}
		for live() < int(n) && len(g.Types) > 0 {
			c.nextID++
			g.Instances = append(g.Instances, Instance{
				ID: fmt.Sprintf("i-%04d", c.nextID), Type: g.Types[0], AZ: c.Region + "a", State: "InService",
				TemplateVersion: g.TemplateVersion, IP: c.PublicIP, Launch: time.Now(),
			})
		}
	}
	hook := c.OnDesired
	done()
	if err != nil {
		return nil, err
	}
	if hook != nil {
		hook(name, int(n))
	}
	return &autoscaling.SetDesiredCapacityOutput{}, nil
}

// terminate ends the group's instances, with an activity for each. With
// TerminatingFor set, they stay listed as Terminating for that many reads.
func (c *Cloud) terminate(g *Group) {
	for n, i := range g.Instances {
		if i.State == "Terminating" {
			continue
		}
		c.Activities = append([]awsx.Activity{{Description: "Terminating EC2 instance: " + i.ID, Status: "Successful", Start: time.Now()}}, c.Activities...)
		g.Instances[n].State = "Terminating"
	}
	if c.TerminatingFor > 0 {
		g.gone = c.TerminatingFor
		return
	}
	g.Instances = nil
}

// UpdateAutoScalingGroup implements awsx.AutoScaling: the instance types.
func (c *Cloud) UpdateAutoScalingGroup(ctx context.Context, in *autoscaling.UpdateAutoScalingGroupInput, _ ...func(*autoscaling.Options)) (*autoscaling.UpdateAutoScalingGroupOutput, error) {
	var types []string
	var allowed, bad bool
	if p := in.MixedInstancesPolicy; p != nil && p.LaunchTemplate != nil {
		for _, o := range p.LaunchTemplate.Overrides {
			switch {
			case o.InstanceRequirements != nil:
				allowed = true
				types = append(types, o.InstanceRequirements.AllowedInstanceTypes...)
			case aws.ToString(o.InstanceType) == "":
				bad = true
			default:
				types = append(types, aws.ToString(o.InstanceType))
			}
		}
	}
	done, err := c.begin(ctx, "UpdateAutoScalingGroup", strings.Join(types, ","))
	defer done()
	if err != nil {
		return nil, err
	}
	g, ok := c.Groups[aws.ToString(in.AutoScalingGroupName)]
	if !ok {
		return nil, apiError("ValidationError", "no group")
	}
	if p := in.MixedInstancesPolicy; p != nil && p.LaunchTemplate != nil {
		// As AWS does.
		if s := p.LaunchTemplate.LaunchTemplateSpecification; s != nil && s.LaunchTemplateId != nil && s.LaunchTemplateName != nil {
			return nil, apiError("ValidationError", "give the launch template's ID or its name, not both")
		}
	}
	if bad { // as AWS does
		return nil, apiError("ValidationError", "Value '' at 'mixedInstancesPolicy.launchTemplate.overrides.1.member.instanceType' failed to satisfy constraint")
	}
	g.Types, g.Allowed = types, allowed
	return &autoscaling.UpdateAutoScalingGroupOutput{}, nil
}

// DescribeScalingActivities implements awsx.AutoScaling.
func (c *Cloud) DescribeScalingActivities(ctx context.Context, _ *autoscaling.DescribeScalingActivitiesInput, _ ...func(*autoscaling.Options)) (*autoscaling.DescribeScalingActivitiesOutput, error) {
	done, err := c.begin(ctx, "DescribeScalingActivities")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &autoscaling.DescribeScalingActivitiesOutput{}
	for _, a := range c.Activities {
		out.Activities = append(out.Activities, asgtypes.Activity{
			Description:   aws.String(a.Description),
			StatusCode:    asgtypes.ScalingActivityStatusCode(a.Status),
			StatusMessage: aws.String(a.Message),
			Cause:         aws.String(a.Cause),
			StartTime:     aws.Time(a.Start),
		})
	}
	return out, nil
}

// --- EC2 ---

// DescribeInstances implements awsx.EC2.
func (c *Cloud) DescribeInstances(ctx context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	done, err := c.begin(ctx, "DescribeInstances")
	defer done()
	if err != nil {
		return nil, err
	}
	var found []ec2types.Instance
	for _, g := range c.Groups {
		for _, i := range g.Instances {
			if slices.Contains(in.InstanceIds, i.ID) || len(in.InstanceIds) == 0 {
				found = append(found, ec2types.Instance{
					InstanceType: ec2types.InstanceType(i.Type),
					CpuOptions:   &ec2types.CpuOptions{CoreCount: aws.Int32(c.VCPUs[i.Type]), ThreadsPerCore: aws.Int32(1)},
					InstanceId:   aws.String(i.ID), PublicIpAddress: aws.String(i.IP), LaunchTime: aws.Time(i.Launch),
				})
			}
		}
	}
	if len(found) == 0 && len(in.InstanceIds) > 0 {
		return nil, apiError("InvalidInstanceID.NotFound", "no instance %v", in.InstanceIds)
	}
	return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: found}}}, nil
}

// DescribeInstanceTypes implements awsx.EC2.
func (c *Cloud) DescribeInstanceTypes(ctx context.Context, in *ec2.DescribeInstanceTypesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypesOutput, error) {
	done, err := c.begin(ctx, "DescribeInstanceTypes")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &ec2.DescribeInstanceTypesOutput{}
	for _, t := range in.InstanceTypes {
		out.InstanceTypes = append(out.InstanceTypes, ec2types.InstanceTypeInfo{
			InstanceType: t, VCpuInfo: &ec2types.VCpuInfo{DefaultVCpus: aws.Int32(c.VCPUs[string(t)])},
		})
	}
	return out, nil
}

// DescribeInstanceTypeOfferings implements awsx.EC2.
func (c *Cloud) DescribeInstanceTypeOfferings(ctx context.Context, in *ec2.DescribeInstanceTypeOfferingsInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstanceTypeOfferingsOutput, error) {
	done, err := c.begin(ctx, "DescribeInstanceTypeOfferings")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &ec2.DescribeInstanceTypeOfferingsOutput{}
	for _, f := range in.Filters {
		for _, t := range f.Values {
			if slices.Contains(c.Offered, t) {
				out.InstanceTypeOfferings = append(out.InstanceTypeOfferings, ec2types.InstanceTypeOffering{InstanceType: ec2types.InstanceType(t)})
			}
		}
	}
	return out, nil
}

// DescribeSpotPriceHistory implements awsx.EC2: the price now in each zone.
func (c *Cloud) DescribeSpotPriceHistory(ctx context.Context, in *ec2.DescribeSpotPriceHistoryInput, _ ...func(*ec2.Options)) (*ec2.DescribeSpotPriceHistoryOutput, error) {
	done, err := c.begin(ctx, "DescribeSpotPriceHistory")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &ec2.DescribeSpotPriceHistoryOutput{}
	zone := aws.ToString(in.AvailabilityZone)
	if c.SpotHistory != nil {
		latest := map[string]ec2types.SpotPrice{}
		for _, h := range c.SpotHistory {
			if !slices.Contains(in.InstanceTypes, h.InstanceType) || (zone != "" && aws.ToString(h.AvailabilityZone) != zone) ||
				(in.EndTime != nil && h.Timestamp.After(*in.EndTime)) {
				continue
			}
			key := string(h.InstanceType) + "/" + aws.ToString(h.AvailabilityZone)
			if l, ok := latest[key]; !ok || h.Timestamp.After(*l.Timestamp) {
				latest[key] = h
			}
		}
		for _, key := range slices.Sorted(maps.Keys(latest)) {
			out.SpotPriceHistory = append(out.SpotPriceHistory, latest[key])
		}
		return out, nil
	}
	for _, t := range in.InstanceTypes {
		for _, az := range slices.Sorted(maps.Keys(c.SpotPrices[string(t)])) {
			if zone != "" && az != zone {
				continue
			}
			out.SpotPriceHistory = append(out.SpotPriceHistory, ec2types.SpotPrice{
				InstanceType: t, AvailabilityZone: aws.String(az), SpotPrice: aws.String(c.SpotPrices[string(t)][az]),
			})
		}
	}
	return out, nil
}

// GetProducts implements awsx.Pricing: every document of the service. The
// caller picks the product it wants, as with the real API's loose filters.
// GetSpotPlacementScores implements awsx.EC2: the fake's scores for the
// requested types, one entry per type's AZ.
func (c *Cloud) GetSpotPlacementScores(ctx context.Context, in *ec2.GetSpotPlacementScoresInput, _ ...func(*ec2.Options)) (*ec2.GetSpotPlacementScoresOutput, error) {
	done, err := c.begin(ctx, "GetSpotPlacementScores")
	defer done()
	if err != nil {
		return nil, err
	}
	var out ec2.GetSpotPlacementScoresOutput
	for _, region := range in.RegionNames {
		scores := c.RegionScores[region]
		if region == c.Region {
			scores = c.SpotPlacementScores
		}
		for _, t := range in.InstanceTypes {
			score, ok := scores[t]
			if !ok {
				continue
			}
			out.SpotPlacementScores = append(out.SpotPlacementScores, ec2types.SpotPlacementScore{
				AvailabilityZoneId: aws.String(region + "a"), Region: aws.String(region), Score: aws.Int32(score),
			})
		}
	}
	return &out, nil
}

func (c *Cloud) GetProducts(ctx context.Context, in *pricing.GetProductsInput, _ ...func(*pricing.Options)) (*pricing.GetProductsOutput, error) {
	done, err := c.begin(ctx, "GetProducts", aws.ToString(in.ServiceCode))
	defer done()
	if err != nil {
		return nil, err
	}
	return &pricing.GetProductsOutput{PriceList: slices.Clone(c.PriceList[aws.ToString(in.ServiceCode)])}, nil
}

// DescribeSecurityGroups implements awsx.EC2, filtering by group name.
func (c *Cloud) DescribeSecurityGroups(ctx context.Context, in *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	done, err := c.begin(ctx, "DescribeSecurityGroups")
	defer done()
	if err != nil {
		return nil, err
	}
	out := &ec2.DescribeSecurityGroupsOutput{}
	for _, f := range in.Filters {
		if aws.ToString(f.Name) != "group-name" {
			continue
		}
		for _, name := range f.Values {
			if id, ok := c.SecurityGroups[name]; ok {
				out.SecurityGroups = append(out.SecurityGroups, ec2types.SecurityGroup{GroupId: aws.String(id), GroupName: aws.String(name)})
			}
		}
	}
	return out, nil
}

// DescribeSecurityGroupRules implements awsx.EC2.
func (c *Cloud) DescribeSecurityGroupRules(ctx context.Context, _ *ec2.DescribeSecurityGroupRulesInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupRulesOutput, error) {
	done, err := c.begin(ctx, "DescribeSecurityGroupRules")
	defer done()
	if err != nil {
		return nil, err
	}
	// The egress rule terraform makes is there too.
	out := &ec2.DescribeSecurityGroupRulesOutput{SecurityGroupRules: []ec2types.SecurityGroupRule{{
		SecurityGroupRuleId: aws.String("sgr-egress"), IsEgress: aws.Bool(true), CidrIpv4: aws.String("0.0.0.0/0"),
		FromPort: aws.Int32(443), ToPort: aws.Int32(443),
	}}}
	for _, r := range c.Rules {
		out.SecurityGroupRules = append(out.SecurityGroupRules, ec2types.SecurityGroupRule{
			SecurityGroupRuleId: aws.String(r.ID), IsEgress: aws.Bool(false), CidrIpv4: aws.String(r.CIDR),
			FromPort: aws.Int32(r.Port), ToPort: aws.Int32(r.Port),
		})
	}
	return out, nil
}

// AuthorizeSecurityGroupIngress implements awsx.EC2.
func (c *Cloud) AuthorizeSecurityGroupIngress(ctx context.Context, in *ec2.AuthorizeSecurityGroupIngressInput, _ ...func(*ec2.Options)) (*ec2.AuthorizeSecurityGroupIngressOutput, error) {
	var cidr string
	var port int32
	for _, p := range in.IpPermissions {
		port = aws.ToInt32(p.FromPort)
		for _, r := range p.IpRanges {
			cidr = aws.ToString(r.CidrIp)
		}
	}
	done, err := c.begin(ctx, "AuthorizeSecurityGroupIngress", cidr)
	defer done()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(c.Rules, func(r Rule) bool { return r.CIDR == cidr && r.Port == port }) {
		return nil, apiError("InvalidPermission.Duplicate", "the rule exists")
	}
	tags := map[string]string{}
	for _, spec := range in.TagSpecifications {
		for _, t := range spec.Tags {
			tags[aws.ToString(t.Key)] = aws.ToString(t.Value)
		}
	}
	c.nextID++
	c.Rules = append(c.Rules, Rule{ID: fmt.Sprintf("sgr-%04d", c.nextID), CIDR: cidr, Port: port, Tags: tags})
	return &ec2.AuthorizeSecurityGroupIngressOutput{}, nil
}

// RevokeSecurityGroupIngress implements awsx.EC2.
func (c *Cloud) RevokeSecurityGroupIngress(ctx context.Context, in *ec2.RevokeSecurityGroupIngressInput, _ ...func(*ec2.Options)) (*ec2.RevokeSecurityGroupIngressOutput, error) {
	done, err := c.begin(ctx, "RevokeSecurityGroupIngress", len(in.SecurityGroupRuleIds))
	defer done()
	if err != nil {
		return nil, err
	}
	c.Rules = slices.DeleteFunc(c.Rules, func(r Rule) bool { return slices.Contains(in.SecurityGroupRuleIds, r.ID) })
	return &ec2.RevokeSecurityGroupIngressOutput{}, nil
}

// --- Parameter Store ---

// GetParameter implements awsx.SSM. A SecureString comes back only decrypted
// when asked for.
func (c *Cloud) GetParameter(ctx context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	name := aws.ToString(in.Name)
	done, err := c.begin(ctx, "GetParameter", name)
	defer done()
	if err != nil {
		return nil, err
	}
	v, ok := c.Params[name]
	if !ok {
		return nil, apiError("ParameterNotFound", "no parameter %s", name)
	}
	if c.ParamTypes[name] == string(ssmtypes.ParameterTypeSecureString) && !aws.ToBool(in.WithDecryption) {
		v = "encrypted"
	}
	return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Name: in.Name, Value: aws.String(v)}}, nil
}

// PutParameter implements awsx.SSM.
func (c *Cloud) PutParameter(ctx context.Context, in *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	name := aws.ToString(in.Name)
	done, err := c.begin(ctx, "PutParameter", name) // never the value
	defer done()
	if err != nil {
		return nil, err
	}
	if aws.ToBool(in.Overwrite) && len(in.Tags) > 0 { // as AWS: tags only on a new parameter
		return nil, apiError("ValidationException", "Invalid request: tags and overwrite can't be used together")
	}
	if _, ok := c.Params[name]; ok && !aws.ToBool(in.Overwrite) {
		return nil, apiError("ParameterAlreadyExists", "%s exists", name)
	}
	_, existed := c.Params[name]
	c.Params[name], c.ParamTypes[name] = aws.ToString(in.Value), string(in.Type)
	if existed && aws.ToBool(in.Overwrite) {
		return &ssm.PutParameterOutput{}, nil // the tags stay
	}
	tags := map[string]string{}
	for _, t := range in.Tags {
		tags[aws.ToString(t.Key)] = aws.ToString(t.Value)
	}
	c.ParamTags[name] = tags
	return &ssm.PutParameterOutput{}, nil
}

// DeleteParameter implements awsx.SSM.
func (c *Cloud) DeleteParameter(ctx context.Context, in *ssm.DeleteParameterInput, _ ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
	name := aws.ToString(in.Name)
	done, err := c.begin(ctx, "DeleteParameter", name)
	defer done()
	if err != nil {
		return nil, err
	}
	if _, ok := c.Params[name]; !ok {
		return nil, apiError("ParameterNotFound", "no parameter %s", name)
	}
	delete(c.Params, name)
	return &ssm.DeleteParameterOutput{}, nil
}

// --- S3 ---

// bucket returns the named bucket. The lock is held.
func (c *Cloud) bucket(name, owner *string) (map[string]Object, error) {
	if o := aws.ToString(owner); o != Account {
		return nil, apiError("AccessDenied", "expected bucket owner %q", o)
	}
	b, ok := c.Buckets[aws.ToString(name)]
	if !ok {
		return nil, apiError("NotFound", "no bucket %s", aws.ToString(name))
	}
	return b, nil
}

// HeadBucket implements awsx.S3.
func (c *Cloud) HeadBucket(ctx context.Context, in *s3.HeadBucketInput, _ ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	done, err := c.begin(ctx, "HeadBucket")
	defer done()
	if err != nil {
		return nil, err
	}
	if _, err := c.bucket(in.Bucket, in.ExpectedBucketOwner); err != nil {
		return nil, err
	}
	return &s3.HeadBucketOutput{}, nil
}

// HeadObject implements awsx.S3.
func (c *Cloud) HeadObject(ctx context.Context, in *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	key := aws.ToString(in.Key)
	done, err := c.begin(ctx, "HeadObject", key)
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	o, ok := b[key]
	if !ok {
		return nil, apiError("NotFound", "no object %s", key)
	}
	return &s3.HeadObjectOutput{Metadata: o.Metadata}, nil
}

// GetObject implements awsx.S3.
func (c *Cloud) GetObject(ctx context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	key := aws.ToString(in.Key)
	done, err := c.begin(ctx, "GetObject", key)
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	o, ok := b[key]
	if !ok {
		return nil, apiError("NoSuchKey", "no object %s", key)
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(o.Data)), Metadata: o.Metadata}, nil
}

// PutObject implements awsx.S3.
func (c *Cloud) PutObject(ctx context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	key := aws.ToString(in.Key)
	data, readErr := io.ReadAll(in.Body)
	done, err := c.begin(ctx, "PutObject", key)
	defer done()
	if err == nil {
		err = readErr
	}
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	b[key] = Object{Data: data, Metadata: in.Metadata, Tagging: aws.ToString(in.Tagging)}
	return &s3.PutObjectOutput{}, nil
}

// ListObjectVersions implements awsx.S3, two objects a page.
func (c *Cloud) ListObjectVersions(ctx context.Context, in *s3.ListObjectVersionsInput, _ ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	done, err := c.begin(ctx, "ListObjectVersions")
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	out := &s3.ListObjectVersionsOutput{}
	for _, key := range slices.Sorted(maps.Keys(b)) {
		if len(out.Versions) == 2 {
			break
		}
		out.Versions = append(out.Versions, s3types.ObjectVersion{Key: aws.String(key), VersionId: aws.String("null")})
	}
	return out, nil
}

// DeleteObjects implements awsx.S3.
func (c *Cloud) DeleteObjects(ctx context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	done, err := c.begin(ctx, "DeleteObjects", len(in.Delete.Objects))
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	for _, o := range in.Delete.Objects {
		delete(b, aws.ToString(o.Key))
	}
	return &s3.DeleteObjectsOutput{}, nil
}

// ListMultipartUploads implements awsx.S3: there are none.
func (c *Cloud) ListMultipartUploads(ctx context.Context, _ *s3.ListMultipartUploadsInput, _ ...func(*s3.Options)) (*s3.ListMultipartUploadsOutput, error) {
	done, err := c.begin(ctx, "ListMultipartUploads")
	defer done()
	return &s3.ListMultipartUploadsOutput{}, err
}

// AbortMultipartUpload implements awsx.S3.
func (c *Cloud) AbortMultipartUpload(ctx context.Context, _ *s3.AbortMultipartUploadInput, _ ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error) {
	done, err := c.begin(ctx, "AbortMultipartUpload")
	defer done()
	return &s3.AbortMultipartUploadOutput{}, err
}

// DeleteBucket implements awsx.S3.
func (c *Cloud) DeleteBucket(ctx context.Context, in *s3.DeleteBucketInput, _ ...func(*s3.Options)) (*s3.DeleteBucketOutput, error) {
	done, err := c.begin(ctx, "DeleteBucket")
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		return nil, apiError("BucketNotEmpty", "the bucket has objects")
	}
	delete(c.Buckets, aws.ToString(in.Bucket))
	delete(c.BucketSettings, aws.ToString(in.Bucket))
	return &s3.DeleteBucketOutput{}, nil
}

// ListObjectsV2 implements awsx.S3, two objects a page.
func (c *Cloud) ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	done, err := c.begin(ctx, "ListObjectsV2")
	defer done()
	if err != nil {
		return nil, err
	}
	b, err := c.bucket(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	keys := slices.Sorted(maps.Keys(b))
	if after := aws.ToString(in.ContinuationToken); after != "" {
		keys = slices.DeleteFunc(keys, func(k string) bool { return k <= after })
	}
	out := &s3.ListObjectsV2Output{}
	for _, k := range keys {
		if len(out.Contents) == 2 {
			out.IsTruncated = aws.Bool(true)
			out.NextContinuationToken = aws.String(aws.ToString(out.Contents[1].Key))
			break
		}
		out.Contents = append(out.Contents, s3types.Object{Key: aws.String(k)})
	}
	return out, nil
}

// settings returns the settings of a bucket made through CreateBucket.
func (c *Cloud) settings(name, owner *string) (*BucketSettings, error) {
	if _, err := c.bucket(name, owner); err != nil {
		return nil, err
	}
	st, ok := c.BucketSettings[aws.ToString(name)]
	if !ok {
		st = &BucketSettings{}
		c.BucketSettings[aws.ToString(name)] = st
	}
	return st, nil
}

// CreateBucket implements awsx.S3.
func (c *Cloud) CreateBucket(ctx context.Context, in *s3.CreateBucketInput, _ ...func(*s3.Options)) (*s3.CreateBucketOutput, error) {
	name := aws.ToString(in.Bucket)
	done, err := c.begin(ctx, "CreateBucket", name)
	defer done()
	if err != nil {
		return nil, err
	}
	if _, ok := c.Buckets[name]; ok {
		return nil, apiError("BucketAlreadyOwnedByYou", "you already own %s", name)
	}
	region := c.Region
	if in.CreateBucketConfiguration != nil {
		region = string(in.CreateBucketConfiguration.LocationConstraint)
	}
	c.Buckets[name] = map[string]Object{}
	c.BucketSettings[name] = &BucketSettings{Region: region}
	return &s3.CreateBucketOutput{}, nil
}

// PutBucketVersioning implements awsx.S3.
func (c *Cloud) PutBucketVersioning(ctx context.Context, in *s3.PutBucketVersioningInput, _ ...func(*s3.Options)) (*s3.PutBucketVersioningOutput, error) {
	done, err := c.begin(ctx, "PutBucketVersioning")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	st.Versioning = in.VersioningConfiguration.Status == s3types.BucketVersioningStatusEnabled
	return &s3.PutBucketVersioningOutput{}, nil
}

// PutBucketEncryption implements awsx.S3.
func (c *Cloud) PutBucketEncryption(ctx context.Context, in *s3.PutBucketEncryptionInput, _ ...func(*s3.Options)) (*s3.PutBucketEncryptionOutput, error) {
	done, err := c.begin(ctx, "PutBucketEncryption")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	st.Encrypted = len(in.ServerSideEncryptionConfiguration.Rules) > 0
	return &s3.PutBucketEncryptionOutput{}, nil
}

// PutPublicAccessBlock implements awsx.S3.
func (c *Cloud) PutPublicAccessBlock(ctx context.Context, in *s3.PutPublicAccessBlockInput, _ ...func(*s3.Options)) (*s3.PutPublicAccessBlockOutput, error) {
	done, err := c.begin(ctx, "PutPublicAccessBlock")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	p := in.PublicAccessBlockConfiguration
	st.PublicBlocked = aws.ToBool(p.BlockPublicAcls) && aws.ToBool(p.IgnorePublicAcls) && aws.ToBool(p.BlockPublicPolicy) && aws.ToBool(p.RestrictPublicBuckets)
	return &s3.PutPublicAccessBlockOutput{}, nil
}

// PutBucketPolicy implements awsx.S3.
func (c *Cloud) PutBucketPolicy(ctx context.Context, in *s3.PutBucketPolicyInput, _ ...func(*s3.Options)) (*s3.PutBucketPolicyOutput, error) {
	done, err := c.begin(ctx, "PutBucketPolicy")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	st.Policy = aws.ToString(in.Policy)
	return &s3.PutBucketPolicyOutput{}, nil
}

// PutBucketTagging implements awsx.S3.
func (c *Cloud) PutBucketTagging(ctx context.Context, in *s3.PutBucketTaggingInput, _ ...func(*s3.Options)) (*s3.PutBucketTaggingOutput, error) {
	done, err := c.begin(ctx, "PutBucketTagging")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	st.Tags = map[string]string{}
	for _, t := range in.Tagging.TagSet {
		st.Tags[aws.ToString(t.Key)] = aws.ToString(t.Value)
	}
	return &s3.PutBucketTaggingOutput{}, nil
}

// GetBucketTagging implements awsx.S3.
func (c *Cloud) GetBucketTagging(ctx context.Context, in *s3.GetBucketTaggingInput, _ ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error) {
	done, err := c.begin(ctx, "GetBucketTagging")
	defer done()
	if err != nil {
		return nil, err
	}
	st, err := c.settings(in.Bucket, in.ExpectedBucketOwner)
	if err != nil {
		return nil, err
	}
	if len(st.Tags) == 0 {
		return nil, apiError("NoSuchTagSet", "the TagSet does not exist")
	}
	out := &s3.GetBucketTaggingOutput{}
	for _, k := range slices.Sorted(maps.Keys(st.Tags)) {
		out.TagSet = append(out.TagSet, s3types.Tag{Key: aws.String(k), Value: aws.String(st.Tags[k])})
	}
	return out, nil
}

// --- Service Quotas and CloudWatch Logs ---

// GetServiceQuota implements awsx.Quotas.
func (c *Cloud) GetServiceQuota(ctx context.Context, in *servicequotas.GetServiceQuotaInput, _ ...func(*servicequotas.Options)) (*servicequotas.GetServiceQuotaOutput, error) {
	code := aws.ToString(in.QuotaCode)
	done, err := c.begin(ctx, "GetServiceQuota", code)
	defer done()
	if err != nil {
		return nil, err
	}
	v, ok := c.Quotas[code]
	if !ok {
		return nil, apiError("NoSuchResourceException", "no quota %s", code)
	}
	return &servicequotas.GetServiceQuotaOutput{Quota: &quotatypes.ServiceQuota{Value: aws.Float64(v)}}, nil
}

// GetAWSDefaultServiceQuota implements awsx.Quotas: AWS's default is 0 here.
func (c *Cloud) GetAWSDefaultServiceQuota(ctx context.Context, _ *servicequotas.GetAWSDefaultServiceQuotaInput, _ ...func(*servicequotas.Options)) (*servicequotas.GetAWSDefaultServiceQuotaOutput, error) {
	done, err := c.begin(ctx, "GetAWSDefaultServiceQuota")
	defer done()
	if err != nil {
		return nil, err
	}
	return &servicequotas.GetAWSDefaultServiceQuotaOutput{Quota: &quotatypes.ServiceQuota{Value: aws.Float64(0)}}, nil
}

// ListRequestedServiceQuotaChangeHistoryByQuota implements awsx.Quotas.
func (c *Cloud) ListRequestedServiceQuotaChangeHistoryByQuota(ctx context.Context, in *servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaInput, _ ...func(*servicequotas.Options)) (*servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaOutput, error) {
	code := aws.ToString(in.QuotaCode)
	done, err := c.begin(ctx, "ListRequestedServiceQuotaChangeHistoryByQuota", code)
	defer done()
	if err != nil {
		return nil, err
	}
	return &servicequotas.ListRequestedServiceQuotaChangeHistoryByQuotaOutput{RequestedQuotas: slices.Clone(c.QuotaRequests[code])}, nil
}

// Converse implements awsx.Bedrock: it answers one token, "ok", or fails with
// Errors["Converse"].
func (c *Cloud) Converse(ctx context.Context, in *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	done, err := c.begin(ctx, "Converse", aws.ToString(in.ModelId))
	defer done()
	if err != nil {
		return nil, err
	}
	if in.InferenceConfig != nil && in.InferenceConfig.MaxTokens != nil && *in.InferenceConfig.MaxTokens < c.BedrockMinTokens {
		return nil, apiError("ValidationException", "The model returned the following errors: The provided request is not valid")
	}
	c.BedrockAnswers++
	return &bedrockruntime.ConverseOutput{
		StopReason: bedrocktypes.StopReasonMaxTokens,
		Output: &bedrocktypes.ConverseOutputMemberMessage{Value: bedrocktypes.Message{
			Role: bedrocktypes.ConversationRoleAssistant, Content: []bedrocktypes.ContentBlock{&bedrocktypes.ContentBlockMemberText{Value: "ok"}},
		}},
		Usage: &bedrocktypes.TokenUsage{InputTokens: aws.Int32(1), OutputTokens: aws.Int32(1), TotalTokens: aws.Int32(2)},
	}, nil
}

// ConverseStream implements awsx.Bedrock: it fails with
// Errors["ConverseStream"], or as not supported here.
func (c *Cloud) ConverseStream(ctx context.Context, in *bedrockruntime.ConverseStreamInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error) {
	done, err := c.begin(ctx, "ConverseStream", aws.ToString(in.ModelId))
	defer done()
	if err != nil {
		return nil, err
	}
	return nil, apiError("ValidationException", "the fake doesn't stream")
}

// GetInferenceProfile implements awsx.BedrockControl.
func (c *Cloud) GetInferenceProfile(ctx context.Context, in *bedrock.GetInferenceProfileInput, _ ...func(*bedrock.Options)) (*bedrock.GetInferenceProfileOutput, error) {
	id := aws.ToString(in.InferenceProfileIdentifier)
	done, err := c.begin(ctx, "GetInferenceProfile", id)
	defer done()
	if err != nil {
		return nil, err
	}
	regions, ok := c.ProfileRegions[id]
	if !ok {
		prefix, model, _ := strings.Cut(id, ".")
		regions = map[string][]string{
			"ca":     {"ca-central-1", "ca-west-1"},
			"us":     {"ca-central-1", "us-east-1", "us-east-2", "us-west-2"},
			"global": {"", "ca-central-1"}, // as Bedrock lists it: any Region, and the source
		}[prefix]
		if regions == nil {
			return nil, apiError("ResourceNotFoundException", "no inference profile %s", id)
		}
		id = model
	}
	out := &bedrock.GetInferenceProfileOutput{InferenceProfileId: in.InferenceProfileIdentifier}
	for _, r := range regions {
		out.Models = append(out.Models, controltypes.InferenceProfileModel{ModelArn: aws.String("arn:aws:bedrock:" + r + "::foundation-model/" + id)})
	}
	return out, nil
}

// GetAccountDataRetention implements awsx.BedrockControl.
func (c *Cloud) GetAccountDataRetention(ctx context.Context, _ *bedrock.GetAccountDataRetentionInput, _ ...func(*bedrock.Options)) (*bedrock.GetAccountDataRetentionOutput, error) {
	done, err := c.begin(ctx, "GetAccountDataRetention")
	defer done()
	if err != nil {
		return nil, err
	}
	return &bedrock.GetAccountDataRetentionOutput{Mode: controltypes.DataRetentionMode(c.Retention)}, nil
}

// FilterLogEvents implements awsx.Logs.
func (c *Cloud) FilterLogEvents(ctx context.Context, in *cloudwatchlogs.FilterLogEventsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.FilterLogEventsOutput, error) {
	done, err := c.begin(ctx, "FilterLogEvents", aws.ToString(in.LogGroupName))
	defer done()
	if err != nil {
		return nil, err
	}
	out := &cloudwatchlogs.FilterLogEventsOutput{}
	for _, e := range c.Events {
		if aws.ToInt64(e.Timestamp) >= aws.ToInt64(in.StartTime) {
			out.Events = append(out.Events, e)
		}
	}
	return out, nil
}

// --- DynamoDB ---

// teamTable returns the named table's items by partition key, making it. The
// lock is held.
func (c *Cloud) teamTable(name string) map[string]map[string]dynamodbtypes.AttributeValue {
	t, ok := c.Tables[name]
	if !ok {
		t = map[string]map[string]dynamodbtypes.AttributeValue{}
		c.Tables[name] = t
	}
	return t
}

// ddPart extracts the "pk" of an item or key map.
func ddPart(m map[string]dynamodbtypes.AttributeValue) string {
	if v, ok := m["pk"]; ok {
		if s, ok := v.(*dynamodbtypes.AttributeValueMemberS); ok {
			return s.Value
		}
	}
	return ""
}

func ddCopy(m map[string]dynamodbtypes.AttributeValue) map[string]dynamodbtypes.AttributeValue {
	out := make(map[string]dynamodbtypes.AttributeValue, len(m))
	maps.Copy(out, m)
	return out
}

// ddCondition reports whether a condition holds for an item (nil when there is
// none). It understands the attribute_exists / attribute_not_exists the team
// store uses, with #name aliases resolved.
func ddCondition(expr string, names map[string]string, item map[string]dynamodbtypes.AttributeValue) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true
	}
	resolve := func(s string) string {
		s = strings.TrimSpace(s)
		if real, ok := names[s]; ok {
			return real
		}
		return s
	}
	if rest, ok := strings.CutPrefix(expr, "attribute_not_exists("); ok {
		attr := resolve(strings.TrimSuffix(rest, ")"))
		_, exists := item[attr]
		return !exists
	}
	if rest, ok := strings.CutPrefix(expr, "attribute_exists("); ok {
		attr := resolve(strings.TrimSuffix(rest, ")"))
		_, exists := item[attr]
		return exists
	}
	return true // anything else: let it through
}

// PutItem implements awsx.DynamoDB.
func (c *Cloud) PutItem(ctx context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	table := aws.ToString(in.TableName)
	done, err := c.begin(ctx, "PutItem", table, ddPart(in.Item))
	defer done()
	if err != nil {
		return nil, err
	}
	t := c.teamTable(table)
	pk := ddPart(in.Item)
	if !ddCondition(aws.ToString(in.ConditionExpression), in.ExpressionAttributeNames, t[pk]) {
		return nil, &dynamodbtypes.ConditionalCheckFailedException{Message: aws.String("conditional request failed")}
	}
	t[pk] = ddCopy(in.Item)
	return &dynamodb.PutItemOutput{}, nil
}

// GetItem implements awsx.DynamoDB.
func (c *Cloud) GetItem(ctx context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	table := aws.ToString(in.TableName)
	pk := ddPart(in.Key)
	done, err := c.begin(ctx, "GetItem", table, pk)
	defer done()
	if err != nil {
		return nil, err
	}
	item, ok := c.teamTable(table)[pk]
	if !ok {
		return &dynamodb.GetItemOutput{}, nil
	}
	return &dynamodb.GetItemOutput{Item: ddCopy(item)}, nil
}

// DeleteItem implements awsx.DynamoDB.
func (c *Cloud) DeleteItem(ctx context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	table := aws.ToString(in.TableName)
	pk := ddPart(in.Key)
	done, err := c.begin(ctx, "DeleteItem", table, pk)
	defer done()
	if err != nil {
		return nil, err
	}
	delete(c.teamTable(table), pk)
	return &dynamodb.DeleteItemOutput{}, nil
}

// Scan implements awsx.DynamoDB for the begins_with(pk, :prefix) filter the
// team store uses. It answers one item a page, as DynamoDB may answer any
// number, so a caller that reads only the first page is caught.
func (c *Cloud) Scan(ctx context.Context, in *dynamodb.ScanInput, _ ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	table := aws.ToString(in.TableName)
	done, err := c.begin(ctx, "Scan", table)
	defer done()
	if err != nil {
		return nil, err
	}
	if f := aws.ToString(in.FilterExpression); f != "begins_with(pk, :prefix)" {
		return nil, fmt.Errorf("awsfake: filter %q isn't faked", f)
	}
	prefix, _ := in.ExpressionAttributeValues[":prefix"].(*dynamodbtypes.AttributeValueMemberS)
	t := c.teamTable(table)
	keys := slices.Sorted(maps.Keys(t))
	from := ddPart(in.ExclusiveStartKey)
	i := slices.IndexFunc(keys, func(k string) bool { return k > from })
	if i < 0 {
		return &dynamodb.ScanOutput{}, nil
	}
	out := &dynamodb.ScanOutput{}
	if strings.HasPrefix(keys[i], prefix.Value) {
		out.Items = append(out.Items, ddCopy(t[keys[i]]))
	}
	if i < len(keys)-1 {
		out.LastEvaluatedKey = map[string]dynamodbtypes.AttributeValue{"pk": t[keys[i]]["pk"]}
	}
	return out, nil
}

// ddReserved are the DynamoDB reserved words the team table's attributes could
// use: an expression must name them through an alias.
var ddReserved = []string{"context", "day", "state", "user", "name"}

// ddCheckNames refuses an expression that names a reserved word, as DynamoDB
// does.
func ddCheckNames(expr string) error {
	words := strings.FieldsFunc(expr, func(r rune) bool { return strings.ContainsRune(" ,=()", r) })
	for _, w := range words {
		if slices.Contains(ddReserved, strings.ToLower(w)) {
			return fmt.Errorf("ValidationException: Invalid UpdateExpression: Attribute name is a reserved keyword; reserved keyword: %s", w)
		}
	}
	return nil
}

// UpdateItem implements awsx.DynamoDB for the SET and ADD clauses the team
// store uses.
func (c *Cloud) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	table := aws.ToString(in.TableName)
	pk := ddPart(in.Key)
	done, err := c.begin(ctx, "UpdateItem", table, pk)
	defer done()
	if err != nil {
		return nil, err
	}
	if err := ddCheckNames(aws.ToString(in.UpdateExpression)); err != nil {
		return nil, err
	}
	t := c.teamTable(table)
	item, ok := t[pk]
	if !ddCondition(aws.ToString(in.ConditionExpression), in.ExpressionAttributeNames, item) {
		return nil, &dynamodbtypes.ConditionalCheckFailedException{Message: aws.String("conditional request failed")}
	}
	if !ok {
		item = map[string]dynamodbtypes.AttributeValue{"pk": in.Key["pk"]}
	}
	names := in.ExpressionAttributeNames
	values := in.ExpressionAttributeValues
	resolveName := func(s string) string {
		if real, ok := names[strings.TrimSpace(s)]; ok {
			return real
		}
		return strings.TrimSpace(s)
	}
	value := func(placeholder string) dynamodbtypes.AttributeValue {
		return values[strings.TrimSpace(placeholder)]
	}
	setClause, addClause, hasAdd := strings.Cut(aws.ToString(in.UpdateExpression), " ADD ")
	setClause = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(setClause), "SET"))
	for _, assign := range strings.Split(setClause, ",") {
		name, ph, ok := strings.Cut(assign, "=")
		if !ok {
			continue
		}
		item[resolveName(name)] = value(ph)
	}
	if hasAdd {
		addClause = strings.TrimSpace(addClause)
		if addClause = strings.TrimPrefix(addClause, "ADD"); true {
			for _, pair := range strings.Split(strings.TrimSpace(addClause), ",") {
				name, ph, ok := strings.Cut(strings.TrimSpace(pair), " ")
				if !ok {
					continue
				}
				attr := resolveName(name)
				var current int64
				if existing, ok := item[attr]; ok {
					if n, ok := existing.(*dynamodbtypes.AttributeValueMemberN); ok {
						current = ddNumber(n.Value)
					}
				}
				var delta int64
				if v, ok := value(ph).(*dynamodbtypes.AttributeValueMemberN); ok {
					delta = ddNumber(v.Value)
				}
				item[attr] = &dynamodbtypes.AttributeValueMemberN{Value: fmt.Sprint(current + delta)}
			}
		}
	}
	t[pk] = item
	return &dynamodb.UpdateItemOutput{}, nil
}

// ddNumber parses a DynamoDB number attribute, 0 when it is not a number.
func ddNumber(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
