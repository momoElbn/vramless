package awsx

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// PlacementScore is the best Spot placement score AWS reported for a set of
// instance types in one of the Region's Availability Zones, on a scale of
// 1 (unlikely) to 10 (very likely).
type PlacementScore struct {
	Best int
	AZ   string
}

// SpotPlacement returns the best Availability Zone score for launching one
// instance of any of types in the Region. It is a recommendation, not a
// guarantee: AWS's score changes with capacity. With no types it returns
// false.
func SpotPlacement(ctx context.Context, c EC2, region string, types []string) (PlacementScore, bool, error) {
	if len(types) == 0 {
		return PlacementScore{}, false, nil
	}
	in := &ec2.GetSpotPlacementScoresInput{
		InstanceTypes:          types,
		TargetCapacity:         aws.Int32(1),
		TargetCapacityUnitType: types2UnitType,
		RegionNames:            []string{region},
		SingleAvailabilityZone: aws.Bool(true),
		MaxResults:             aws.Int32(20),
	}
	var best PlacementScore
	for {
		out, err := c.GetSpotPlacementScores(ctx, in)
		if err != nil {
			return PlacementScore{}, false, fmt.Errorf("read the Spot placement score of %s: %w", types, err)
		}
		for _, s := range out.SpotPlacementScores {
			if n := int(aws.ToInt32(s.Score)); n > best.Best {
				best = PlacementScore{Best: n, AZ: aws.ToString(s.AvailabilityZoneId)}
			}
		}
		if out.NextToken == nil {
			break
		}
		in.NextToken = out.NextToken
	}
	return best, true, nil
}

const types2UnitType = types.TargetCapacityUnitTypeUnits
