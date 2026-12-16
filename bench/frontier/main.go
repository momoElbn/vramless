// Command frontier records one independent coding score for each frontier
// model of the catalog (PLAN.md, Phase 10; VRAMLESS.md, D12): the
// Artificial Analysis Coding Agent Index, read from its data API, into
// bench/results/frontier-models-<date>.json. `vramless models` shows the
// newest such file. Vendors' own scores are never recorded.
//
// The leaderboard scores an agent, a model and a reasoning effort together.
// A model's score is its best publicly available row, and the file names
// that row's agent and effort. A model the leaderboard doesn't list, or
// lists without a full result, is recorded with a null score.
//
// The endpoint needs an Artificial Analysis API key of the Pro tier or
// above, read from AA_API_KEY and never written anywhere. Artificial
// Analysis asks that the data be credited to it, which `vramless models`
// does.
//
//	AA_API_KEY=... go run ./bench/frontier
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

// DefaultBase is Artificial Analysis's data API.
const DefaultBase = "https://artificialanalysis.ai/api/v2"

// codingAgentsPath is the coding agents leaderboard (Pro tier and above).
const codingAgentsPath = "/language/agents/coding"

// slugs are the leaderboard's model slugs where they aren't the catalog
// name made into a slug ("Claude Opus 5.5" is claude-opus-5-5). Add one when
// the command reports a model as not found under a slug the leaderboard
// writes differently.
var slugs = map[string]string{}

func main() {
	out := flag.String("out", "bench/results", "directory of the result file")
	base := flag.String("base", DefaultBase, "Artificial Analysis's data API")
	date := flag.String("date", time.Now().UTC().Format(time.DateOnly), "date of the reading, YYYY-MM-DD")
	flag.Parse()
	cat, err := models.Load()
	if err == nil {
		var path string
		path, err = run(context.Background(), http.DefaultClient, *base, os.Getenv("AA_API_KEY"), *date, *out, cat)
		if err == nil {
			fmt.Println("wrote", path)
		}
	}
	if err != nil {
		slog.Error("frontier", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

// page is one page of the coding agents leaderboard, as far as it is read.
type page struct {
	Version    string `json:"coding_agent_index_version"`
	Pagination struct {
		HasMore bool `json:"has_more"`
	} `json:"pagination"`
	Data []row `json:"data"`
}

type row struct {
	Agent struct {
		Name string `json:"name"`
	} `json:"agent"`
	Model struct {
		Slug        string `json:"slug"`
		ReleaseSlug string `json:"release_slug"`
		ReleaseName string `json:"release_name"`
		Effort      string `json:"effort"`
	} `json:"model"`
	PubliclyAvailable bool     `json:"publicly_available"`
	Index             *float64 `json:"coding_agent_index"`
}

func run(ctx context.Context, client *http.Client, base, key, date, outDir string, cat *catalog.Catalog) (string, error) {
	if key == "" {
		return "", errors.New("set AA_API_KEY to an Artificial Analysis API key (Pro tier or above: the coding agents leaderboard answers 403 to a free key)")
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", fmt.Errorf("-date %q: want YYYY-MM-DD", date)
	}
	rows, version, err := fetch(ctx, client, base, key)
	if err != nil {
		return "", err
	}
	res := results.Frontier{
		Source: "Artificial Analysis", Index: "Coding Agent Index", Version: version,
		URL: base + codingAgentsPath, Date: date, Models: map[string]results.FrontierScore{},
	}
	for _, name := range slices.Sorted(maps.Keys(cat.Fallbacks)) {
		slug := slugOf(name, cat.Fallbacks[name].Name)
		score, ok := best(rows, slug)
		if !ok {
			slog.Warn("not scored", slog.String("model", name), slog.String("slug", slug))
		}
		res.Models[name] = score
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(outDir, results.FrontierPrefix+date+".json")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil { //nolint:gosec // G306: a result file committed to the repository
		return "", err
	}
	return path, nil
}

// fetch reads every page of the leaderboard.
func fetch(ctx context.Context, client *http.Client, base, key string) ([]row, string, error) {
	var (
		rows    []row
		version string
	)
	for n := 1; n <= 100; n++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+codingAgentsPath+"?"+url.Values{"page": {strconv.Itoa(n)}}.Encode(), nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("x-api-key", key)
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("read the leaderboard: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		if err != nil {
			return nil, "", fmt.Errorf("read the leaderboard: %w", err)
		}
		switch {
		case resp.StatusCode == http.StatusForbidden:
			return nil, "", fmt.Errorf("the leaderboard answered 403: the coding agents leaderboard needs a Pro key or above (%s)", snippet(body))
		case resp.StatusCode != http.StatusOK:
			return nil, "", fmt.Errorf("the leaderboard answered %d: %s", resp.StatusCode, snippet(body))
		}
		var p page
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, "", fmt.Errorf("page %d: %w", n, err)
		}
		if p.Version == "" {
			return nil, "", fmt.Errorf("page %d has no coding_agent_index_version", n)
		}
		if version != "" && p.Version != version {
			return nil, "", fmt.Errorf("the index version changed from %s to %s while reading", version, p.Version)
		}
		version = p.Version
		rows = append(rows, p.Data...)
		if !p.Pagination.HasMore {
			return rows, version, nil
		}
	}
	return nil, "", errors.New("the leaderboard has over 100 pages")
}

// best is a model's best publicly available row with a full result.
func best(rows []row, slug string) (results.FrontierScore, bool) {
	var (
		top   results.FrontierScore
		found bool
	)
	for _, r := range rows {
		if !r.PubliclyAvailable || r.Index == nil || (r.Model.ReleaseSlug != slug && r.Model.Slug != slug) {
			continue
		}
		if !found || *r.Index > *top.Score {
			score := *r.Index
			top = results.FrontierScore{Score: &score, Name: r.Model.ReleaseName, Agent: r.Agent.Name, Effort: r.Model.Effort}
			found = true
		}
	}
	return top, found
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugOf is the leaderboard's slug for a catalog model.
func slugOf(name, display string) string {
	if s, ok := slugs[name]; ok {
		return s
	}
	return strings.Trim(notSlug.ReplaceAllString(strings.ToLower(display), "-"), "-")
}

func snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
