package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/catalog"
)

// EpochZip is Epoch AI's benchmark data, CC BY 4.0.
const EpochZip = "https://epoch.ai/data/benchmark_data.zip"

// epochCitation is how Epoch AI asks to be credited (its README).
const epochCitation = "Epoch AI, 'Capabilities & benchmarking'. Published online at epoch.ai. Retrieved from https://epoch.ai/benchmarks"

// epochBenchmark is the coding benchmark recorded: MirrorCode, Epoch's own
// agentic coding benchmark (files ending in _external are other people's
// data under their own terms, and aren't used).
const epochBenchmark = "MirrorCode"

// epochModels are Epoch's model names, without the setting after the last
// "_", for the catalog's models. A model Epoch hasn't run has none, and is
// "not scored". Check new versions by hand: a near name (gpt-6.2-astra for
// gpt-6.3-astra) is another model.
var epochModels = map[string]string{
	"kimi-k3.1":     "kimi-k3.1-pro-together", // Kimi K3.1 Pro, as Together serves it
	"sonnet":        "claude-sonnet-5-5",
	"haiku":         "claude-haiku-5-5",
	"opus":          "claude-opus-5-5",
	"gpt-6-sol":     "gpt-6-sol",
	"gpt-6-luna":    "gpt-6-luna",
	"gpt-6.1-sol":   "gpt-6.1-sol",
	"gpt-6.1-terra": "gpt-6.1-terra",
	"gpt-5.4":       "gpt-5.4-2026-03-05",
	"grok-4.7":      "grok-4.7",
	"grok-4.6":      "grok-4.6",
}

// codingFromEpoch reads Epoch's zip and scores each catalog model on
// MirrorCode: the best of the settings Epoch ran it at, times 100.
func codingFromEpoch(ctx context.Context, client *http.Client, zipURL, date string, cat *catalog.Catalog) (results.Coding, error) {
	data, err := download(ctx, client, zipURL)
	if err != nil {
		return results.Coding{}, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return results.Coding{}, fmt.Errorf("epoch: the zip: %w", err)
	}
	meta, err := readCSV(zr, "benchmark_metadata.csv")
	if err != nil {
		return results.Coding{}, err
	}
	var file, column string
	scale := 1.0
	for _, r := range meta {
		if r["benchmark"] == epochBenchmark {
			file, column = r["source_file"], r["score_column"]
			if s, err := strconv.ParseFloat(r["scale"], 64); err == nil && s > 0 {
				scale = s
			}
		}
	}
	if file == "" || column == "" || strings.Contains(file, "_external") {
		return results.Coding{}, fmt.Errorf("epoch: benchmark_metadata.csv has no %s of Epoch's own", epochBenchmark)
	}
	rows, err := readCSV(zr, file)
	if err != nil {
		return results.Coding{}, err
	}
	res := results.Coding{
		Source: "Epoch AI", Benchmark: epochBenchmark, License: "CC BY 4.0", Citation: epochCitation,
		URL: zipURL, Date: date, Column: column, Models: map[string]results.CodingScore{},
	}
	for _, name := range slices.Sorted(maps.Keys(cat.Fallbacks)) {
		score, ok := bestEpoch(rows, epochModels[name], column, scale)
		if !ok {
			slog.Warn("not scored by Epoch", slog.String("model", name), slog.String("epoch", epochModels[name]))
		}
		res.Models[name] = score
	}
	return res, nil
}

// bestEpoch is the highest score of base's settings: rows named base, or
// base_<setting>.
func bestEpoch(rows []map[string]string, base, column string, scale float64) (results.CodingScore, bool) {
	var top results.CodingScore
	if base == "" {
		return top, false
	}
	for _, r := range rows {
		v := r["Model version"]
		name := v
		if i := strings.LastIndex(v, "_"); i > 0 {
			name = v[:i]
		}
		if name != base {
			continue
		}
		f, err := strconv.ParseFloat(r[column], 64)
		if err != nil || f < 0 || f > scale {
			continue
		}
		score := math.Round(f/scale*1000) / 10 // 0–100, one decimal
		if top.Score == nil || score > *top.Score {
			top = results.CodingScore{Score: &score, Version: v}
		}
	}
	return top, top.Score != nil
}

func download(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("epoch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("epoch: %s answered %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

func readCSV(zr *zip.Reader, name string) ([]map[string]string, error) {
	f, err := zr.Open(name)
	if err != nil {
		return nil, fmt.Errorf("epoch: the zip has no %s: %w", name, err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("epoch: %s: %w", name, err)
	}
	var out []map[string]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("epoch: %s: %w", name, err)
		}
		m := map[string]string{}
		for i, h := range head {
			if i < len(rec) {
				m[strings.TrimPrefix(h, "\ufeff")] = rec[i]
			}
		}
		out = append(out, m)
	}
}
