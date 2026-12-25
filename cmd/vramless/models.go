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
	"github.com/momoElbn/vramless/internal/version"
)

// catalogLoader returns the model catalog; models.Load in the binary.
type catalogLoader func() (*catalog.Catalog, error)

func newModelsCmd(load catalogLoader, scores codingLoader, env cloudEnv) *cobra.Command {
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
Budget    the budget tier's model (vramless up --tier budget), the same way
Frontier  the frontier models through the stack's provider (OpenRouter or
          Bedrock; --provider shows the other), one of which answers while the
          GPU is off or busy (--fallback): whether a new AWS account can call
          it as it is (green) or needs a request to AWS first (red), open
          weights or not, a coding score, a cost level, and the price per 1M
          tokens

TOK/S is how fast a GPU model answers, in tokens a second, as measured on its
GPU: one person, a short prompt. "code" is its speed writing code, and "x8"
each person's when 8 ask at once in conversations of 100,000 tokens. Answers
get slower as the context fills.

Terminal-Bench 4.1 (AA) is the coding score: the share of the benchmark's
tasks, real work in a terminal, that the model finished on its own when
Artificial Analysis (AA) ran it, at the model's best reasoning setting. "not
tested" means it hasn't been run. For the GPU models it is the score of the
model as released; Vramless runs compressed builds, which may do a little
worse. The numbers are the newest this release has.

The cost level is the price of a typical request (your last 30 days' mix of
input and output tokens, or 1M of each) as a multiple of the cheapest model
shown (on Bedrock, the cheapest that works on a new account): low under 2x,
medium under 5x, high from 5x. It compares the models; it isn't a budget.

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
			return runModels(cmd.Context(), cmd.OutOrStdout(), load, scores, env, modelsOptions{stack: stack, provider: provider, sort: sortBy, json: asJSON})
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
	Budget   []gpuRow      `json:"budget"`
	Premium  []gpuRow      `json:"premium"`
	Team     []gpuRow      `json:"team"`
	Frontier []frontierRow `json:"frontier"`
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
	// Speed is the measured output speed; nil when not measured.
	Speed *catalog.Speed `json:"speed"`
	// SpotLow and SpotHigh are USD an hour now; nil when unknown.
	SpotLow  *float64 `json:"spot_low"`
	SpotHigh *float64 `json:"spot_high"`
	// Coding is the coding score, 0–100, of the model as its maker released
	// it, not of the compressed build served; nil when unscored.
	Coding        *float64 `json:"coding"`
	CodingVersion string   `json:"coding_version,omitempty"`
}

type frontierRow struct {
	Name        string `json:"name"` // the catalog's, such as kimi-k3.1
	Title       string `json:"title"`
	Default     bool   `json:"default"`
	OpenWeights bool   `json:"open_weights"`
	// OutOfBox: a new account calls it without a request to AWS (the
	// catalog's out_of_box_checked), and this account's quota isn't 0.
	OutOfBox bool `json:"out_of_box"`
	// Coding is the coding score, 0–100; nil when unscored.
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
	OnDemand string `json:"on_demand_region,omitempty"`
	// CallIn is the Bedrock Region it is called in, when not the stack's.
	CallIn    string  `json:"call_in,omitempty"`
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

func runModels(ctx context.Context, out io.Writer, load catalogLoader, loadCoding codingLoader, env cloudEnv, o modelsOptions) error {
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

	var coding map[string]results.CodingScore // by family or fallback name; nil without scores
	if loadCoding != nil {
		cs, err := loadCoding()
		if err != nil {
			return err
		}
		if cs != nil {
			coding = cs.Models
			v.Coding = &codingSource{Source: cs.Source, Benchmark: cs.Benchmark, License: cs.License, Date: cs.Date, URL: cs.URL}
		}
	}

	for _, m := range cat.Models {
		row := gpuRow{ID: m.ID, Enabled: m.Enabled(), InstanceTypes: m.InstanceTypes, Context: m.Context, Speed: m.Speed}
		row.Coding, row.CodingVersion = coding[m.Family].Score, coding[m.Family].Version
		if v.AWS && m.Enabled() {
			if p, err := pricing.Now(ctx, clients, row.InstanceTypes); err == nil && p.SpotHigh > 0 {
				row.SpotLow, row.SpotHigh = &p.SpotLow, &p.SpotHigh
			}
		}
		switch m.Tier {
		case catalog.TierBudget:
			v.Budget = append(v.Budget, row)
		case catalog.TierPremium:
			v.Premium = append(v.Premium, row)
		case catalog.TierTeam:
			v.Team = append(v.Team, row)
		}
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
		row := frontierRow{Name: name, Title: fb.Name, Default: name == def, OpenWeights: fb.OpenWeights, PriceDate: fb.PriceDate, OutOfBox: fb.OutOfBox()}
		row.Coding, row.CodingVersion = coding[name].Score, coding[name].Version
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
		row.Backup = fb.Backup > 0
		row.CallIn = route.Region
		if route.OnDemand {
			row.OnDemand, row.Regions = route.Region, []string{route.Region} // it runs there only
		}
		v.Frontier[i] = row
		if v.AWS {
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				r := &v.Frontier[i]
				at := clients.In(route.Region) // Bedrock is called there
				if !route.OnDemand {           // a model on demand has no profile to read
					if rs, anywhere, err := awsx.ProfileRegions(ctx, at, route.ProfileID); err == nil {
						r.Regions, r.AnyRegion = rs, anywhere
					}
				}
				if route.QuotaCode != "" {
					q := awsx.BedrockQuotaCheck(ctx, at, fb.Name, route.QuotaCode)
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
	u.Headline(version.Get().Short())
	routing := v.Routing
	fmt.Fprintf(out, "Stack %s · %s · routing %s\n\n", v.Stack, v.Region, routing)
	utf8 := u.Env().UTF8
	gpuLines := func(rows []gpuRow) []string {
		lines := tableLines(func(tab io.Writer) {
			fmt.Fprintln(tab, "MODEL\tTOK/S\tGPU\tCONTEXT\tTerminal-Bench 4.1 (AA)\tSPOT NOW")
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
				fmt.Fprintf(tab, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, speedCell(r.Speed), strings.Join(r.InstanceTypes, ", "), ctx, codingBar(r.Coding, utf8), spot)
			}
		})
		for i, r := range rows { // greyed after the layout, which counts bytes
			if cell := speedCell(r.Speed); cell != "-" {
				lines[i+1] = strings.Replace(lines[i+1], "  "+cell+"  ", "  "+u.Dim(cell)+"  ", 1)
			}
		}
		if !v.AWS {
			lines = append(lines, "", u.Dim("No Spot prices: AWS couldn't be read (check AWS_PROFILE)."))
		}
		return lines
	}
	for _, box := range []struct {
		name string
		rows []gpuRow
	}{{"Budget", v.Budget}, {"Premium", v.Premium}, {"Team", v.Team}} {
		if len(box.rows) > 0 {
			u.Box(box.name, gpuLines(box.rows)...)
			fmt.Fprintln(out)
		}
	}
	fmt.Fprintln(out, u.Dim("TOK/S is the measured speed of one person's answer to a short prompt; \"code\" when it writes code, \"x8\" each for 8 people at once."))
	if v.Coding != nil {
		fmt.Fprintf(out, "%s\n\n", u.Dim("Terminal-Bench scores are of the models as released; Vramless runs compressed builds of them."))
	}

	row := func(r frontierRow) (model, weights, price string) {
		model, weights, price = fmt.Sprintf("%s (%s)", r.Title, r.Name), "closed", "-"
		if r.Default {
			model = fmt.Sprintf("%s (%s, default)", r.Title, r.Name)
		}
		if r.OpenWeights {
			weights = "open"
		}
		if r.InPer1M > 0 {
			price = perMillion(r.InPer1M) + " / " + perMillion(r.OutPer1M)
		}
		return model, weights, price
	}
	// sources is the box's last line: where the scores and prices come from.
	sources := func(prices string) string {
		var parts []string
		if v.Coding != nil {
			parts = append(parts, fmt.Sprintf("%s by %s (coding) %s", v.Coding.Benchmark, v.Coding.Source, v.Coding.Date))
		}
		if prices != "" {
			parts = append(parts, prices)
		}
		return "Sources: " + strings.Join(parts, " · ")
	}
	var lines []string
	if v.Provider == string(config.ProviderOpenRouter) {
		lines = tableLines(func(tab io.Writer) {
			fmt.Fprintln(tab, "MODEL\tWEIGHTS\tTerminal-Bench 4.1 (AA)\tCOST\t$ IN / OUT PER 1M\tZDR PROVIDERS")
			for _, r := range v.Frontier {
				model, weights, price := row(r)
				providers := "-"
				if r.Endpoints > 0 {
					providers = fmt.Sprint(r.Endpoints)
				}
				fmt.Fprintf(tab, "%s\t%s\t%s\t%s\t%s\t%s\n", model, weights, codingBar(r.Coding, utf8), costMark(r.Cost, utf8), price, providers)
			}
		})
		lines = append(lines, "")
		if v.OpenRouterPrices {
			lines = append(lines, sources("OpenRouter's zero-retention providers, now"))
		} else {
			lines = append(lines, sources(""), u.Dim("No prices or cost levels: OpenRouter's prices couldn't be read now."))
		}
		u.Box("Frontier (through OpenRouter)", lines...)
		return
	}
	// Each row starts with its circle, which a terminal draws two cells
	// wide: the table is laid out with a one-cell stand-in, and the header
	// gets the cell back.
	green, red := "🟢", "🔴"
	if !utf8 {
		green, red = "ok", "no"
	}
	lines = tableLines(func(tab io.Writer) {
		fmt.Fprintln(tab, "  MODEL\tWEIGHTS\tTerminal-Bench 4.1 (AA)\tCOST\t$ IN / OUT PER 1M\tVIA\tPROCESSED IN\t")
		for _, r := range v.Frontier {
			model, weights, price := row(r)
			via, where, note := "-", "", ""
			if r.OnDemand != "" {
				via, where = "on demand", r.OnDemand+" only"
			} else if r.Profile != "" {
				via = strings.SplitN(r.Profile, ".", 2)[0]
				where = countries(r.Regions, r.AnyRegion, v.AWS)
			} else {
				where = r.NoRouteWhy
			}
			switch {
			case r.QuotaZero != nil && *r.QuotaZero:
				note = "needs a quota increase"
			case !r.OutOfBox:
				note = "needs a request to AWS"
			}
			if r.Backup {
				note = strings.TrimPrefix(note+", a backup", ", ")
			}
			fmt.Fprintf(tab, "%s %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", circleStandIn(r.ready()), model, weights,
				codingBar(r.Coding, utf8), costMark(r.Cost, utf8), price, via, where, note)
		}
	})
	for i, l := range lines {
		switch {
		case i == 0:
			l = " " + l
		case strings.HasPrefix(l, standInGreen):
			l = green + strings.TrimPrefix(l, standInGreen)
		case strings.HasPrefix(l, standInRed):
			l = red + strings.TrimPrefix(l, standInRed)
		}
		lines[i] = l
	}
	lines = append(lines, "",
		green+" works on a new AWS account as it is",
		red+" needs a request to AWS first (a quota increase or a form)",
		sources("Bedrock prices "+newestPriceDate(cat)))
	if !v.AWS {
		lines = append(lines, u.Dim("No Regions or quotas: AWS couldn't be read (check AWS_PROFILE)."))
	}
	u.Box("Frontier (on Bedrock)", lines...)
}

// The one-cell stand-ins of the circles while the table is laid out.
const (
	standInGreen = "\x01"
	standInRed   = "\x02"
)

func circleStandIn(ready bool) string {
	if ready {
		return standInGreen
	}
	return standInRed
}

// ready: a new account calls the model as it is, this account's quota for
// it isn't 0, and the stack's routing reaches it.
func (r frontierRow) ready() bool {
	return r.OutOfBox && (r.QuotaZero == nil || !*r.QuotaZero) && r.NoRouteWhy == ""
}

// speedCell is a model's measured speed in the TOK/S column.
func speedCell(s *catalog.Speed) string {
	switch {
	case s == nil:
		return "-"
	case s.CodeTokensPerS > 0:
		return fmt.Sprintf("%.0f, %.0f code", s.TokensPerS, s.CodeTokensPerS)
	case s.EightPeopleTokensPerS > 0:
		return fmt.Sprintf("%.0f, %.0f x8", s.TokensPerS, s.EightPeopleTokensPerS)
	}
	return fmt.Sprintf("%.0f", s.TokensPerS)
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
	fmt.Fprintln(tw, "ID\tSTATUS\tTIER\tENABLED\tFALLBACK")
	for _, m := range c.Models {
		enabled := "no"
		if m.Enabled() {
			enabled = "yes"
		}
		fallback := m.FallbackName()
		if fallback == "" {
			fallback = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", m.ID, m.Status, m.Tier, enabled, fallback)
	}
	return tw.Flush()
}
