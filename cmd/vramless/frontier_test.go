package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/backend/pool"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/models"
)

func stackWith(fallback string, routing catalog.Routing) config.Stack {
	s := config.Defaults()
	s.Fallback, s.Routing, s.Provider = fallback, routing, config.ProviderBedrock
	return s
}

func TestFrontierRoute(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fallback string
		routing  catalog.Routing
		profile  string
		err      string
	}{
		{"kimi-k3.1", catalog.RoutingAuto, "us.moonshotai.kimi-k3.1", ""},
		{"kimi-k3.1", catalog.RoutingGlobal, "global.moonshotai.kimi-k3.1", ""},
		{"sonnet", catalog.RoutingAuto, "ca.anthropic.claude-sonnet-5-5", ""},
		{"sonnet", catalog.RoutingCountry, "ca.anthropic.claude-sonnet-5-5", ""},
		{"kimi-k3.1", catalog.RoutingCountry, "", "those that have one: haiku, sonnet"},
		{"glm-5.4", catalog.RoutingAuto, "global.zai.glm-5.4", ""},
		{"nope", catalog.RoutingAuto, "", "is not in the catalog"},
	} {
		_, route, err := frontierRoute(cat, stackWith(tc.fallback, tc.routing))
		switch {
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%s/%s: error %v, want %q", tc.fallback, tc.routing, err, tc.err)
		case tc.err == "" && (err != nil || route.ProfileID != tc.profile):
			t.Errorf("%s/%s: %q, %v; want %q", tc.fallback, tc.routing, route.ProfileID, err, tc.profile)
		}
	}
}

func TestFrontierOptions(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	cloud := awsfake.New("ca-central-1")
	opts := frontierOptions(context.Background(), cat, cloud.Clients(), stackWith("kimi-k3.1", catalog.RoutingCountry))
	if len(opts) != len(cat.Fallbacks)+1 || opts[0].Value != "kimi-k3.1" || opts[len(opts)-1].Value != config.FallbackOff {
		t.Fatalf("options = %+v: want the default first, every model, then off", opts)
	}
	for _, o := range opts[:len(opts)-1] {
		noProfile := strings.Contains(o.Label, "no ca profile for routing: country")
		if noProfile == (o.Value == "sonnet" || o.Value == "haiku") {
			t.Errorf("%s: %q", o.Value, o.Label)
		}
	}
	// The fake's Claude quotas are 0, as in the account read on 2026-12-15.
	opts = frontierOptions(context.Background(), cat, cloud.Clients(), stackWith("kimi-k3.1", catalog.RoutingAuto))
	for _, o := range opts {
		quota := strings.Contains(o.Label, "needs a quota increase")
		if o.Value == "kimi-k3.1" && quota || o.Value == "sonnet" && !quota {
			t.Errorf("%s: %q", o.Value, o.Label)
		}
	}
	if !strings.Contains(opts[0].Label, "the default") {
		t.Errorf("the default isn't marked: %q", opts[0].Label)
	}
}

// serve's fallback is the provider's backend: Bedrock on the route's
// profile, OpenRouter with the key in SSM, or the person's own API.
func TestFrontierBackend(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New("ca-central-1")
	logger := slog.New(slog.DiscardHandler)
	cfg := &config.Config{APIs: map[string]config.API{"my-qwen": {BaseURL: "https://api.example.com/v1", Model: "qwen4-max", Location: "Singapore"}}}
	b, name, err := frontierBackend(ctx, models.Load, cfg, "dev", stackWith("kimi-k3.1", catalog.RoutingAuto), cloud.Clients(), logger)
	if err != nil || b == nil || name != "bedrock" {
		t.Fatalf("bedrock: backend = %v, %s, %v", b, name, err)
	}
	if _, _, err := frontierBackend(ctx, models.Load, cfg, "dev", stackWith("kimi-k3.1", catalog.RoutingCountry), cloud.Clients(), logger); err == nil {
		t.Error("a fallback the routing can't reach was built")
	}

	or := stackWith("kimi-k3.1", catalog.RoutingAuto)
	or.Provider = config.ProviderOpenRouter
	if _, _, err := frontierBackend(ctx, models.Load, cfg, "dev", or, cloud.Clients(), logger); err == nil || !strings.Contains(err.Error(), "vramless init") {
		t.Errorf("openrouter without a key: %v, want a pointer to init", err)
	}
	cloud.Params[awsx.OpenRouterKeyParam("dev")] = "sk-or-v1-test"
	if b, name, err := frontierBackend(ctx, models.Load, cfg, "dev", or, cloud.Clients(), logger); err != nil || b == nil || name != "openrouter" {
		t.Errorf("openrouter: %v, %s, %v", b, name, err)
	}

	own := stackWith("my-qwen", catalog.RoutingAuto)
	if _, _, err := frontierBackend(ctx, models.Load, cfg, "dev", own, cloud.Clients(), logger); err == nil {
		t.Error("an API without its key was built")
	}
	cloud.Params[awsx.ProviderAPIKeyParam("dev", "my-qwen")] = "sk-test"
	if b, name, err := frontierBackend(ctx, models.Load, cfg, "dev", own, cloud.Clients(), logger); err != nil || b == nil || name != "api" {
		t.Errorf("own API: %v, %s, %v", b, name, err)
	}
}

// The statement never says a global profile's requests stay in one Region.
func TestFrontierStatementRegions(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	cloud := awsfake.New("ca-central-1")
	for name, want := range map[string]string{
		"glm-5.4":   "processed in any AWS Region Bedrock serves it in, worldwide (a global profile)",
		"kimi-k3.1": "processed in ca-central-1, us-east-1, us-east-2 or us-west-2",
		"sonnet":    "processed in ca-central-1 or ca-west-1",
	} {
		fb, route, err := frontierRoute(cat, stackWith(name, catalog.RoutingAuto))
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		frontierStatement(context.Background(), ui.New(&out, ui.Env{}), cloud.Clients(), name, fb, route)
		if !strings.Contains(out.String(), want) {
			t.Errorf("%s:\n%s\nwant %q", name, out.String(), want)
		}
	}
}

// With backups, serve's fallback is a pool: the fallback first, then each
// backup on its own route. up says where each one runs.
func TestFrontierBackendWithBackups(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New("ca-central-1")
	logger := slog.New(slog.DiscardHandler)
	s := stackWith("kimi-k3.1", catalog.RoutingAuto)
	s.Backups = []string{"kimi-k2.5", "glm-5"}
	b, name, err := frontierBackend(ctx, models.Load, &config.Config{}, "dev", s, cloud.Clients(), logger)
	if err != nil || name != "bedrock" {
		t.Fatalf("backend: %v, %s, %v", b, name, err)
	}
	p, ok := b.(*pool.Pool)
	if !ok || !slices.Equal(p.Names(), []string{"kimi-k3.1", "kimi-k2.5", "glm-5"}) {
		t.Fatalf("backend = %T %v, want a pool of kimi-k3.1, kimi-k2.5, glm-5", b, b)
	}

	s.Backups = []string{"nova-9"}
	if _, _, err := frontierBackend(ctx, models.Load, &config.Config{}, "dev", s, cloud.Clients(), logger); err == nil || !strings.Contains(err.Error(), "backups: ") {
		t.Errorf("an unknown backup: %v", err)
	}

	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	s.Backups = []string{"kimi-k2.5", "glm-5"}
	bs, err := backupRoutes(cat, s)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	backupStatement(ui.New(&out, ui.Env{}), cat.Fallbacks["kimi-k3.1"], bs)
	contains(t, out.String(), "When Kimi K3.1 is busy, the next request goes to Kimi K2.5 (kimi-k2.5, processed in us-east-1 only), then GLM 5 (glm-5, processed in us-east-1 only).")
	out.Reset()
	backupStatement(ui.New(&out, ui.Env{}), cat.Fallbacks["kimi-k3.1"], nil)
	contains(t, out.String(), "the gateway retries it for up to 30s, then the request waits for the GPU")
}
