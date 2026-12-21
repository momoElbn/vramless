package awsx_test

import (
	"errors"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

// SpotPlacement takes the best zone and says no score for an empty list.
func TestSpotPlacement(t *testing.T) {
	cloud := awsfake.New("ca-central-1")
	cloud.SpotPlacementScores = map[string]int32{"g7.4xlarge": 9, "g7.2xlarge": 7, "g6.4xlarge": 1}
	got, ok, err := awsx.SpotPlacement(t.Context(), cloud.Clients().EC2, "ca-central-1", []string{"g7.4xlarge", "g7.2xlarge", "g6.4xlarge"})
	if err != nil || !ok || got.Best != 9 || got.AZ == "" {
		t.Fatalf("SpotPlacement = %+v, %v, %v", got, ok, err)
	}
	if _, ok, err := awsx.SpotPlacement(t.Context(), cloud.Clients().EC2, "ca-central-1", nil); ok || err != nil {
		t.Fatalf("empty types: ok %v, err %v", ok, err)
	}
	cloud.Errors["GetSpotPlacementScores"] = errors.New("denied")
	if _, _, err := awsx.SpotPlacement(t.Context(), cloud.Clients().EC2, "ca-central-1", []string{"g7.4xlarge"}); err == nil {
		t.Fatal("an API error was not returned")
	}
}
