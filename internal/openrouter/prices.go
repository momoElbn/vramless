package openrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// Endpoint is one provider's endpoint for a model, as OpenRouter's list of
// zero-retention endpoints gives it.
type Endpoint struct {
	ModelID      string `json:"model_id"`
	ProviderName string `json:"provider_name"`
	// ServiceTier is nil for the standard tier; priority, flex and
	// ultrafast cost more or less and aren't what a request gets by default.
	ServiceTier *string `json:"service_tier"`
	// Status is 0 when the endpoint is healthy.
	Status  int `json:"status"`
	Pricing struct {
		Prompt         string `json:"prompt"`     // USD per token
		Completion     string `json:"completion"` // USD per token
		InputCacheRead string `json:"input_cache_read"`
	} `json:"pricing"`
	SupportedParameters []string `json:"supported_parameters"`
	// SafetyRetention means the provider may keep requests to detect abuse;
	// such endpoints are excluded once the account is set to "ZDR only".
	SafetyRetention bool `json:"safety_retention"`
}

// ZDREndpoints reads OpenRouter's public list of zero-retention endpoints.
// It needs no key.
func (c Client) ZDREndpoints(ctx context.Context) ([]Endpoint, error) {
	var raw json.RawMessage
	if err := c.get(ctx, "/endpoints/zdr", "", &raw); err != nil {
		return nil, err
	}
	var list []Endpoint
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Data []Endpoint `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return nil, fmt.Errorf("openrouter: the zero-retention list: %w", err)
	}
	return wrapped.Data, nil
}

// Prices are USD per 1M tokens.
type Prices struct {
	In        float64 `json:"in"`
	Out       float64 `json:"out"`
	CacheRead float64 `json:"cache_read,omitempty"`
	// Endpoints is how many endpoints the prices are the median of.
	Endpoints int `json:"endpoints"`
}

// TypicalPrices are what a request for model through zero-retention
// providers typically costs: the median of the standard-tier endpoints that
// take tool calls, of the healthy ones when there are any. ok is false when
// no endpoint qualifies.
func TypicalPrices(eps []Endpoint, model string) (p Prices, ok bool) {
	var all, healthy []Endpoint
	for _, e := range eps {
		if e.ModelID != model || e.ServiceTier != nil || !slices.Contains(e.SupportedParameters, "tools") {
			continue
		}
		if perToken(e.Pricing.Prompt) <= 0 || perToken(e.Pricing.Completion) <= 0 {
			continue
		}
		all = append(all, e)
		if e.Status == 0 {
			healthy = append(healthy, e)
		}
	}
	use := healthy
	if len(use) == 0 {
		use = all
	}
	if len(use) == 0 {
		return Prices{}, false
	}
	var in, out, cache []float64
	for _, e := range use {
		in = append(in, perToken(e.Pricing.Prompt)*1e6)
		out = append(out, perToken(e.Pricing.Completion)*1e6)
		if r := perToken(e.Pricing.InputCacheRead); r > 0 {
			cache = append(cache, r*1e6)
		}
	}
	return Prices{In: median(in), Out: median(out), CacheRead: median(cache), Endpoints: len(use)}, true
}

func perToken(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	xs = slices.Clone(xs)
	slices.Sort(xs)
	n := len(xs)
	if n%2 == 1 {
		return round6(xs[n/2])
	}
	return round6((xs[n/2-1] + xs[n/2]) / 2)
}

func round6(f float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', 6, 64), 64)
	return v
}
