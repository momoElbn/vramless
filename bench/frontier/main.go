// Command frontier records independent scores for each frontier model of
// the catalog (PLAN.md, Phases 10 and 10A; VRAMLESS.md, D12):
//
//   - a coding score: Epoch AI's MirrorCode, from its free benchmark data
//     (CC BY 4.0), into bench/results/frontier-coding-<date>.json;
//   - a general score from the same data: the Epoch Capabilities Index, into
//     bench/results/frontier-capability-<date>.json (D23);
//   - a general score, when AA_API_KEY is set: the Artificial Analysis
//     Intelligence Index, from the free tier of its data API, into
//     bench/results/frontier-models-<date>.json.
//
// `vramless models` shows the newest of each. Vendors' own scores are never
// recorded.
//
// The Intelligence Index is general, not a coding score: Artificial
// Analysis's Coding Agent Index needs its paid API tier, and its terms
// forbid copying figures from its website. A model the API doesn't list
// under the model's slug, or lists without an index, gets a null score.
//
// The key, of any tier, is read from AA_API_KEY and written nowhere (the
// free tier allows 100 requests a day; one run makes one or two). Artificial
// Analysis asks that the data be credited to it, which `vramless models`
// does.
//
//	go run ./bench/frontier                  # Epoch only
//	AA_API_KEY=... go run ./bench/frontier   # and Artificial Analysis
package main

import (
	"bytes"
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

// modelsPath lists the language models, free tier.
const modelsPath = "/language/models/free"

// slugs are Artificial Analysis's model slugs where they aren't the catalog
// name made into a slug ("Claude Opus 5.5" is claude-opus-5-5). Add one when
// the command reports a model as not scored under a slug the API writes
// differently.
var slugs = map[string]string{}

func main() {
	out := flag.String("out", "bench/results", "directory of the result file")
	base := flag.String("base", DefaultBase, "Artificial Analysis's data API")
	epoch := flag.String("epoch", EpochZip, "Epoch AI's benchmark data zip")
	date := flag.String("date", time.Now().UTC().Format(time.DateOnly), "date of the reading, YYYY-MM-DD")
	flag.Parse()
	cat, err := models.Load()
	if err == nil {
		var path string
		if path, err = runCoding(context.Background(), http.DefaultClient, *epoch, *date, *out, cat); err == nil {
			fmt.Println("wrote", path)
		}
	}
	if key := os.Getenv("AA_API_KEY"); err == nil && key != "" {
		var path string
		if path, err = run(context.Background(), http.DefaultClient, *base, key, *date, *out, cat); err == nil {
			fmt.Println("wrote", path)
		}
	} else if err == nil {
		fmt.Println("AA_API_KEY isn't set: the Artificial Analysis index isn't read")
	}
	if err != nil {
		slog.Error("frontier", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

// runCoding writes Epoch's coding scores, then its Capabilities Index, and
// returns the coding file's path.
func runCoding(ctx context.Context, client *http.Client, zipURL, date, outDir string, cat *catalog.Catalog) (string, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", fmt.Errorf("-date %q: want YYYY-MM-DD", date)
	}
	zr, err := openEpoch(ctx, client, zipURL)
	if err != nil {
		return "", err
	}
	coding, err := codingFromEpoch(zr, zipURL, date, cat)
	if err != nil {
		return "", err
	}
	capability, err := capabilityFromEpoch(zr, zipURL, date, cat)
	if err != nil {
		return "", err
	}
	path := filepath.Join(outDir, results.CodingPrefix+date+".json")
	if err := writeJSON(path, coding); err != nil {
		return "", err
	}
	capPath := filepath.Join(outDir, results.CapabilityPrefix+date+".json")
	if err := writeJSON(capPath, capability); err != nil {
		return "", err
	}
	fmt.Println("wrote", capPath)
	return path, nil
}

func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644) //nolint:gosec // G306: a result file committed to the repository
}

// page is one page of the language models, as far as it is read.
type page struct {
	Version    json.Number `json:"intelligence_index_version"`
	Pagination struct {
		HasMore bool `json:"has_more"`
	} `json:"pagination"`
	Data []row `json:"data"`
}

type row struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Evaluations struct {
		Index *float64 `json:"artificial_analysis_intelligence_index"`
	} `json:"evaluations"`
}

func run(ctx context.Context, client *http.Client, base, key, date, outDir string, cat *catalog.Catalog) (string, error) {
	if key == "" {
		return "", errors.New("set AA_API_KEY to an Artificial Analysis API key (a free one does: https://artificialanalysis.ai/data-api/docs)")
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", fmt.Errorf("-date %q: want YYYY-MM-DD", date)
	}
	rows, version, err := fetch(ctx, client, base, key)
	if err != nil {
		return "", err
	}
	res := results.Frontier{
		Source: "Artificial Analysis", Index: "Intelligence Index", Version: version,
		URL: base + modelsPath, Date: date, Models: map[string]results.FrontierScore{},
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

// fetch reads every page of the language models.
func fetch(ctx context.Context, client *http.Client, base, key string) ([]row, string, error) {
	var (
		rows    []row
		version string
	)
	for n := 1; n <= 100; n++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+modelsPath+"?"+url.Values{"page": {strconv.Itoa(n)}}.Encode(), nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("x-api-key", key)
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("read the models: %w", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		_ = resp.Body.Close()
		if err != nil {
			return nil, "", fmt.Errorf("read the models: %w", err)
		}
		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			return nil, "", fmt.Errorf("the API answered 429: the key's requests for the day are used up; retry after %s s (%s)", resp.Header.Get("Retry-After"), snippet(body))
		case resp.StatusCode != http.StatusOK:
			return nil, "", fmt.Errorf("the API answered %d: %s", resp.StatusCode, snippet(body))
		}
		var p page
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, "", fmt.Errorf("page %d: %w", n, err)
		}
		if p.Version == "" {
			return nil, "", fmt.Errorf("page %d has no intelligence_index_version", n)
		}
		if version != "" && p.Version.String() != version {
			return nil, "", fmt.Errorf("the index version changed from %s to %s while reading", version, p.Version)
		}
		version = p.Version.String()
		rows = append(rows, p.Data...)
		if !p.Pagination.HasMore {
			return rows, version, nil
		}
	}
	return nil, "", errors.New("the API has over 100 pages of models")
}

// best is the index of the model with this slug; the highest, should the
// API list the slug more than once.
func best(rows []row, slug string) (results.FrontierScore, bool) {
	var (
		top   results.FrontierScore
		found bool
	)
	for _, r := range rows {
		if r.Slug != slug || r.Evaluations.Index == nil {
			continue
		}
		if !found || *r.Evaluations.Index > *top.Score {
			score := *r.Evaluations.Index
			top = results.FrontierScore{Score: &score, Name: r.Name}
			found = true
		}
	}
	return top, found
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugOf is Artificial Analysis's slug for a catalog model.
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
