package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/ui"
)

// frontierRoute returns the stack's frontier model and the inference profile
// its routing picks. A routing that finds none is refused, naming the models
// that have one.
func frontierRoute(cat *catalog.Catalog, stack config.Stack) (catalog.Fallback, catalog.Route, error) {
	fb, ok := cat.Fallbacks[stack.Fallback]
	if !ok {
		return fb, catalog.Route{}, fmt.Errorf("fallback %q is not in the catalog: use %s or off", stack.Fallback, fallbackNames(cat))
	}
	route, err := fb.Route(stack.Region, stack.Routing)
	if errors.Is(err, catalog.ErrNoRoute) {
		country := catalog.Country(stack.Region)
		if stack.Routing == catalog.RoutingCountry {
			have := cat.HasProfile(country)
			alt := "no frontier model has one"
			if len(have) > 0 {
				alt = "those that have one: " + strings.Join(have, ", ")
			}
			return fb, route, fmt.Errorf("fallback %s has no %s inference profile, and routing: country keeps requests in %s (%s); choose one of them, set routing to auto, or use --fallback off",
				stack.Fallback, country, strings.ToUpper(string(country)), alt)
		}
		return fb, route, fmt.Errorf("fallback %s: %w", stack.Fallback, err)
	}
	return fb, route, err
}

// frontierStatement says where the frontier model's requests go and what
// Bedrock does with them (VRAMLESS.md §6): the Regions its profile may
// process them in, no training and no sharing with the model's maker, how
// to keep every request on the GPU, and the account's data retention mode.
// It only reads from AWS.
func frontierStatement(ctx context.Context, u *ui.UI, c *awsx.Clients, name string, fb catalog.Fallback, route catalog.Route) {
	regions := "the Regions of " + route.ProfileID
	switch rs, anywhere, err := awsx.ProfileRegions(ctx, c, route.ProfileID); {
	case err != nil:
	case anywhere:
		regions = "any AWS Region Bedrock serves it in, worldwide (a global profile)"
	default:
		regions = orList(rs)
	}
	u.Notef("Frontier model: %s (%s) through %s, processed in %s.", fb.Name, name, route.ProfileID, regions)
	u.Notef("Bedrock doesn't use its requests to train any model or share them with its maker. `--fallback off` keeps every request on the GPU.")
	if fb.Retention == catalog.RetentionZero {
		u.Notef("%s's model card says Bedrock keeps none of its requests.", fb.Name)
		return
	}
	mode, err := awsx.DataRetention(ctx, c)
	if err != nil {
		u.Notef("Bedrock's data retention mode couldn't be read: %v", err)
		return
	}
	u.Notef("Bedrock data retention in %s: %s (%s).", c.Region, mode, awsx.RetentionMeaning(mode))
	if mode == "none" && fb.Retention == catalog.RetentionRequired {
		u.Notef("%s needs retention unless the account opted in to its maker's zero retention: under mode none its requests fail. Choose another frontier model, or change the mode in the Bedrock console.", fb.Name)
	}
}

// frontierOptions are the fallback question's choices: the Frontier box's
// models, the default first, each marked when the stack's routing can't
// reach it or its quota there is 0, then off.
func frontierOptions(ctx context.Context, cat *catalog.Catalog, c *awsx.Clients, stack config.Stack) []ui.Option {
	def := cat.DefaultFallback()
	names := append([]string{def}, without(sortedFallbacks(cat), def)...)
	var out []ui.Option
	for _, n := range names {
		fb := cat.Fallbacks[n]
		label := fb.Name + " (" + n
		if n == def {
			label += ", the default"
		}
		label += ")"
		s := stack
		s.Fallback = n
		switch _, route, err := frontierRoute(cat, s); {
		case err != nil:
			label += " · no " + string(catalog.Country(stack.Region)) + " profile for routing: " + string(stack.Routing)
		case c != nil:
			if q := awsx.BedrockQuotaCheck(ctx, c, fb.Name, route.QuotaCode); q.Problem != "" && !q.Warning {
				label += " · needs a quota increase (" + route.QuotaCode + ")"
			}
		}
		out = append(out, ui.Option{Label: label, Value: n})
	}
	return append(out, ui.Option{Label: "off (requests wait for the GPU)", Value: config.FallbackOff})
}

func sortedFallbacks(c *catalog.Catalog) []string {
	return strings.Split(fallbackNames(c), ", ")
}

func without(names []string, drop string) []string {
	var out []string
	for _, n := range names {
		if n != drop {
			out = append(out, n)
		}
	}
	return out
}

// orList writes a, b or c.
func orList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}
