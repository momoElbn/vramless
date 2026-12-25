package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/models"
)

// inRegions gives the harness an account with made-up scores, quotas and
// prices: no GPU quota in us-east-1 yet, but a request for it.
func inRegions(t *testing.T, h *harness) map[string]*awsfake.Cloud {
	t.Helper()
	h.load = models.Load
	clouds := map[string]*awsfake.Cloud{testRegion: h.cloud}
	for _, r := range config.Regions[1:] {
		clouds[r] = awsfake.New(r)
	}
	h.cloud.SpotPlacementScores = map[string]int32{"g6.4xlarge": 3, "g7.4xlarge": 7, "g7e.2xlarge": 1}
	h.cloud.RegionScores = map[string]map[string]int32{
		"us-east-1": {"g6.4xlarge": 9, "g7.4xlarge": 8, "g7e.2xlarge": 9, "g7e.4xlarge": 2},
		"us-west-2": {"g7e.2xlarge": 4},
	}
	for r, c := range clouds {
		c.VCPUs = map[string]int32{"g6.2xlarge": 8, "g6.4xlarge": 16, "gr6.4xlarge": 16, "g7.2xlarge": 8, "g7.4xlarge": 16, "g7e.2xlarge": 8, "g7e.4xlarge": 16}
		c.Quotas["L-3819A6DF"] = map[string]float64{testRegion: 32, "us-east-1": 0, "us-east-2": 8, "us-west-2": 0}[r]
	}
	clouds["us-east-1"].QuotaRequests = map[string][]quotatypes.RequestedServiceQuotaChange{
		"L-3819A6DF": {{DesiredValue: aws.Float64(16), Status: quotatypes.RequestStatusCaseOpened}},
	}
	h.env.aws = func(_ context.Context, region string) (*awsx.Clients, error) { return clouds[region].Clients(), nil }
	return clouds
}

func TestScores(t *testing.T) {
	h := newHarness(t)
	clouds := inRegions(t, h)
	out, err := h.run(newScoresCmd(h.load, h.env), "")
	if err != nil {
		t.Fatalf("scores: %v\n%s", err, out)
	}
	golden(t, "scores.golden.txt", out)
	out, err = h.run(newScoresCmd(h.load, h.env), "", "--json")
	if err != nil {
		t.Fatalf("scores --json: %v\n%s", err, out)
	}
	golden(t, "scores.golden.json", out)
	for r, c := range clouds {
		if m := c.Mutations(); len(m) != 0 {
			t.Errorf("scores changed %s: %v", r, m)
		}
	}

	h.cloud.Errors["GetSpotPlacementScores"] = errors.New("no permission")
	if out, err := h.run(newScoresCmd(h.load, h.env), ""); err == nil {
		t.Errorf("no scores, but no error:\n%s", out)
	}
}

func TestInitAsksForTheRegion(t *testing.T) {
	h := newHarness(t)
	inRegions(t, h)
	h.env.terminal = func(io.Reader) bool { return true }
	// us-east-2; the Premium tier, its first context; no frontier model.
	out, err := h.init("3\n2\n1\n1\n4\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Where should your GPU run?", "Canada (Montreal) · ca-central-1 · Spot score out of 10: budget 3, premium 7, team 1",
		"US (Virginia) · us-east-1 · Spot score out of 10: budget 9, premium 8, team 9", "stack dev in us-east-2")
	if r := h.config().Stacks["dev"].Region; r != "us-east-2" {
		t.Errorf("region = %q", r)
	}
	// Not in AWS yet: the region is asked again, starting on the config's.
	if out, err = h.init("\n2\n1\n1\n4\n"); err != nil || !strings.Contains(out, "Where should your GPU run?") {
		t.Errorf("not asked again: %v\n%s", err, out)
	}
	if r := h.config().Stacks["dev"].Region; r != "us-east-2" {
		t.Errorf("region = %q after Enter", r)
	}
}

// A stack in AWS stays in its region, turned off or not. Once `down --remove`
// deleted it, init asks where the next one runs.
func TestInitAsksForTheRegionAfterRemove(t *testing.T) {
	const question = "Where should your GPU run?"
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--fallback", "off", "--yes", "--no-code")
	h.env.terminal = func(io.Reader) bool { return true }
	if out, _ := h.init(""); strings.Contains(out, question) {
		t.Errorf("asked for a stack in AWS:\n%s", out)
	}
	h.mustDown()
	if out, _ := h.init(""); strings.Contains(out, question) {
		t.Errorf("asked for a stack that is only turned off:\n%s", out)
	}
	// Set up from another computer: only the account's record says so.
	if err := os.RemoveAll(filepath.Join(h.home, ".vramless", "stacks")); err != nil {
		t.Fatal(err)
	}
	if out, _ := h.init(""); strings.Contains(out, question) {
		t.Errorf("asked for a stack another computer set up:\n%s", out)
	}
	h.mustDown("--remove", "--yes")
	if out, _ := h.init(""); !strings.Contains(out, question) {
		t.Errorf("not asked after down --remove:\n%s", out)
	}
}

// A stack with no GPU has only its key in AWS, which stays in its region.
func TestInitDoesNotAskForTheRegionOfAKey(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--gpu", "off", "--yes", "--no-code")
	h.env.terminal = func(io.Reader) bool { return true }
	if out, _ := h.init(""); strings.Contains(out, "Where should your GPU run?") {
		t.Errorf("asked:\n%s", out)
	}
}

func TestInitRegionFlag(t *testing.T) {
	h := newHarness(t)
	if out, err := h.init("", "--region", "eu-west-1", "--yes"); err == nil || !strings.Contains(err.Error(), "ca-central-1, us-east-1, us-east-2, us-west-2") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := h.init("", "--region", "us-west-2", "--fallback", "off", "--yes"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if r := h.config().Stacks["dev"].Region; r != "us-west-2" {
		t.Errorf("region = %q", r)
	}
}

// A stack that exists in AWS can't move to another region.
func TestInitDoesNotMoveAStack(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--fallback", "off", "--yes", "--no-code")
	before := h.configFile()
	out, err := h.init("", "--region", "us-east-1", "--fallback", "off", "--yes")
	if err == nil || !strings.Contains(err.Error(), "is set up in ca-central-1") {
		t.Fatalf("%v\n%s", err, out)
	}
	if h.configFile() != before {
		t.Error("the config changed")
	}
}

// Every offered region has a name, and the frontier model reaches a US stack
// through a US profile, also with requests kept in the country.
func TestRegions(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range config.Regions {
		if regionPlaces[r] == "" {
			t.Errorf("%s has no name", r)
		}
		if catalog.Country(r) != "us" {
			continue
		}
		for _, routing := range []catalog.Routing{catalog.RoutingAuto, catalog.RoutingCountry} {
			route, err := cat.Fallbacks[cat.DefaultFallback()].Route(r, routing)
			if err != nil || route.Geo != "us" {
				t.Errorf("%s, routing %s: %+v, %v", r, routing, route, err)
			}
		}
	}
}

// A stack in a US region: the same setup, with the frontier model through its
// US profile.
func TestAStackInTheUS(t *testing.T) {
	h := newHarness(t)
	clouds := inRegions(t, h)
	clouds["us-east-1"].Quotas["L-3819A6DF"] = 32
	writeConfig(t, h.home, "stacks:\n  dev:\n    region: us-east-1\n    model: qwen4-35b-premium-1m\n    routing: country\n")
	golden(t, "models_us.golden.txt", h.models(madeUpScores))
	out, err := h.up("--dry-run", "--no-code")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	// A path under the home directory is written with the separators the golden file uses.
	out = regexp.MustCompile(`\$HOME[^\s)]*`).ReplaceAllStringFunc(strings.ReplaceAll(out, h.home, "$HOME"), filepath.ToSlash)
	golden(t, "up_us_dry_run.golden.txt", out)
}

// The website shows real scores: the committed result, as `vramless scores`
// prints it (the account's quotas aren't in the file).
func TestScoresOnTheWebsite(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "bench", "results", "spot-scores-2026-12-24.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v regionsView
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.env.screen = func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 150} }
	var out bytes.Buffer
	u := h.env.output(&out)
	printScores(&out, u, v)
	u.Stop()
	golden(t, "scores_site.golden.txt", seen(t, h, out.String()))
}
