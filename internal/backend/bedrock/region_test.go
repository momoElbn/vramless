package bedrock

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"github.com/momoElbn/vramless/internal/backend"
)

// regionClient records the Region each call's options leave.
type regionClient struct{ regions []string }

func (c *regionClient) region(opts []func(*bedrockruntime.Options)) {
	o := bedrockruntime.Options{Region: "ca-central-1"}
	for _, f := range opts {
		f(&o)
	}
	c.regions = append(c.regions, o.Region)
}

func (c *regionClient) Converse(_ context.Context, _ *bedrockruntime.ConverseInput, opts ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	c.region(opts)
	return nil, errors.New("stop")
}

func (c *regionClient) ConverseStream(_ context.Context, _ *bedrockruntime.ConverseStreamInput, opts ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error) {
	c.region(opts)
	return nil, errors.New("stop")
}

func TestOnDemandRegion(t *testing.T) {
	for _, tt := range []struct{ region, want string }{{"", "ca-central-1"}, {"us-east-1", "us-east-1"}} {
		c := &regionClient{}
		fb := frontier(t, "kimi-k3.1")
		b, err := New(Config{Client: c, Model: fb, ProfileID: "us." + fb.BedrockModelID, Region: tt.region})
		if err != nil {
			t.Fatal(err)
		}
		for _, stream := range []bool{false, true} {
			body := agentTurn
			_, _ = b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "m", Stream: stream, Body: []byte(body)})
		}
		if len(c.regions) != 2 || c.regions[0] != tt.want || c.regions[1] != tt.want {
			t.Errorf("Region %q: calls went to %v, want %s", tt.region, c.regions, tt.want)
		}
	}
}
