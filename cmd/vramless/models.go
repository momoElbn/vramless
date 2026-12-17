package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/pricing"
)

// catalogLoader returns the model catalog; models.Load in the binary.
type catalogLoader func() (*catalog.Catalog, error)

// scoresLoader returns the newest committed frontier scores, or nil;
// results.NewestFrontier in the binary.
type scoresLoader func() (*results.Frontier, error)

func newModelsCmd(load catalogLoader, scores scoresLoader, coding codingLoader, env cloudEnv) *cobra.Command {
	var (
		stack, provider, sortBy string
		asJSON                  bool
	)
	cmd := &cobra.Command{
		Use:   "models",
		Short: "Show the GPU, budget and frontier models a stack can use",
		Long: `Show the models a stack can use, in three boxes:

Regular   the models that run on the stack's GPU, with the GPU's instance types,
          their context and the Spot price an hour now
Budget    the budget model (vramless up --budget), the same way
Frontier  the frontier models through the stack's provider (OpenRouter or
          Bedrock; --provider shows the other), one of which answers while the
          GPU is off or busy (--fallback): open weights or not, a coding bar,
          a general score, a cost level, and the price per 1M tokens

The coding bar is Epoch AI's MirrorCode (0–100), and the general score the
Artificial Analysis Intelligence Index, from the newest results of
bench/frontier that this release has. The cost level ranks the models shown
from low to high by the price of a typical request: your last 30 days' mix of
input and output tokens, or 1M of each. It compares them; it isn't a budget.

On OpenRouter, prices are the median of the zero-retention providers that
serve the model with tool calls, read from OpenRouter now (free). On Bedrock
they are the catalog's, through the stack's routing, and the box adds the
Regions requests may be processed in and the quotas. It reads AWS (Spot
prices, inference profiles, quotas) and changes nothing; without AWS
credentials those are left out.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !slices.Contains([]string{sortDefault, sortCoding, sortCost}, sortBy) {
				return fmt.Errorf("--sort %s: use coding or cost", sortBy)
			}
			return runModels(cmd.Context(), cmd.OutOrStdout(), load, scores, coding, env, modelsOptions{stack: stack, provider: provider, sort: sortBy, json: asJSON})
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "the stack whose region and routing to show (default: VRAMLESS_STACK, else dev)")
	cmd.Flags().StringVar(&provider, "provider", "", "show the frontier models through openrouter or bedrock (default: the stack's provider)")
	cmd.Flags().StringVar(&sortBy, "sort", sortDefault, "order the frontier models by coding (best first) or cost (cheapest first)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the rows as JSON")
	cmd.AddCommand(newModelsListCmd(load))
	return cmd
}

// modelsView is what `vramless models` shows; --json prints it.
type modelsView struct {
	Stack    string `json:"stack"`
	Region   string `json:"region"`
	Routing  string `json:"routing"`
	Fallback string `json:"fallback"`
	// Provider is where the Frontier box's models are reached: openrouter
	// or bedrock.
	Provider string `json:"provider"`
	// OpenRouterPrices is false when OpenRouter's prices couldn't be read.
	OpenRouterPrices bool `json:"openrouter_prices,omitempty"`
	// AWS is false when AWS couldn't be read: Spot prices, Regions and
	// quotas are then left out.
	AWS      bool          `json:"aws"`
	Regular  []gpuRow      `json:"regular"`
	Budget   []gpuRow      `json:"budget"`
	Frontier []frontierRow `json:"frontier"`
	// Scores says where the coding scores come from; nil when this release
	// has none.
	Scores *scoreSource `json:"scores"`
	// Coding says where the coding scores come from; nil when this release
	// has none.
	Coding *codingSource `json:"coding"`
	// CostBasis is what the cost levels compare.
	CostBasis costBasis `json:"cost_basis"`
}

type modelsOptions struct {
	stack, provider, sort string
	json                  bool
}

type gpuRow struct {
	ID            string   `json:"id"`
	Enabled       bool     `json:"enabled"`
	InstanceTypes []string `json:"instance_types"`
	Context       int      `json:"context"` // 0: not measured yet
	// SpotLow and SpotHigh are USD an hour now; nil when unknown.
	SpotLow  *float64 `json:"spot_low"`
	SpotHigh *float64 `json:"spot_high"`
}

type frontierRow struct {
	Name        string `json:"name"` // the catalog's, such as kimi-k3.1
	Title       string `json:"title"`
	Default     bool   `json:"default"`
	OpenWeights bool   `json:"open_weights"`
	// Score is the Artificial Analysis Intelligence Index, a general score;
	// nil when unscored.
	Score *float64 `json:"score"`
	// Coding is Epoch AI's MirrorCode score, 0–100; nil when unscored.
	Coding        *float64 `json:"coding"`
	CodingVersion string   `json:"coding_version,omitempty"`
	// Cost is the model's third by the price of a typical request: low,
	// medium or high; empty when its prices aren't known.
	Cost string `json:"cost_level"`
	// OpenRouter is OpenRouter's ID for the model; Endpoints how many
	// zero-retention providers serve it with tool calls (OpenRouter only).
	OpenRouter string `json:"openrouter_id,omitempty"`
	Endpoints  int    `json:"zdr_endpoints,omitempty"`
	// Profile is the inference profile the stack's routing picks, or the
	// model ID of a model called on demand; empty when it can't reach the
	// model.
	Profile string `json:"profile"`
	// OnDemand is the one Region a model called on demand runs in.
	OnDemand  string  `json:"on_demand_region,omitempty"`
	Backup    bool    `json:"backup,omitempty"`
	InPer1M   float64 `json:"price_in_per_1m"`
	OutPer1M  float64 `json:"price_out_per_1m"`
	PriceDate string  `json:"price_date"`
	// Regions are where its requests may be processed; with AnyRegion
	// (a global profile) any Region worldwide, Regions only those named.
	Regions    []string `json:"regions"`
	AnyRegion  bool     `json:"any_region"`
	QuotaZero  *bool    `json:"quota_zero"` // nil when not read
	QuotaCode  string   `json:"quota_code"`
	NoRouteWhy string   `json:"no_route,omitempty"`
}

type scoreSource struct {
	Source  string `json:"source"`
	Index   string `json:"index"`
	Version string `json:"version"`
	Date    string `json:"date"`
	URL     string `json:"url"`
}

func runModels(ctx context.Context, out io.Writer, load catalogLoader, scores scoresLoader, coding codingLoader, env cloudEnv, o modelsOptions) error {
	stackFlag := o.stack
	cat, err := load()
	if err != nil {
		return err
	}
	ref, err := env.loadStack(stackFlag)
	if errors.Is(err, config.ErrStackNotFound) {
		ref.name, ref.stack, err = env.stackName(stackFlag), config.Defaults(), nil
	}
	if err != nil {
		return err
	}
	stack := ref.stack
	if _, api := ref.cfg.APIs[stack.Fallback]; api || stack.Fallback == config.FallbackOff || stack.Fallback == "" {
		stack.Fallback = cat.DefaultFallback()
	}
	provider, err := frontierProvider(o.provider, stack)
	if err != nil {
		return err
	}
	v := modelsView{Stack: ref.name, Region: stack.Region, Routing: string(stack.Routing), Fallback: ref.stack.Fallback, Provider: string(provider)}

	clients, err := env.aws(ctx, stack.Region)
	if err == nil && clients.Credentials != nil {
		_, err = clients.Credentials.Retrieve(ctx)
	}
	v.AWS = err == nil

	for _, m := range cat.Models {
		row := gpuRow{ID: m.ID, Enabled: m.Enabled(), InstanceTypes: cat.GPUProfiles[m.GPUProfile].InstanceTypes, Context: m.Context}
		if v.AWS && m.Enabled() {
			if p, err := pricing.Now(ctx, clients, row.InstanceTypes); err == nil && p.SpotHigh > 0 {
				row.SpotLow, row.SpotHigh = &p.SpotLow, &p.SpotHigh
			}
		}
		if m.ID == budgetModel {
			v.Budget = append(v.Budget, row)
		} else {
			v.Regular = append(v.Regular, row)
		}
	}

	sc, err := scores()
	if err != nil {
		return err
	}
	if sc != nil {
		v.Scores = &scoreSource{Source: sc.Source, Index: sc.Index, Version: sc.Version, Date: sc.Date, URL: sc.URL}
	}
	var cs *results.Coding
	if coding != nil {
		if cs, err = coding(); err != nil {
			return err
		}
	}
	if cs != nil {
		v.Coding = &codingSource{Source: cs.Source, Benchmark: cs.Benchmark, License: cs.License, Date: cs.Date, URL: cs.URL}
	}
	def := cat.DefaultFallback()
	var offered []string
	for _, n := range slices.Sorted(maps.Keys(cat.Fallbacks)) {
		if fb := cat.Fallbacks[n]; (provider == config.ProviderOpenRouter && fb.OnOpenRouter()) || (provider == config.ProviderBedrock && fb.OnBedrock()) {
			offered = append(offered, n)
		}
	}
	rest := without(offered, def)
	slices.SortStableFunc(rest, func(a, b string) int { return strings.Compare(cat.Fallbacks[a].Name, cat.Fallbacks[b].Name) })
	names := rest
	if slices.Contains(offered, def) {
		names = append([]string{def}, rest...)
	}
	v.Frontier = make([]frontierRow, len(names))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3) // Bedrock's control plane throttles a burst
	for i, name := range names {
		fb := cat.Fallbacks[name]
		row := frontierRow{Name: name, Title: fb.Name, Default: name == def, OpenWeights: fb.OpenWeights, PriceDate: fb.PriceDate}
		if sc != nil {
			row.Score = sc.Models[name].Score
		}
		if cs != nil {
			row.Coding, row.CodingVersion = cs.Models[name].Score, cs.Models[name].Version
		}
		if provider == config.ProviderOpenRouter {
			row.OpenRouter, row.PriceDate = fb.OpenRouter, ""
			v.Frontier[i] = row
			continue
		}
		s := stack
		s.Fallback = name
		_, route, err := frontierRoute(cat, s)
		if err != nil {
			row.NoRouteWhy = fmt.Sprintf("no %s profile", catalog.Country(stack.Region))
			v.Frontier[i] = row
			continue
		}
		row.Profile, row.InPer1M, row.OutPer1M, row.QuotaCode = route.ProfileID, route.Prices.In, route.Prices.Out, route.QuotaCode
		row.Backup = fb.Backup
		if route.Region != "" {
			// It runs in that Region only. Its quota is read there, and
			// isn't shown.
			row.OnDemand, row.Regions, row.QuotaCode = route.Region, []string{route.Region}, ""
		}
		v.Frontier[i] = row
		if v.AWS && route.Region == "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				r := &v.Frontier[i]
				if rs, anywhere, err := awsx.ProfileRegions(ctx, clients, route.ProfileID); err == nil {
					r.Regions, r.AnyRegion = rs, anywhere
				}
				if route.QuotaCode != "" {
					q := awsx.BedrockQuotaCheck(ctx, clients, fb.Name, route.QuotaCode)
					if q.Problem == "" || !q.Warning {
						zero := q.Problem != ""
						r.QuotaZero = &zero
					}
				}
			}()
		}
	}
	wg.Wait()
	if provider == config.ProviderOpenRouter {
		v.OpenRouterPrices = openRouterPrices(ctx, env.frontier.openRouter, v.Frontier)
	}
	v.CostBasis = tokenMix(ctx, env, ref.name)
	setCostLevels(v.Frontier, v.CostBasis)
	sortFrontier(v.Frontier, o.sort, v.CostBasis)

	if o.json {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	writeModelBoxes(env, out, v, cat)
	return nil
}

func writeModelBoxes(env cloudEnv, out io.Writer, v modelsView, cat *catalog.Catalog) {
	u := env.output(out)
	routing := v.Routing
	fmt.Fprintf(out, "Stack %s · %s · routing %s\n\n", v.Stack, v.Region, routing)
	gpuLines := func(rows []gpuRow) []string {
		lines := tableLines(func(tab io.Writer) {
			fmt.Fprintln(tab, "MODEL\tGPU\tCONTEXT\tSPOT NOW")
			for _, r := range rows {
				ctx := "not measured"
				if r.Context > 0 {
					ctx = thousands(r.Context)
				}
				spot := "-"
				switch {
				case !r.Enabled:
					spot = "not deployable yet"
				case r.SpotHigh != nil:
					spot = moneyRange(*r.SpotLow, *r.SpotHigh) + " an hour"
				}
				fmt.Fprintf(tab, "%s\t%s\t%s\t%s\n", r.ID, strings.Join(r.InstanceTypes, ", "), ctx, spot)
			}
		})
		if !v.AWS {
			lines = append(lines, "", u.Dim("No Spot prices: AWS couldn't be read (check AWS_PROFILE)."))
		}
		return lines
	}
	u.Box("Regular", gpuLines(v.Regular)...)
	fmt.Fprintln(out)
	u.Box("Budget", gpuLines(v.Budget)...)
	fmt.Fprintln(out)

	utf8 := u.Env().UTF8
	row := func(r frontierRow) (mark, weights, price string) {
		mark, weights, price = " ", "closed", "-"
		if r.Default {
			mark = "*"
		}
		if r.OpenWeights {
			weights = "open"
		}
		if r.InPer1M > 0 {
			price = perMillion(r.InPer1M) + " / " + perMillion(r.OutPer1M)
		}
		return mark, weights, price
	}
	aa := func(r frontierRow) string {
		if r.Score == nil {
			return "-"
		}
		return fmt.Sprintf("%g", *r.Score)
	}
	var lines []string
	if v.Provider == string(config.ProviderOpenRouter) {
		lines = tableLines(func(tab io.Writer) {
			fmt.Fprintln(tab, "  MODEL\tWEIGHTS\tCODING\tAA\tCOST\t$ IN / OUT PER 1M\tZDR PROVIDERS")
			for _, r := range v.Frontier {
				mark, weights, price := row(r)
				providers := "-"
				if r.Endpoints > 0 {
					providers = fmt.Sprint(r.Endpoints)
				}
				fmt.Fprintf(tab, "%s %s (%s)\t%s\t%s\t%s\t%s\t%s\t%s\n", mark, r.Title, r.Name, weights, codingBar(r.Coding, utf8), aa(r), costMark(r.Cost, utf8), price, providers)
			}
		})
		lines = append(lines, "", "* the default. "+codingNote(v.Coding), scoresNote(v.Scores), costNote(v.CostBasis))
		if v.OpenRouterPrices {
			lines = append(lines, "Prices: the median of OpenRouter's zero-retention providers with tool calls, read now; Vramless sends requests only to such providers.")
		} else {
			lines = append(lines, u.Dim("No prices or cost levels: OpenRouter's prices couldn't be read now."))
		}
		lines = append(lines, "OpenRouter bills you per request, from credits you buy (openrouter.ai/settings/credits).")
		u.Box("Frontier (through OpenRouter)", lines...)
		return
	}
	lines = tableLines(func(tab io.Writer) {
		fmt.Fprintln(tab, "  MODEL\tWEIGHTS\tCODING\tAA\tCOST\t$ IN / OUT PER 1M\tVIA\tPROCESSED IN\t")
		for _, r := range v.Frontier {
			mark, weights, price := row(r)
			via, where, quota := "-", "", ""
			if r.OnDemand != "" {
				via, where = "on demand", r.OnDemand+" only"
			} else if r.Profile != "" {
				via = strings.SplitN(r.Profile, ".", 2)[0]
				where = countries(r.Regions, r.AnyRegion, v.AWS)
			} else {
				where = r.NoRouteWhy
			}
			if r.QuotaZero != nil && *r.QuotaZero {
				quota = "needs a quota increase"
			}
			if r.Backup {
				quota = strings.TrimPrefix(quota+", a backup", ", ")
			}
			fmt.Fprintf(tab, "%s %s (%s)\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", mark, r.Title, r.Name, weights, codingBar(r.Coding, utf8), aa(r), costMark(r.Cost, utf8), price, via, where, quota)
		}
	})
	lines = append(lines, "", "* the default. "+codingNote(v.Coding), scoresNote(v.Scores), costNote(v.CostBasis))
	lines = append(lines, "A backup answers when the fallback is busy, if the stack lists it under backups (vramless init --backups).")
	lines = append(lines, fmt.Sprintf("Prices: Bedrock's Standard tier through the stack's routing (%s), read %s.", routing, newestPriceDate(cat)))
	lines = append(lines, "Bedrock doesn't use the requests to train any model or share them with the model's maker.")
	if !v.AWS {
		lines = append(lines, u.Dim("No Regions or quotas: AWS couldn't be read (check AWS_PROFILE)."))
	}
	u.Box("Frontier (on Bedrock)", lines...)
}

// tableLines lines up the tab-separated rows write writes.
func tableLines(write func(w io.Writer)) []string {
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	write(tw)
	_ = tw.Flush()
	var lines []string
	for l := range strings.SplitSeq(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		lines = append(lines, strings.TrimRight(l, " "))
	}
	return lines
}

// countries are the countries of Regions: ca-central-1 and ca-west-1 are
// CA. A global profile may use any Region; a profile that couldn't be read
// is "unknown", and "-" without AWS.
func countries(regions []string, anywhere, aws bool) string {
	switch {
	case anywhere:
		return "any Region"
	case len(regions) == 0 && aws:
		return "unknown" // the profile couldn't be read: never guess
	case len(regions) == 0:
		return "-"
	}
	var cs []string
	for _, r := range regions {
		c := strings.ToUpper(string(catalog.Country(r)))
		if !slices.Contains(cs, c) {
			cs = append(cs, c)
		}
	}
	return strings.Join(cs, ", ")
}

func scoresNote(s *scoreSource) string {
	if s == nil {
		return "AA: no score yet (bench/frontier hasn't been run for this release)."
	}
	return fmt.Sprintf("AA: %s's %s v%s, read %s (artificialanalysis.ai); a general score, not a coding one.", s.Source, s.Index, s.Version, s.Date)
}

func newestPriceDate(c *catalog.Catalog) string {
	newest := ""
	for _, f := range c.Fallbacks {
		newest = max(newest, f.PriceDate)
	}
	return newest
}

func newModelsListCmd(load catalogLoader) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the models in the catalog",
		Long: `List the models in the catalog.

STATUS is stable once a model has passed the evals, otherwise candidate.
PROFILE is the hardware profile it runs on. ENABLED is yes once the model's
weights revision and engine image are both pinned, so it can be deployed.
FALLBACK is the frontier model on Bedrock used while the GPU is cold, or "-"
for none.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := load()
			if err != nil {
				return err
			}
			return writeModels(cmd.OutOrStdout(), c)
		},
	}
}

func writeModels(w io.Writer, c *catalog.Catalog) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tPROFILE\tENABLED\tFALLBACK")
	for _, m := range c.Models {
		enabled := "no"
		if m.Enabled() {
			enabled = "yes"
		}
		fallback := m.FallbackName()
		if fallback == "" {
			fallback = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", m.ID, m.Status, m.GPUProfile, enabled, fallback)
	}
	return tw.Flush()
}
