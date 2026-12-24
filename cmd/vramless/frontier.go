package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/backend/pool"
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
		if err := retiredError(cat, stack.Fallback); err != nil {
			return fb, catalog.Route{}, fmt.Errorf("fallback %w, such as `vramless up --fallback %s`", err, cat.DefaultFallback())
		}
		return fb, catalog.Route{}, fmt.Errorf("fallback %q is not in the catalog: use %s or off", stack.Fallback, fallbackNames(cat))
	}
	route, err := fb.Route(stack.Region, stack.Routing)
	if errors.Is(err, catalog.ErrNoRoute) {
		country := catalog.Country(stack.Region)
		if stack.Routing == catalog.RoutingCountry {
			have := cat.HasProfile(country)
			if len(have) == 0 {
				return fb, route, fmt.Errorf("fallback %s has no %s inference profile, and routing: country keeps requests in %s, where no frontier model on Bedrock has one; set routing to auto, or use --fallback off",
					stack.Fallback, country, strings.ToUpper(string(country)))
			}
			return fb, route, fmt.Errorf("fallback %s has no %s inference profile, and routing: country keeps requests in %s (those that have one: %s); choose one of them, set routing to auto, or use --fallback off",
				stack.Fallback, country, strings.ToUpper(string(country)), strings.Join(have, ", "))
		}
		return fb, route, fmt.Errorf("fallback %s: %w", stack.Fallback, err)
	}
	return fb, route, err
}

// retiredError says that AWS retires a model from Bedrock, so Vramless no
// longer offers it (D36); nil for any other name.
func retiredError(cat *catalog.Catalog, name string) error {
	r, ok := cat.Retired[name]
	if !ok {
		return nil
	}
	return fmt.Errorf("%s: AWS retires %s from Bedrock on %s, so Vramless no longer offers it; choose another (%s)", name, r.Name, r.EndOfLife, fallbackNames(cat))
}

// backup is one of a stack's backups and the route its routing picks.
type backup struct {
	Name     string
	Fallback catalog.Fallback
	Route    catalog.Route
}

// backupRoutes returns the stack's backups (D22) and their routes. A backup
// the catalog doesn't have, or that its routing can't reach, is refused. One
// that AWS retires is skipped: an older version wrote it, and the others do its
// work.
func backupRoutes(cat *catalog.Catalog, stack config.Stack) ([]backup, error) {
	var out []backup
	for _, name := range stack.Backups {
		if _, ok := cat.Retired[name]; ok {
			continue
		}
		s := stack
		s.Fallback = name
		fb, route, err := frontierRoute(cat, s)
		if err != nil {
			return nil, fmt.Errorf("backups: %w; remove it from backups, or run `vramless init` to choose them again", err)
		}
		out = append(out, backup{Name: name, Fallback: fb, Route: route})
	}
	return out, nil
}

// defaultBackups are the catalog's backups that the stack's routing
// reaches, for a new Bedrock stack.
func defaultBackups(cat *catalog.Catalog, stack config.Stack) []string {
	var out []string
	for _, name := range cat.Backups() {
		if name == stack.Fallback {
			continue
		}
		if _, err := cat.Fallbacks[name].Route(stack.Region, stack.Routing); err == nil {
			out = append(out, name)
		}
	}
	return out
}

// where says where a route's requests are processed when that is known
// without AWS: the one Region of a model called on demand.
func where(r catalog.Route) string {
	if r.OnDemand {
		return r.Region + " only"
	}
	return "the Regions of " + r.ProfileID
}

// backupStatement names the fallback's backups and where they run, or says
// that a busy fallback is retried for a short while.
func backupStatement(u *ui.UI, fb catalog.Fallback, bs []backup) {
	if len(bs) == 0 {
		u.Detailf("When %s is busy, the gateway retries it for up to %s, then the request waits for the GPU.", fb.Name, pool.DefaultMaxWait)
		return
	}
	var names []string
	for _, b := range bs {
		names = append(names, fmt.Sprintf("%s (%s, processed in %s)", b.Fallback.Name, b.Name, where(b.Route)))
	}
	u.Detailf("When %s is busy, the next request goes to %s. Same terms: Bedrock in this account, no training, nothing shared with the makers. `backups: []` in the config turns them off.", fb.Name, strings.Join(names, ", then "))
}

// frontierStatement says where the frontier model's requests go and what
// Bedrock does with them (VRAMLESS.md §6): the Regions its profile may
// process them in, no training and no sharing with the model's maker, how
// to keep every request on the GPU, and the account's data retention mode.
// It only reads from AWS.
func frontierStatement(ctx context.Context, u *ui.UI, c *awsx.Clients, name string, fb catalog.Fallback, route catalog.Route) {
	u.Detailf("Frontier model: %s (%s) through %s, processed in %s.", fb.Name, name, route.ProfileID, processedIn(ctx, c, route))
	u.Detailf("Bedrock doesn't use its requests to train any model or share them with its maker. `--fallback off` keeps every request on the GPU.")
	if fb.Retention == catalog.RetentionZero {
		u.Detailf("%s's model card says Bedrock keeps none of its requests.", fb.Name)
		return
	}
	mode, err := awsx.DataRetention(ctx, c)
	if err != nil {
		u.Detailf("Bedrock's data retention mode couldn't be read: %v", err)
		return
	}
	u.Detailf("Bedrock data retention in %s: %s (%s).", c.Region, mode, awsx.RetentionMeaning(mode))
	if mode == "none" && fb.Retention == catalog.RetentionRequired {
		if u.Pretty() {
			u.Alertf("%s needs retention unless the account opted in to its maker's zero retention: under mode none its requests fail. Choose another frontier model, or change the mode in the Bedrock console.", fb.Name)
			return
		}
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
		request := ""
		if fb.OnBedrock() && !fb.OutOfBox() {
			request = " · needs a request to AWS"
		}
		s := stack
		s.Fallback = n
		switch _, route, err := frontierRoute(cat, s); {
		case err != nil:
			label += " · no " + string(catalog.Country(stack.Region)) + " profile for routing: " + string(stack.Routing)
		case c != nil:
			if q := awsx.BedrockQuotaCheck(ctx, c.In(route.Region), fb.Name, route.QuotaCode); q.Problem != "" && !q.Warning {
				request = " · needs a quota increase (" + route.QuotaCode + ")"
			}
			label += request
		default:
			label += request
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
