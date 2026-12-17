package awsx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

// Group is the stack's Auto Scaling group.
type Group struct {
	Name    string
	Desired int
	// TemplateVersion is the launch template version new instances get.
	TemplateVersion string
	// InstanceTypes are the overrides the group chooses from.
	InstanceTypes []string
	Instances     []Instance

	policy *asgtypes.MixedInstancesPolicy
}

// Instance is one instance of the group.
type Instance struct {
	ID   string
	Type string
	AZ   string
	// State is the group's lifecycle state, such as Pending or InService.
	State string
	// TemplateVersion is the launch template version it was made from.
	TemplateVersion string
}

// Live reports whether the instance is starting or serving, not on its way
// out.
func (i Instance) Live() bool {
	return strings.HasPrefix(i.State, "Pending") || i.State == string(asgtypes.LifecycleStateInService)
}

// Live returns the instances that are starting or serving.
func (g Group) Live() []Instance {
	var out []Instance
	for _, i := range g.Instances {
		if i.Live() {
			out = append(out, i)
		}
	}
	return out
}

// DescribeGroup returns the stack's group, or an error wrapping ErrNotFound.
func DescribeGroup(ctx context.Context, c AutoScaling, name string) (Group, error) {
	out, err := c.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{AutoScalingGroupNames: []string{name}})
	if err != nil {
		return Group{}, fmt.Errorf("read the group %s: %w", name, err)
	}
	if len(out.AutoScalingGroups) == 0 {
		return Group{}, fmt.Errorf("the group %s: %w", name, ErrNotFound)
	}
	a := out.AutoScalingGroups[0]
	g := Group{Name: name, Desired: int(aws.ToInt32(a.DesiredCapacity)), policy: a.MixedInstancesPolicy}
	if p := a.MixedInstancesPolicy; p != nil && p.LaunchTemplate != nil {
		if s := p.LaunchTemplate.LaunchTemplateSpecification; s != nil {
			g.TemplateVersion = aws.ToString(s.Version)
		}
		for _, o := range p.LaunchTemplate.Overrides {
			// An override names a type, or allows several (attribute-based
			// selection, for types not offered in the same zones).
			if t := aws.ToString(o.InstanceType); t != "" {
				g.InstanceTypes = append(g.InstanceTypes, t)
			}
			if r := o.InstanceRequirements; r != nil {
				g.InstanceTypes = append(g.InstanceTypes, r.AllowedInstanceTypes...)
			}
		}
	}
	for _, i := range a.Instances {
		in := Instance{
			ID:    aws.ToString(i.InstanceId),
			Type:  aws.ToString(i.InstanceType),
			AZ:    aws.ToString(i.AvailabilityZone),
			State: string(i.LifecycleState),
		}
		if i.LaunchTemplate != nil {
			in.TemplateVersion = aws.ToString(i.LaunchTemplate.Version)
		}
		g.Instances = append(g.Instances, in)
	}
	return g, nil
}

// SetDesired sets how many instances the group runs: 1 wakes the stack and 0
// turns it off.
func SetDesired(ctx context.Context, c AutoScaling, name string, n int32) error {
	_, err := c.SetDesiredCapacity(ctx, &autoscaling.SetDesiredCapacityInput{
		AutoScalingGroupName: aws.String(name),
		DesiredCapacity:      aws.Int32(n),
		HonorCooldown:        aws.Bool(false),
	})
	if err != nil {
		return fmt.Errorf("set %s to %d instances: %w", name, n, err)
	}
	return nil
}

// SetInstanceTypes replaces the types g chooses from, keeping the rest of its
// policy. `up` uses it to mirror a GPU model's weights on a CPU instance, and
// to put the profile's types back.
func SetInstanceTypes(ctx context.Context, c AutoScaling, g Group, types []string) error {
	if g.policy == nil || g.policy.LaunchTemplate == nil {
		return fmt.Errorf("the group %s has no mixed instances policy", g.Name)
	}
	lt := *g.policy.LaunchTemplate
	lt.Overrides = nil
	for _, t := range types {
		lt.Overrides = append(lt.Overrides, asgtypes.LaunchTemplateOverrides{InstanceType: aws.String(t)})
	}
	return updatePolicy(ctx, c, g, lt)
}

// RestoreInstanceTypes gives g back the types it had when it was described,
// overrides as they were: a list of types, or the allowed types of
// attribute-based selection, which SetInstanceTypes can't express.
func RestoreInstanceTypes(ctx context.Context, c AutoScaling, g Group) error {
	if g.policy == nil || g.policy.LaunchTemplate == nil {
		return fmt.Errorf("the group %s has no mixed instances policy", g.Name)
	}
	return updatePolicy(ctx, c, g, *g.policy.LaunchTemplate)
}

func updatePolicy(ctx context.Context, c AutoScaling, g Group, lt asgtypes.LaunchTemplate) error {
	// The group is described with both the template's ID and its name, and
	// an update with both is refused.
	if s := lt.LaunchTemplateSpecification; s != nil && s.LaunchTemplateId != nil {
		spec := *s
		spec.LaunchTemplateName = nil
		lt.LaunchTemplateSpecification = &spec
	}
	policy := *g.policy
	policy.LaunchTemplate = &lt
	_, err := c.UpdateAutoScalingGroup(ctx, &autoscaling.UpdateAutoScalingGroupInput{
		AutoScalingGroupName: aws.String(g.Name),
		MixedInstancesPolicy: &policy,
	})
	if err != nil {
		return fmt.Errorf("change the instance types of %s: %w", g.Name, err)
	}
	return nil
}

// Address is what EC2 knows about an instance that the group doesn't.
type Address struct {
	PublicIP string // empty until the instance has one
	Launch   time.Time
}

// InstanceAddress returns the public address and launch time of an instance.
func InstanceAddress(ctx context.Context, c EC2, id string) (Address, error) {
	out, err := c.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		if hasCode(err, "InvalidInstanceID.NotFound") {
			return Address{}, fmt.Errorf("instance %s: %w", id, ErrNotFound)
		}
		return Address{}, fmt.Errorf("read instance %s: %w", id, err)
	}
	for _, r := range out.Reservations {
		for _, i := range r.Instances {
			return Address{PublicIP: aws.ToString(i.PublicIpAddress), Launch: aws.ToTime(i.LaunchTime)}, nil
		}
	}
	return Address{}, fmt.Errorf("instance %s: %w", id, ErrNotFound)
}

// Activity is one thing the group did.
type Activity struct {
	Description string
	Status      string
	Message     string // why it failed
	// Cause is what AWS says made the group act, such as the instance's
	// health check showing it was terminated or stopped.
	Cause string
	Start time.Time
}

// Activities returns the group's recent activities, newest first. AWS keeps
// six weeks of them.
func Activities(ctx context.Context, c AutoScaling, name string) ([]Activity, error) {
	out, err := c.DescribeScalingActivities(ctx, &autoscaling.DescribeScalingActivitiesInput{
		AutoScalingGroupName: aws.String(name),
		MaxRecords:           aws.Int32(100),
	})
	if err != nil {
		return nil, fmt.Errorf("read the activity of %s: %w", name, err)
	}
	var acts []Activity
	for _, a := range out.Activities {
		acts = append(acts, Activity{
			Description: aws.ToString(a.Description),
			Status:      string(a.StatusCode),
			Message:     aws.ToString(a.StatusMessage),
			Cause:       aws.ToString(a.Cause),
			Start:       aws.ToTime(a.StartTime),
		})
	}
	return acts, nil
}

// Terminated returns when the group started terminating the instance, or the
// zero time when its activity doesn't say.
func Terminated(acts []Activity, id string) time.Time {
	for _, a := range acts {
		if strings.HasPrefix(a.Description, "Terminating EC2 instance: "+id) {
			return a.Start
		}
	}
	return time.Time{}
}
