package awsx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

func TestSecrets(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New("ca-central-1")
	name := awsx.OpenRouterKeyParam("dev")
	if name != "/vramless/dev/openrouter-key" || awsx.ProviderAPIKeyParam("dev", "my-qwen") != "/vramless/dev/api/my-qwen/key" {
		t.Fatalf("parameter names: %s, %s", name, awsx.ProviderAPIKeyParam("dev", "my-qwen"))
	}
	if _, err := awsx.ReadSecret(ctx, cloud, name); !errors.Is(err, awsx.ErrNotFound) {
		t.Fatalf("ReadSecret before any = %v, want ErrNotFound", err)
	}
	for _, v := range []string{"sk-or-first", "sk-or-second"} { // the second replaces the first
		if err := awsx.PutSecret(ctx, cloud, name, "OpenRouter key", "dev", "v0.1.0", v); err != nil {
			t.Fatalf("PutSecret(%s): %v", v, err)
		}
		got, err := awsx.ReadSecret(ctx, cloud, name)
		if err != nil || got != v {
			t.Fatalf("ReadSecret = %q, %v; want %q", got, err, v)
		}
	}
	if cloud.ParamTypes[name] != "SecureString" || cloud.ParamTags[name]["vramless:stack"] != "dev" {
		t.Errorf("type %q, tags %v: want a SecureString with the stack's tags", cloud.ParamTypes[name], cloud.ParamTags[name])
	}
}
