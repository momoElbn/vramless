package awsx

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// SpotRoom is how much of the region's GPU Spot quota is taken. Every stack of
// the account shares it.
type SpotRoom struct {
	Quota, Used int32 // vCPUs
}

// Fits reports whether another instance of that many vCPUs can start.
func (r SpotRoom) Fits(vcpus int32) bool { return r.Used+vcpus <= r.Quota }

// GPUSpotRoom reads the quota for G and VT Spot instances and what runs now.
func GPUSpotRoom(ctx context.Context, c *Clients) (SpotRoom, error) {
	quota, err := quotaValue(ctx, c.Quotas, gpuSpotQuota)
	if err != nil {
		return SpotRoom{}, fmt.Errorf("read the Spot quota: %w", err)
	}
	room := SpotRoom{Quota: int32(quota)}
	in := &ec2.DescribeInstancesInput{Filters: []ec2types.Filter{
		{Name: aws.String("instance-state-name"), Values: []string{"pending", "running", "shutting-down"}},
		{Name: aws.String("instance-lifecycle"), Values: []string{"spot"}},
	}}
	for {
		out, err := c.EC2.DescribeInstances(ctx, in)
		if err != nil {
			return SpotRoom{}, fmt.Errorf("read the running Spot instances: %w", err)
		}
		for _, r := range out.Reservations {
			for _, i := range r.Instances {
				t := string(i.InstanceType)
				if i.CpuOptions != nil && (strings.HasPrefix(t, "g") || strings.HasPrefix(t, "vt")) {
					room.Used += aws.ToInt32(i.CpuOptions.CoreCount) * aws.ToInt32(i.CpuOptions.ThreadsPerCore)
				}
			}
		}
		if out.NextToken == nil {
			return room, nil
		}
		in.NextToken = out.NextToken
	}
}

// SmallestVCPUs is the vCPU count of the smallest of the types.
func SmallestVCPUs(ctx context.Context, c EC2, types []string) (int32, error) {
	in := &ec2.DescribeInstanceTypesInput{}
	for _, t := range types {
		in.InstanceTypes = append(in.InstanceTypes, ec2types.InstanceType(t))
	}
	out, err := c.DescribeInstanceTypes(ctx, in)
	if err != nil {
		return 0, err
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
		return 0, fmt.Errorf("EC2 gave no vCPU count for %s", strings.Join(types, ", "))
	}
	return need, nil
}

// GPUSpotQuota is the account's quota for G and VT Spot instances in the
// clients' Region, in vCPUs, and how many it asked AWS for in a request that is
// still open (0 without one).
func GPUSpotQuota(ctx context.Context, c *Clients) (vcpus, asked int32, err error) {
	v, err := quotaValue(ctx, c.Quotas, gpuSpotQuota)
	if err != nil {
		return 0, 0, fmt.Errorf("read the Spot quota: %w", err)
	}
	if open, ok := openRequest(ctx, c.Quotas, gpuSpotQuota); ok {
		asked = int32(aws.ToFloat64(open.DesiredValue))
	}
	return int32(v), asked, nil
}

// GPUSpotQuotaURL is the console page to raise it on.
func GPUSpotQuotaURL(region string) string { return quotaURL(region, gpuSpotQuota) }
