package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
)

// defaultSince is how far back `vramless cost` looks without --since.
const defaultSince = "7d"

func newCostCmd(load catalogLoader, now func() time.Time, or openrouter.Client, env cloudEnv) *cobra.Command {
	var since, by string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "cost",
		Short: "Show what the current stack's requests and GPU time cost",
		Long: `Show what the current stack (VRAMLESS_STACK, "dev" by default) cost over the
last --since (7d by default; Go durations such as 36h also work).

FALLBACK counts the requests the fallback took for the GPU, and HYBRID those of
opencode's plan agent in hybrid mode; the Hybrid line prices them apart.
Frontier cost is the tokens of both, at each model's prices: on Bedrock the
model catalog's; on OpenRouter the median price of the zero-retention
providers that serve it, read from OpenRouter now (an estimate: OpenRouter
picks the provider per request, and ` + "`vramless status`" + ` shows what the key
really spent). A price that isn't known, such as your own API's, leaves the
cost "unknown" instead of showing zero.

GPU cost is the instances' running time from the usage database, at the Spot
price recorded with each one. With --by session each session has its share: the
time from its first request to the end of its last, with time two sessions
share split equally between them. A session that woke the GPU pays for the
boot, even when the fallback answered it meanwhile. The time no session was
active (mostly the idle timeout before the GPU turned off) is the idle tail,
shown apart. With --by day each UTC day has the instances' running time on it.
Hours without a price are listed apart and leave the total unknown.

"Fixed" is what the stack costs that no request causes: the instance's disk and
public IPv4 address for the hours the GPU ran, and the model weights in S3 for
the span, priced from the AWS Price List and the bucket's size. It is shown
apart; "total with fixed" adds it, the figure to compare with the AWS bill.
Without credentials the fixed costs are left out. A warning says when the
catalog's token prices are more than 90 days old.

--by groups requests by session, day (UTC) or model. --json prints the report
for scripts.

Reads ~/.vramless/usage.db, which "vramless serve" writes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			span, err := parseSince(since)
			if err != nil {
				return err
			}
			grouping, err := meter.ParseBy(by)
			if err != nil {
				return err
			}
			path, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(path)
			if err != nil {
				return err
			}
			stackName, stack, err := cfg.Current(os.Getenv)
			if err != nil {
				return err
			}
			prices, err := frontierPrices(cmd.Context(), load, cfg, stack, or)
			if err != nil {
				return err
			}

			until := now()
			filter := meter.Filter{Stack: stackName, Since: until.Add(-span), Until: until}
			reqs, ups, err := readUsage(cmd, filter)
			if err != nil {
				return err
			}
			rep := meter.Summarize(stackName, filter.Since, until, grouping, prices, reqs, ups)
			rep.NoGPU = stack.NoGPU()
			if prices.Fallback != "" || prices.Hybrid != nil {
				if cat, err := load(); err == nil {
					rep.Warnings = priceWarnings(cat, prices, until)
				}
			}
			addFixedCosts(cmd.Context(), env, load, stack, &rep)
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(rep)
			}
			if u := env.output(cmd.OutOrStdout()); u.Pretty() {
				writeCostCompact(u, rep)
				return nil
			}
			return writeCost(cmd.OutOrStdout(), rep)
		},
	}
	cmd.Flags().StringVar(&since, "since", defaultSince, "how far back to look: 7d, 36h, 90m")
	cmd.Flags().StringVar(&by, "by", "", "group requests by session, day or model")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	return cmd
}

// readUsage returns the usage rows that match f. A database that doesn't
// exist yet has none, and is not created by looking.
func readUsage(cmd *cobra.Command, f meter.Filter) ([]meter.Request, []meter.Uptime, error) {
	path, err := meter.DefaultPath()
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	store, err := meter.OpenSQLite(path)
	if err != nil {
		return nil, nil, err
	}
	defer store.Close()
	reqs, err := store.Requests(cmd.Context(), f)
	if err != nil {
		return nil, nil, err
	}
	ups, err := store.Uptimes(cmd.Context(), f)
	if err != nil {
		return nil, nil, err
	}
	return reqs, ups, nil
}

// parseSince reads --since: a count of days ("7d") or a Go duration.
func parseSince(s string) (time.Duration, error) {
	var d time.Duration
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("--since %q: use a number of days such as 7d, or a duration such as 36h", s)
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil || d <= 0 {
			return 0, fmt.Errorf("--since %q: use a number of days such as 7d, or a duration such as 36h", s)
		}
	}
	return d, nil
}

// frontierPrices returns the prices of the stack's frontier models: its
// fallback, through the inference profile its routing picks, with its
// backups, and in Hybrid the hybrid model's. A stack with no fallback has
// no fallback prices, and nothing to charge them to.
func frontierPrices(ctx context.Context, load catalogLoader, cfg *config.Config, stack config.Stack, or openrouter.Client) (meter.Prices, error) {
	var c *catalog.Catalog
	catalogOf := func() (*catalog.Catalog, error) {
		if c != nil {
			return c, nil
		}
		var err error
		c, err = load()
		return c, err
	}
	var eps []openrouter.Endpoint
	var epsErr error
	read := false
	endpoints := func() ([]openrouter.Endpoint, error) {
		if !read {
			eps, epsErr = or.ZDREndpoints(ctx)
			read = true
		}
		return eps, epsErr
	}
	var prices meter.Prices
	if name := stack.Fallback; name != "" && name != config.FallbackOff {
		var err error
		if prices, err = modelPrices(catalogOf, endpoints, cfg, stack, name, "fallback"); err != nil {
			return prices, err
		}
		if _, api := cfg.APIs[name]; !api && stack.Provider != config.ProviderOpenRouter && prices.Profile != "" {
			cat, err := catalogOf()
			if err != nil {
				return prices, err
			}
			// The retired models too: they answered requests before (D36).
			prices.Backups = map[string]meter.Prices{}
			for n, r := range cat.Retired {
				prices.Backups[n] = meter.Prices{Fallback: n, Profile: "retired", InPer1M: r.Prices.In, OutPer1M: r.Prices.Out}
			}
			if bs, err := backupRoutes(cat, stack); err == nil {
				for _, b := range bs {
					prices.Backups[b.Name] = bedrockPrices(b.Name, b.Route)
				}
			}
		}
	}
	if name := stack.Hybrid; name != "" && name != config.HybridOff {
		h, err := modelPrices(catalogOf, endpoints, cfg, stack, name, "hybrid")
		if err != nil {
			return prices, err
		}
		prices.Hybrid = &h
	}
	return prices, nil
}

// modelPrices are one frontier model's prices through the stack's provider:
// none for the person's API, OpenRouter's typical price, or the catalog's
// for the profile the routing picks on Bedrock. A price that can't be found
// is left at zero, and the report says the cost is unknown.
func modelPrices(catalogOf func() (*catalog.Catalog, error), endpoints func() ([]openrouter.Endpoint, error),
	cfg *config.Config, stack config.Stack, name, role string) (meter.Prices, error) {
	if _, ok := cfg.APIs[name]; ok {
		return meter.Prices{Fallback: name, Profile: "your API"}, nil // its prices aren't known here
	}
	c, err := catalogOf()
	if err != nil {
		return meter.Prices{}, err
	}
	fb, ok := c.Fallbacks[name]
	if !ok {
		return meter.Prices{}, fmt.Errorf("the stack's %s %q is not in the catalog", role, name)
	}
	if stack.Provider == config.ProviderOpenRouter {
		eps, err := endpoints()
		if err != nil {
			return meter.Prices{Fallback: name, Profile: "OpenRouter"}, nil //nolint:nilerr // the report says the cost is unknown
		}
		p, ok := openrouter.TypicalPrices(eps, fb.OpenRouter)
		if !ok {
			return meter.Prices{Fallback: name, Profile: "OpenRouter"}, nil
		}
		return meter.Prices{Fallback: name, Profile: "OpenRouter", InPer1M: p.In, OutPer1M: p.Out, CacheReadPer1M: p.CacheRead}, nil
	}
	route, err := fb.Route(stack.Region, stack.Routing)
	if err != nil {
		return meter.Prices{Fallback: name}, nil //nolint:nilerr // no route, no prices: the report says the cost is unknown
	}
	return bedrockPrices(name, route), nil
}

func bedrockPrices(name string, route catalog.Route) meter.Prices {
	p := route.Prices
	return meter.Prices{Fallback: name, Profile: route.ProfileID, InPer1M: p.In, OutPer1M: p.Out,
		CacheReadPer1M: p.CacheRead, CacheWritePer1M: p.CacheWrite}
}

func writeCost(w io.Writer, rep meter.Report) error {
	if rep.NoGPU {
		return writeFrontierOnlyCost(w, rep)
	}
	fmt.Fprintf(w, "Stack %s, %s to %s (UTC)\n\n", rep.Stack, rep.Since.Format("2006-01-02 15:04"), rep.Until.Format("2006-01-02 15:04"))

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	// With --by session or day each group has its share of the GPU's time.
	shares := hasGPUShares(rep)
	row := func(key string, t meter.Totals, g *meter.GPU, total *float64) {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t", key, t.Requests, t.Failed, t.GPURequests, t.FallbackRequests(), t.HybridRequests,
			t.PromptTokens, t.CompletionTokens, money(t.FrontierCostUSD))
		if shares {
			cost := money(&g.CostUSD)
			if g.UnpricedHours > 0 {
				cost = "unknown"
			}
			fmt.Fprintf(tw, "%.2f\t%s\t%s\t", g.Hours, cost, money(total))
		}
		fmt.Fprintln(tw)
	}
	label := "GROUP"
	if rep.By != meter.ByNone {
		label = strings.ToUpper(string(rep.By))
	}
	fmt.Fprintf(tw, "%s\tREQUESTS\tFAILED\tGPU\tFALLBACK\tHYBRID\tPROMPT TOK\tCOMPLETION TOK\tFRONTIER COST\t", label)
	if shares {
		fmt.Fprint(tw, "GPU HOURS\tGPU COST\tTOTAL\t")
	}
	fmt.Fprintln(tw)
	for _, g := range rep.Groups {
		row(g.Key, g.Totals, g.GPU, g.TotalCostUSD)
	}
	row("total", rep.Total, &rep.GPU, rep.TotalCostUSD)
	if err := tw.Flush(); err != nil {
		return err
	}

	fmt.Fprintln(w)
	switch {
	case rep.Prices.Fallback == "":
		fmt.Fprintln(w, "Frontier: the stack has no fallback.")
	case rep.Prices.Profile == "your API":
		fmt.Fprintf(w, "Frontier: Vramless doesn't know your API's prices, so token costs are unknown; your provider's bill has them.\n")
	case !rep.Prices.Known() && rep.Prices.Profile == "OpenRouter":
		fmt.Fprintf(w, "Frontier: OpenRouter's prices for %s couldn't be read, so token costs are unknown; `vramless status` shows what the key spent.\n", rep.Prices.Fallback)
	case !rep.Prices.Known():
		fmt.Fprintf(w, "Frontier: the catalog has no price for %s yet, so token costs are unknown.\n", rep.Prices.Fallback)
	case rep.Prices.Profile == "OpenRouter":
		fmt.Fprintf(w, "Frontier: %s on OpenRouter at %s in and %s out per 1M tokens, the median of its zero-retention providers now (an estimate; `vramless status` shows what the key spent).\n",
			rep.Prices.Fallback, money(&rep.Prices.InPer1M), money(&rep.Prices.OutPer1M))
	default:
		fmt.Fprintf(w, "Frontier: %s on Bedrock at %s in and %s out per 1M tokens.\n", rep.Prices.Fallback,
			money(&rep.Prices.InPer1M), money(&rep.Prices.OutPer1M))
	}
	if h := rep.Prices.Hybrid; h != nil || rep.Total.HybridRequests > 0 {
		writeHybridCost(w, rep)
	}
	if rep.IdleTail != nil && rep.IdleTail.Hours > 0 {
		fmt.Fprintf(w, "Idle tail: %.2f h, %s of the GPU's time ran with no session active (mostly the idle timeout before it turned off); it is in no session's share.\n",
			rep.IdleTail.Hours, money(&rep.IdleTail.CostUSD))
	}
	if rep.GPU.Hours == 0 {
		fmt.Fprintln(w, "GPU: no instance time recorded.")
	} else {
		fmt.Fprintf(w, "GPU: %.2f h, %s", rep.GPU.Hours, money(&rep.GPU.CostUSD))
		if rep.GPU.UnpricedHours > 0 {
			fmt.Fprintf(w, " (%.2f h have no Spot price and aren't in it)", rep.GPU.UnpricedHours)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "Total: %s\n", money(rep.TotalCostUSD))
	if f := rep.Fixed; f != nil {
		fmt.Fprintln(w, fixedLine(*f))
		fmt.Fprintf(w, "Total with fixed: %s\n", money(f.TotalWithFixedUSD))
	}
	for _, warn := range rep.Warnings {
		fmt.Fprintf(w, "Warning: %s\n", warn)
	}
	return nil
}

// hasGPUShares reports whether the groups carry their share of the GPU's time.
func hasGPUShares(rep meter.Report) bool {
	return len(rep.Groups) > 0 && rep.Groups[0].GPU != nil
}

// writeHybridCost says what the plan agent's requests cost (Phase 10B),
// apart from the fallback's: they are in FRONTIER COST too.
func writeHybridCost(w io.Writer, rep meter.Report) {
	t := rep.Total
	fmt.Fprintf(w, "Hybrid: %d plan agent request(s), %d prompt and %d completion tokens, %s", t.HybridRequests,
		t.HybridPromptTokens, t.HybridCompletionTokens, money(t.HybridCostUSD))
	switch h := rep.Prices.Hybrid; {
	case h == nil:
		fmt.Fprintln(w, " (hybrid mode is off now).")
	case h.Profile == "your API":
		fmt.Fprintln(w, " (your API's prices aren't known).")
	case !h.Known():
		fmt.Fprintf(w, " (no price for %s).\n", h.Fallback)
	case h.Profile == "OpenRouter":
		fmt.Fprintf(w, ", %s on OpenRouter at %s in and %s out per 1M tokens (an estimate).\n", h.Fallback, money(&h.InPer1M), money(&h.OutPer1M))
	default:
		fmt.Fprintf(w, ", %s on Bedrock at %s in and %s out per 1M tokens.\n", h.Fallback, money(&h.InPer1M), money(&h.OutPer1M))
	}
}

// money formats a dollar amount; nil is an amount that can't be known.
func money(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("$%.4f", *v)
}

// writeFrontierOnlyCost is the plain `cost` of a stack with no GPU: the table
// without the GPU's columns, the model's price, and the total.
func writeFrontierOnlyCost(w io.Writer, rep meter.Report) error {
	fmt.Fprintf(w, "Stack %s, %s to %s (UTC), no GPU\n\n", rep.Stack, rep.Since.Format("2006-01-02 15:04"), rep.Until.Format("2006-01-02 15:04"))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	row := func(key string, t meter.Totals) {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%s\t\n", key, t.Requests, t.Failed, t.PromptTokens, t.CompletionTokens, money(t.FrontierCostUSD))
	}
	label := "GROUP"
	if rep.By != meter.ByNone {
		label = strings.ToUpper(string(rep.By))
	}
	fmt.Fprintf(tw, "%s\tREQUESTS\tFAILED\tPROMPT TOK\tCOMPLETION TOK\tCOST\t\n", label)
	for _, g := range rep.Groups {
		row(g.Key, g.Totals)
	}
	row("total", rep.Total)
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(w)
	switch p := rep.Prices; {
	case p.Profile == "your API":
		fmt.Fprintln(w, "Model: Vramless doesn't know your API's prices, so token costs are unknown; your provider's bill has them.")
	case !p.Known():
		fmt.Fprintf(w, "Model: no price is known for %s, so token costs are unknown.\n", p.Fallback)
	case p.Profile == "OpenRouter":
		fmt.Fprintf(w, "Model: %s on OpenRouter at %s in and %s out per 1M tokens, the median of its zero-retention providers now (an estimate).\n", p.Fallback, money(&p.InPer1M), money(&p.OutPer1M))
	default:
		fmt.Fprintf(w, "Model: %s on Bedrock at %s in and %s out per 1M tokens.\n", p.Fallback, money(&p.InPer1M), money(&p.OutPer1M))
	}
	fmt.Fprintf(w, "Total: %s\n", money(rep.Total.FrontierCostUSD))
	for _, warn := range rep.Warnings {
		fmt.Fprintf(w, "Warning: %s\n", warn)
	}
	return nil
}
