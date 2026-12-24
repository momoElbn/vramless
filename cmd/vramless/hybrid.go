package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/opencode"
	"github.com/momoElbn/vramless/internal/ui"
)

// Hybrid mode (Phase 10B): opencode's plan agent asks for the hybrid model,
// which the gateway serves from the stack's frontier provider, and its
// build agent for the GPU's model.

// hybridServedName is the name the gateway serves the hybrid model under,
// and opencode's plan agent asks for: vramless/<hybrid>.
func hybridServedName(hybrid string) string { return "vramless/" + hybrid }

// frontierUse is a frontier model of the stack and where it runs.
type frontierUse struct {
	name string           // the catalog's name, or the API's
	fb   catalog.Fallback // the catalog entry; for an API, only Name (its model)
	// route is the inference profile the stack's routing picks on Bedrock.
	route catalog.Route
	// api is set when name is one of the person's APIs.
	api *config.API
	// via names where it runs: Bedrock, OpenRouter or your API <name>.
	via string
	// backend is its X-Vramless-Backend: bedrock, openrouter or api.
	backend string
}

// provider is how the opencode block names where it runs: Bedrock,
// OpenRouter or the API's name.
func (f frontierUse) provider() string {
	if f.api != nil {
		return f.name
	}
	return f.via
}

// resolveHybrid finds the stack's hybrid model, an API of the person's or
// the catalog's model through the stack's provider. An unknown name, or one
// the provider or the routing can't reach, is refused.
func resolveHybrid(cat *catalog.Catalog, cfg *config.Config, stack config.Stack) (frontierUse, error) {
	name := stack.Hybrid
	if a, ok := cfg.APIs[name]; ok {
		return frontierUse{name: name, fb: catalog.Fallback{Name: a.Model}, api: &a, via: "your API " + name, backend: meter.BackendAPI}, nil
	}
	fb, ok := cat.Fallbacks[name]
	if !ok {
		if err := retiredError(cat, name); err != nil {
			return frontierUse{}, fmt.Errorf("hybrid %w, such as `vramless up --hybrid %s`", err, cat.DefaultFallback())
		}
		return frontierUse{}, fmt.Errorf("hybrid %q is not a frontier model of the catalog or an API of yours: use %s, an API's name, or off", name, fallbackNames(cat))
	}
	if stack.Provider == config.ProviderOpenRouter {
		if !fb.OnOpenRouter() {
			return frontierUse{}, fmt.Errorf("hybrid %q isn't offered through OpenRouter: use %s, an API of yours, or off", name, strings.Join(cat.OnOpenRouter(), ", "))
		}
		return frontierUse{name: name, fb: fb, via: "OpenRouter", backend: meter.BackendOpenRouter}, nil
	}
	route, err := fb.Route(stack.Region, stack.Routing)
	if errors.Is(err, catalog.ErrNoRoute) {
		return frontierUse{}, fmt.Errorf("hybrid %s: routing %s finds no inference profile for it from %s; choose another model (vramless models), set routing to auto, or use --hybrid off", name, stack.Routing, stack.Region)
	}
	if err != nil {
		return frontierUse{}, fmt.Errorf("hybrid %s: %w", name, err)
	}
	return frontierUse{name: name, fb: fb, route: route, via: "Bedrock", backend: meter.BackendBedrock}, nil
}

// hybridModel is the hybrid model's entry in opencode's block: vramless/<hybrid>,
// named "<hybrid> via <provider> (Vramless)", with the limits of its catalog
// entry or API.
func hybridModel(h frontierUse) *opencode.Model {
	m := &opencode.Model{ID: hybridServedName(h.name), DisplayName: h.name + " via " + h.provider() + " (Vramless)",
		Context: h.fb.Context, Output: h.fb.MaxOutput}
	if h.api != nil {
		m.Context, m.Output = h.api.Context, h.api.MaxOutput
	}
	return m
}

// displayName is the model's name as people know it: the catalog's, or the
// provider's name for it when it is the person's own API.
func (h frontierUse) displayName() string {
	if h.api != nil {
		return h.api.Model
	}
	return h.fb.Name
}

// hybridStatement says which frontier model answers the plan agent, where
// its requests are processed, and that they are billed per token; and warns
// when they would fail: a Bedrock quota of 0, or a provider key that isn't
// in SSM. It only reads from AWS.
func hybridStatement(ctx context.Context, u *ui.UI, c *awsx.Clients, stackName string, h frontierUse) {
	switch {
	case h.api != nil:
		u.Detailf("Hybrid: opencode's plan agent answers from %s through %s (%s), which runs requests in %s, billed per token by that provider.", h.api.Model, h.via, h.api.BaseURL, h.api.Location)
		if _, err := awsx.ReadSecret(ctx, c.SSM, awsx.ProviderAPIKeyParam(stackName, h.name)); err != nil {
			showChecks(u, []awsx.Check{{Name: "Your API", Problem: "its key isn't in SSM, so the plan agent's requests would fail", Fix: "vramless init", Warning: true}})
		}
	case h.via == "OpenRouter":
		u.Detailf("Hybrid: opencode's plan agent answers from %s (%s) through OpenRouter, only from providers that keep nothing and don't collect data, billed per token.", h.fb.Name, h.name)
		if _, err := awsx.ReadSecret(ctx, c.SSM, awsx.OpenRouterKeyParam(stackName)); err != nil {
			showChecks(u, []awsx.Check{{Name: "OpenRouter", Problem: "the stack has no OpenRouter key, so the plan agent's requests would fail", Fix: "vramless init", Warning: true}})
		}
	default:
		u.Detailf("Hybrid: opencode's plan agent answers from %s (%s) through %s, processed in %s, billed per token. Bedrock doesn't use its requests to train any model or share them with its maker.",
			h.fb.Name, h.name, h.route.ProfileID, processedIn(ctx, c, h.route))
		if q := awsx.BedrockQuotaCheck(ctx, c.In(h.route.Region), h.fb.Name, h.route.QuotaCode); q.Problem != "" {
			q.Warning = true // the build agent still works on the GPU
			showChecks(u, []awsx.Check{q})
		}
	}
	u.Detailf("The build agent stays on the GPU. `--hybrid off` sends the plan agent there too.")
}

// processedIn names the Regions a route's requests may be processed in.
func processedIn(ctx context.Context, c *awsx.Clients, route catalog.Route) string {
	if route.OnDemand {
		return route.Region + " only (called on demand, without an inference profile)"
	}
	switch rs, anywhere, err := awsx.ProfileRegions(ctx, c.In(route.Region), route.ProfileID); {
	case err != nil:
		return "the Regions of " + route.ProfileID
	case anywhere:
		return "any AWS Region Bedrock serves it in, worldwide (a global profile)"
	default:
		return orList(rs)
	}
}
