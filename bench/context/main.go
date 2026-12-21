// Command context measures the context a deployed model is served with: vLLM
// starts it with `--max-model-len auto`, which takes the model's whole window
// when the GPU's cache holds it and less otherwise, and says what it chose in
// /v1/models. The result goes to bench/results/, and with -write into
// models/catalog.yaml (`--max-model-len`, `context` and `max_output`), so
// that the server and opencode use the measured value from then on.
//
// The stack must be up with the model ready (`vramless up --no-code`). It
// changes nothing in AWS.
//
//	go run ./bench/context -stack dev -write
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/version"
)

// Result is what bench/results/ keeps of a measurement.
type Result struct {
	Date            string   `json:"date"`
	Stack           string   `json:"stack"`
	Region          string   `json:"region"`
	Model           string   `json:"model"`
	HFRepo          string   `json:"hf_repo"`
	Revision        string   `json:"revision"`
	Engine          string   `json:"engine"`
	Image           string   `json:"image"`
	Args            []string `json:"args"`
	GPUProfile      string   `json:"gpu_profile"`
	InstanceType    string   `json:"instance_type"`
	AZ              string   `json:"az"`
	MaxModelLen     int      `json:"max_model_len"`
	MaxOutput       int      `json:"max_output"`
	VramlessVersion string   `json:"vramless_version"`
}

// measure reads the context of the stack's ready GPU.
func measure(ctx context.Context, s *live.Stack, wait time.Duration) (Result, error) {
	st, err := live.Wait(ctx, s.Source, wait, live.Ready)
	if err != nil {
		return Result{}, fmt.Errorf("stack %s: the GPU isn't ready (%w): run `vramless up --stack %s --no-code` first", s.Name, err, s.Name)
	}
	n, err := s.MaxModelLen(ctx)
	if err != nil {
		return Result{}, err
	}
	r := Result{
		Date: time.Now().UTC().Format(time.DateOnly), Stack: s.Name, Region: s.Region,
		Model: s.Model.ID, HFRepo: s.Model.HFRepo, Revision: s.Model.Revision, Engine: string(s.Model.EngineName()), Image: s.Model.Image,
		Args: s.Model.Args, GPUProfile: string(s.Model.Tier),
		MaxModelLen: n, MaxOutput: live.MaxOutput(n), VramlessVersion: version.Get().Version,
	}
	for _, in := range st.Instances {
		if in.Health != nil {
			r.InstanceType, r.AZ = in.Type, in.AZ
		}
	}
	return r, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "context:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		stack   = flag.String("stack", "dev", "the stack, as in ~/.vramless/config.yaml")
		out     = flag.String("out", "", "the result file (default bench/results/context-<model>-<date>.json)")
		write   = flag.Bool("write", false, "also write the context into the catalog")
		catalog = flag.String("catalog", "models/catalog.yaml", "the catalog file -write changes")
	)
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	s, err := live.Open(ctx, *stack)
	if err != nil {
		return err
	}
	r, err := measure(ctx, s, 30*time.Second)
	if err != nil {
		return err
	}
	n := r.MaxModelLen
	if *out == "" {
		*out = filepath.Join("bench", "results", fmt.Sprintf("context-%s-%s.json", r.Model, r.Date))
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil { //nolint:gosec // G306: a result file meant to be committed
		return err
	}
	fmt.Printf("%s serves a context of %d tokens on %s; written to %s\n", r.Model, n, r.InstanceType, *out)
	if !*write {
		return nil
	}
	if r.Revision == "" {
		return errors.New("the model isn't pinned: nothing to write into the catalog")
	}
	if err := live.SetContext(*catalog, r.Model, n, filepath.ToSlash(*out)); err != nil {
		return err
	}
	fmt.Printf("%s: %s now has --max-model-len %d, context %d and max_output %d; rebuild (make build) and run `vramless up` to apply it\n",
		*catalog, r.Model, n, n, r.MaxOutput)
	return nil
}
