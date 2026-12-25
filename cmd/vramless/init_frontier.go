package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

// Workflows: what frontier models do for the stack (docs/decisions.md, D18, D20).
const (
	workFallback = "fallback" // answer while the GPU starts, drains or is full
	workBoth     = "both"     // that, and opencode's plan agent
	workHybrid   = "hybrid"   // opencode's plan agent only
	workNone     = "none"     // everything on the GPU
)

// Provider choices: where the frontier models are reached.
const (
	choiceOpenRouter = string(config.ProviderOpenRouter)
	choiceBedrock    = string(config.ProviderBedrock)
	choiceAPI        = "api" // the person's own OpenAI-compatible API
)

// frontierEnv is what the frontier questions reach outside the process.
type frontierEnv struct {
	// browser opens a URL; nil when there is none (an SSH session, a server
	// without a display), and the person pastes OpenRouter's code instead.
	browser func(url string) error
	// openRouter reaches OpenRouter; tests point it at a fake.
	openRouter openrouter.Client
	// apiHTTP checks the person's own API; nil means a default client.
	apiHTTP *http.Client
}

func realFrontierEnv(goos string, getenv func(string) string) frontierEnv {
	return frontierEnv{browser: systemBrowser(goos, getenv)}
}

// systemBrowser opens URLs with the system's browser, or is nil when there
// is none to open.
func systemBrowser(goos string, getenv func(string) string) func(string) error {
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" {
		return nil // the browser would open on another machine, or not at all
	}
	var name string
	var args []string // before the URL
	switch goos {
	case "darwin":
		name = "open"
	case "windows":
		// What the Start menu runs for a link: no shell, so no quoting of the URL.
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler"}
	case "linux":
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return nil
		}
		name = "xdg-open"
	default:
		return nil
	}
	return func(url string) error {
		// The browser outlives the request that opened it.
		cmd := exec.CommandContext(context.Background(), name, append(args, url)...) //nolint:gosec // G204: name is one of the fixed openers above; the URL is its last argument
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("open the browser: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
}

// frontierPlan is what the frontier questions decided.
type frontierPlan struct {
	fallback, hybrid string
	provider         config.Provider
	// apiName is the person's own API, when they chose one; api and apiKey
	// are what to save under it.
	apiName string
	api     config.API
	apiKey  string
}

// frontierModels are the names the plan uses from the catalog: the
// fallback's and the hybrid's when they aren't the person's API.
func (p frontierPlan) frontierModels() []string {
	var out []string
	for _, n := range []string{p.fallback, p.hybrid} {
		if n != config.FallbackOff && n != p.apiName && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// chooseFrontier asks what frontier models do for the stack, where they
// are reached, and which ones, then sets up the provider: it connects
// OpenRouter, checks Bedrock, or checks the person's own API.
func chooseFrontier(ctx context.Context, in io.Reader, u *ui.UI, ask *asker, env cloudEnv, cat *catalog.Catalog, clients *awsx.Clients,
	cfg *config.Config, name string, stack config.Stack, o initOptions, terminal bool) (frontierPlan, error) {
	plan := frontierPlan{fallback: stack.Fallback, hybrid: stack.Hybrid, provider: stack.Provider}
	for _, n := range []*string{&plan.fallback, &plan.hybrid} {
		if r, ok := cat.Retired[*n]; ok {
			u.Notef("AWS retires %s from Bedrock on %s: %s takes its place", r.Name, r.EndOfLife, cat.Fallbacks[cat.DefaultFallback()].Name)
			*n = cat.DefaultFallback()
		}
	}
	if o.fallback != "" {
		plan.fallback = o.fallback
	}
	if o.hybrid != "" {
		plan.hybrid = o.hybrid
	}

	// What frontier models do.
	work := workflowOf(plan.fallback, plan.hybrid)
	if o.noGPU {
		work = workFallback // the frontier model answers everything: that is the question
		plan.hybrid = config.HybridOff
		if plan.fallback == config.FallbackOff {
			plan.fallback = config.Defaults().Fallback
		}
	} else if o.fallback == "" && o.hybrid == "" && ask.interactive {
		var err error
		if work, err = ask.selectOne("Should a frontier model help your GPU model?", workflowOptions(), work); err != nil {
			return plan, err
		}
	}
	if work == workNone {
		plan.fallback, plan.hybrid = config.FallbackOff, config.HybridOff
		return plan, nil
	}

	// Where they are reached.
	choice := string(plan.provider)
	if _, ok := cfg.APIs[plan.fallback]; ok {
		choice = choiceAPI
	}
	switch {
	case o.provider != "":
		choice = o.provider
	case ask.interactive:
		var err error
		u.Linef("")
		if choice, err = ask.selectOne("Where should frontier models run?", providerOptions(), choice); err != nil {
			return plan, err
		}
	}

	// Which ones, and the provider's setup.
	explicit := o.fallback != "" && o.fallback != config.FallbackOff || o.noGPU
	switch choice {
	case choiceAPI:
		if err := ownAPI(ctx, in, u, ask, env, clients, cat, cfg, name, stack, o, &plan); err != nil {
			return plan, err
		}
		plan.setWork(work, plan.apiName, plan.apiName)
		return plan, nil
	case choiceOpenRouter:
		plan.provider = config.ProviderOpenRouter
	case choiceBedrock:
		plan.provider = config.ProviderBedrock
		if country := catalog.Country(stack.Region); stack.Routing == catalog.RoutingCountry && !cat.OutOfBoxIn(country) &&
			!explicit && (o.hybrid == "" || o.hybrid == config.HybridOff) {
			after := "Set routing to auto in ~/.vramless/config.yaml to use one."
			if have := cat.HasProfile(country); len(have) > 0 {
				after = fmt.Sprintf("Set routing to auto in ~/.vramless/config.yaml to use one, or, once AWS has raised your quota for it, name one that runs there with --fallback: %s.", strings.Join(have, ", "))
			}
			u.Notef("routing: country keeps requests in %s, and no frontier model that works on a new account has a %s profile, so frontier models are off. %s",
				strings.ToUpper(string(country)), country, after)
			plan.fallback, plan.hybrid = config.FallbackOff, config.HybridOff
			return plan, nil
		}
		u.Detailf("Bedrock: on a new AWS account, the frontier model's limit can run out under steady use (a team, or hybrid mode all day) until AWS raises it. Its backups, other models on Bedrock with their own limits, then answer (--backups). bench/results/ has what one such account got.")
	default:
		return plan, fmt.Errorf("--provider %s: use openrouter, bedrock or api", choice)
	}
	if plan.provider == config.ProviderOpenRouter {
		connected, err := connectOpenRouter(ctx, in, u, ask, env, clients, name, o, terminal)
		if err != nil {
			return plan, err
		}
		if !connected {
			if explicit || (o.hybrid != "" && o.hybrid != config.HybridOff) {
				return plan, errors.New("OpenRouter isn't connected: run `vramless init` on a terminal to connect it, or pass the key with --key-stdin")
			}
			u.Notef("OpenRouter isn't connected, so frontier models are off for now. Run `vramless init` on a terminal to connect it.")
			plan.fallback, plan.hybrid = config.FallbackOff, config.HybridOff
			return plan, nil
		}
		u.Linef("")
		return plan, plan.pickModels(ask, cat, clients, stack, work, o)
	}
	if err := plan.pickModels(ask, cat, clients, stack, work, o); err != nil {
		return plan, err
	}
	return plan, plan.checkBedrock(ctx, u, ask, cat, clients, stack, o, terminal, explicit)
}

// chooseBackups returns the stack's backups (D22): those of --backups, none
// with off, else the catalog's backups that the stack's routing reaches.
// Only a catalog fallback on Bedrock has backups.
func chooseBackups(cat *catalog.Catalog, stack config.Stack, plan frontierPlan, flag string) ([]string, error) {
	bedrockFallback := stack.Provider == config.ProviderBedrock && stack.Fallback != config.FallbackOff && stack.Fallback != plan.apiName
	switch {
	case flag == config.FallbackOff:
		return nil, nil
	case flag == "" && !bedrockFallback:
		return nil, nil
	case flag == "":
		return defaultBackups(cat, stack), nil
	case !bedrockFallback:
		return nil, errors.New("--backups: backups answer through Bedrock when a catalog fallback is busy there; they need --provider bedrock and a catalog fallback")
	}
	var names []string
	for _, n := range strings.Split(flag, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	for _, n := range names {
		if err := retiredError(cat, n); err != nil {
			return nil, fmt.Errorf("--backups %w", err)
		}
	}
	s := stack
	s.Backups = names
	if _, err := backupRoutes(cat, s); err != nil {
		return nil, fmt.Errorf("--backups: %w", err)
	}
	return names, nil
}

// setWork sets the fallback and hybrid models for the workflow.
func (p *frontierPlan) setWork(work, fallback, hybrid string) {
	p.fallback, p.hybrid = config.FallbackOff, config.HybridOff
	if work == workFallback || work == workBoth {
		p.fallback = fallback
	}
	if work == workHybrid || work == workBoth {
		p.hybrid = hybrid
	}
}

// pickModels asks for the catalog models the workflow needs.
func (p *frontierPlan) pickModels(ask *asker, cat *catalog.Catalog, clients *awsx.Clients, stack config.Stack, work string, o initOptions) error {
	s := stack
	s.Provider = p.provider
	options := catalogOptions(cat, p.provider, clients, s)
	valid := func(v string) bool {
		return slices.ContainsFunc(options, func(o ui.Option) bool { return o.Value == v })
	}
	def := func(current string) string {
		if valid(current) {
			return current
		}
		return options[0].Value
	}
	fallback, hybrid := def(p.fallback), def(p.hybrid)
	if work == workFallback || work == workBoth {
		if o.fallback != "" {
			fallback = o.fallback
		} else {
			var err error
			question := "Which frontier model answers while the GPU is off?"
			if o.noGPU {
				question = "Which frontier model answers?"
			}
			if fallback, err = ask.selectOne(question, options, fallback); err != nil {
				return err
			}
		}
		if !valid(fallback) {
			return fmt.Errorf("--fallback %s isn't offered through %s: use %s", fallback, p.provider, optionValues(options))
		}
		hybrid = fallback
		if valid(p.hybrid) {
			hybrid = p.hybrid
		}
	}
	if work == workHybrid || work == workBoth {
		if o.hybrid != "" {
			hybrid = o.hybrid
		} else {
			var err error
			if hybrid, err = ask.selectOne("Which frontier model plans in hybrid mode?", options, hybrid); err != nil {
				return err
			}
		}
		if !valid(hybrid) {
			return fmt.Errorf("--hybrid %s isn't offered through %s: use %s", hybrid, p.provider, optionValues(options))
		}
	}
	p.setWork(work, fallback, hybrid)
	return nil
}

// checkBedrock checks the Bedrock models: the route, the quota, and, after
// asking, one billed call. A fallback that can't answer goes off unless the
// person asked for it by name.
func (p *frontierPlan) checkBedrock(ctx context.Context, u *ui.UI, ask *asker, cat *catalog.Catalog, clients *awsx.Clients,
	stack config.Stack, o initOptions, terminal, explicit bool) error {
	for _, n := range p.frontierModels() {
		s := stack
		s.Fallback = n
		fb, route, err := frontierRoute(cat, s)
		if err != nil {
			return err
		}
		u.Linef("")
		frontierStatement(ctx, u, clients, n, fb, route)
		at := clients.In(route.Region) // Bedrock is called there
		check := awsx.BedrockQuotaCheck(ctx, at, fb.Name, route.QuotaCode)
		ran := true
		if check.Problem == "" {
			if check, ran, err = bedrockProbe(ctx, u, ask, at, route.ProfileID, o.yes, terminal); err != nil {
				return err
			}
		}
		if !ran {
			continue
		}
		showChecks(u, []awsx.Check{check})
		if check.Problem == "" || explicit || n != p.fallback {
			continue
		}
		off := true
		if ask.interactive {
			if off, err = ask.p.Confirm(ctx, "Turn the fallback off for now?", true); err != nil {
				return err
			}
		}
		if off {
			p.fallback = config.FallbackOff
		}
	}
	return nil
}

func workflowOf(fallback, hybrid string) string {
	f, h := fallback != config.FallbackOff, hybrid != config.HybridOff
	switch {
	case f && h:
		return workBoth
	case h:
		return workHybrid
	case f:
		return workFallback
	}
	return workNone
}

func workflowOptions() []ui.Option {
	return []ui.Option{
		{Label: "Fallback: a frontier model answers while your GPU starts or is busy (recommended)", Value: workFallback},
		{Label: "Fallback and hybrid: also plans with a frontier model while your GPU writes the code", Value: workBoth},
		{Label: "Hybrid only: a frontier model plans, your GPU does everything else", Value: workHybrid},
		{Label: "Neither: every request waits for your GPU", Value: workNone},
	}
}

func providerOptions() []ui.Option {
	return []ui.Option{
		{Label: "Bedrock (recommended): in your own AWS account, on your AWS bill", Value: choiceBedrock},
		{Label: "OpenRouter: one key for many models; sign in with your browser, pay OpenRouter per request, only zero-retention providers", Value: choiceOpenRouter},
		{Label: "Your own API: any OpenAI-compatible endpoint, with your key", Value: choiceAPI},
	}
}

// catalogOptions are the catalog models offered through provider, the
// default first; for Bedrock each is marked when the routing can't reach it
// or its quota is 0.
func catalogOptions(cat *catalog.Catalog, provider config.Provider, clients *awsx.Clients, stack config.Stack) []ui.Option {
	if provider == config.ProviderBedrock {
		var out []ui.Option
		for _, o := range frontierOptions(context.Background(), cat, clients, stack) {
			if o.Value != config.FallbackOff && cat.Fallbacks[o.Value].OnBedrock() {
				out = append(out, o)
			}
		}
		return out
	}
	def := cat.DefaultFallback()
	names := cat.OnOpenRouter()
	if slices.Contains(names, def) {
		names = append([]string{def}, without(names, def)...)
	}
	out := make([]ui.Option, 0, len(names))
	for _, n := range names {
		fb := cat.Fallbacks[n]
		label := fb.Name + " (" + n
		if n == def {
			label += ", the default"
		}
		if fb.OpenWeights {
			label += ", open weights"
		}
		out = append(out, ui.Option{Label: label + ")", Value: n})
	}
	return out
}

func optionValues(options []ui.Option) string {
	vs := make([]string, len(options))
	for i, o := range options {
		vs[i] = o.Value
	}
	return strings.Join(vs, ", ")
}

// connectOpenRouter makes sure the stack has a working OpenRouter key in
// SSM: the one there, a key from --key-stdin, or a new one from the browser
// flow. connected is false when none could be had without a terminal.
func connectOpenRouter(ctx context.Context, in io.Reader, u *ui.UI, ask *asker, env cloudEnv, clients *awsx.Clients,
	stack string, o initOptions, terminal bool) (connected bool, err error) {
	param := awsx.OpenRouterKeyParam(stack)
	or := env.frontier.openRouter
	u.Linef("")

	if o.keyStdin {
		key, err := readKeyLine(in)
		if err != nil {
			return false, err
		}
		return true, storeOpenRouterKey(ctx, u, or, clients, param, stack, key)
	}
	if key, err := awsx.ReadSecret(ctx, clients.SSM, param); err == nil {
		info, kerr := or.Key(ctx, key)
		switch {
		case kerr == nil:
			showOpenRouterKey(u, info, "OpenRouter is connected")
			if !ask.interactive {
				return true, nil
			}
			again, err := ask.p.Confirm(ctx, "Keep this OpenRouter connection?", true)
			if err != nil || again {
				return err == nil, err
			}
		case errors.Is(kerr, openrouter.ErrUnauthorized):
			u.Notef("OpenRouter no longer accepts the stored key (revoked, or its account was closed): connect again.")
		default:
			return false, fmt.Errorf("check the stored OpenRouter key: %w", kerr)
		}
	} else if !errors.Is(err, awsx.ErrNotFound) {
		return false, err
	}
	if !terminal {
		return false, nil
	}

	u.Detailf("OpenRouter: Vramless sends frontier requests to OpenRouter with your own key, and asks for providers that keep nothing.")
	u.Notef("You need an OpenRouter account with credits (%s). Your browser opens to authorize Vramless; you can set a spending cap for the key there.", openrouter.CreditsURL)
	u.Notef("Turn on \"ZDR endpoints only\" at %s too: Vramless asks for zero retention on every request, and this makes it the account's rule.", openrouter.PrivacyURL)
	browser := env.frontier.browser
	if o.noBrowser {
		browser = nil
	}
	key, err := or.Connect(ctx, openrouter.ConnectOptions{
		Label: "vramless-" + stack,
		Limit: o.spendingCap,
		Open:  browser,
		Show: func(url string) {
			if browser != nil {
				u.Notef("If the browser didn't open, go to:\n  %s", url)
				return
			}
			u.Notef("Open this page in a browser, authorize Vramless, and paste the code it shows:\n  %s", url)
		},
		PasteCode: func(ctx context.Context) (string, error) {
			return ask.p.Input(ctx, "The code OpenRouter shows", "", func(s string) error {
				if strings.TrimSpace(s) == "" {
					return errors.New("paste the code from the page")
				}
				return nil
			})
		},
	})
	if err != nil {
		return false, err
	}
	return true, storeOpenRouterKey(ctx, u, or, clients, param, stack, key)
}

func storeOpenRouterKey(ctx context.Context, u *ui.UI, or openrouter.Client, clients *awsx.Clients, param, stack, key string) error {
	info, err := or.Key(ctx, key)
	if err != nil {
		return fmt.Errorf("check the OpenRouter key: %w", err)
	}
	if err := awsx.PutSecret(ctx, clients.SSM, param, "Vramless: the stack's OpenRouter key", stack, version.Get().Version, key); err != nil {
		return err
	}
	showOpenRouterKey(u, info, "OpenRouter connected")
	u.Detailf("  The key is in SSM (%s), never in a file. Revoke it at %s.", param, openrouter.KeysURL)
	return nil
}

func showOpenRouterKey(u *ui.UI, info openrouter.KeyInfo, what string) {
	line := fmt.Sprintf("%s: key %q, spent $%.2f this month", what, info.Label, info.UsageMonthly)
	if info.Limit != nil && info.LimitRemaining != nil {
		line += fmt.Sprintf(", $%.2f left of its $%.2f cap", *info.LimitRemaining, *info.Limit)
	}
	u.Donef("%s", line)
	if info.IsFreeTier {
		u.Notef("The account has never bought credits: add some at %s, or OpenRouter refuses the requests.", openrouter.CreditsURL)
	}
}

var apiNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// ownAPI asks for the person's OpenAI-compatible API, checks it with its
// free model list, and fills plan's api fields.
func ownAPI(ctx context.Context, in io.Reader, u *ui.UI, ask *asker, env cloudEnv, clients *awsx.Clients, cat *catalog.Catalog, cfg *config.Config, stack string,
	s config.Stack, o initOptions, plan *frontierPlan) error {
	name := o.apiName
	if name == "" {
		name = "my-api"
		if _, ok := cfg.APIs[s.Fallback]; ok {
			name = s.Fallback
		}
	}
	a := cfg.APIs[name]
	if o.apiURL != "" {
		a.BaseURL = o.apiURL
	}
	if o.apiModel != "" {
		a.Model = o.apiModel
	}
	if o.apiLocation != "" {
		a.Location = o.apiLocation
	}
	u.Linef("")
	u.Detailf("Your own API: Vramless sends frontier requests to it with your key. What it keeps and where it runs them is between you and the provider.")
	var err error
	if ask.interactive {
		if o.apiName == "" {
			if name, err = ask.p.Input(ctx, "A short name for it", name, func(v string) error {
				if !apiNameRE.MatchString(v) || v == config.FallbackOff {
					return errors.New("use lowercase letters, digits, dots and hyphens")
				}
				return nil
			}); err != nil {
				return err
			}
			if prev, ok := cfg.APIs[name]; ok && o.apiURL == "" {
				a = prev
			}
		}
		if o.apiURL == "" {
			if a.BaseURL, err = ask.p.Input(ctx, "Its OpenAI base URL (https://…/v1)", a.BaseURL, config.CheckAPIURL); err != nil {
				return err
			}
		}
		if o.apiModel == "" {
			if a.Model, err = ask.p.Input(ctx, "The provider's name for the model", a.Model, nonEmpty("the model's name")); err != nil {
				return err
			}
		}
		if o.apiLocation == "" {
			if a.Location, err = ask.p.Input(ctx, "Where the provider runs requests (a country or region)", a.Location, nonEmpty("where it runs requests")); err != nil {
				return err
			}
		}
	}
	a.BaseURL = strings.TrimSuffix(strings.TrimSpace(a.BaseURL), "/")
	if _, clash := cat.Fallbacks[name]; clash {
		return fmt.Errorf("API name %s is a catalog model's: choose another (pass --api-name)", name)
	}
	if err := a.Validate(name); err != nil {
		return fmt.Errorf("%w (pass --api-url, --api-model and --api-location)", err)
	}

	param := awsx.ProviderAPIKeyParam(stack, name)
	var key string
	switch {
	case o.keyStdin:
		if key, err = readKeyLine(in); err != nil {
			return err
		}
	case ask.interactive:
		existing, rerr := awsx.ReadSecret(ctx, clients.SSM, param)
		title := "Its API key (not shown as you type)"
		if rerr == nil {
			title = "Its API key (not shown; Enter keeps the stored one)"
		}
		if key, err = ask.p.Secret(ctx, title, func(v string) error {
			if v == "" && rerr != nil {
				return errors.New("paste the key")
			}
			return nil
		}); err != nil {
			return err
		}
		if key == "" {
			key = existing
		}
	default:
		if key, err = awsx.ReadSecret(ctx, clients.SSM, param); err != nil {
			return fmt.Errorf("API %s has no stored key: pass it with --key-stdin (%w)", name, err)
		}
	}

	listed, err := checkAPI(ctx, env.frontier.apiHTTP, a, key)
	if err != nil {
		return fmt.Errorf("API %s: %w", name, err)
	}
	if listed {
		u.Donef("API %s answered, and lists %s", name, a.Model)
	} else {
		u.Notef("API %s answered, but its model list doesn't name %s: check the model's name if requests fail.", name, a.Model)
	}
	plan.apiName, plan.api, plan.apiKey = name, a, key
	return nil
}

func nonEmpty(what string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("give %s", what)
		}
		return nil
	}
}

// checkAPI lists the API's models, which costs nothing, and reports whether
// the model is among them.
func checkAPI(ctx context.Context, c *http.Client, a config.API, key string) (listed bool, err error) {
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BaseURL+"/models", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.Do(req)
	if err != nil {
		return false, fmt.Errorf("it didn't answer: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return false, fmt.Errorf("it refused the key (HTTP %d)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return false, fmt.Errorf("its model list answered HTTP %d", resp.StatusCode)
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&list); err != nil {
		return false, nil //nolint:nilerr // it answered; a list in another shape names nothing
	}
	return slices.ContainsFunc(list.Data, func(m struct {
		ID string `json:"id"`
	}) bool {
		return m.ID == a.Model
	}), nil
}

// readKeyLine reads one key from the first line of in.
func readKeyLine(in io.Reader) (string, error) {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read the key from stdin: %w", err)
	}
	key := strings.TrimSpace(line)
	if key == "" {
		return "", errors.New("--key-stdin: stdin had no key")
	}
	return key, nil
}

// saveAPIKey stores the person's API key in SSM.
func saveAPIKey(ctx context.Context, clients *awsx.Clients, stack string, plan frontierPlan) error {
	if plan.apiName == "" {
		return nil
	}
	return awsx.PutSecret(ctx, clients.SSM, awsx.ProviderAPIKeyParam(stack, plan.apiName),
		"Vramless: the key of API "+plan.apiName, stack, version.Get().Version, plan.apiKey)
}
