package main

import (
	"testing"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/models"
)

func TestFillBuildNamesTheCatalogID(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	m, ok := cat.Find("qwen4-35b-premium-512k")
	if !ok {
		t.Fatal("the catalog has no qwen4-35b-premium-512k")
	}
	if m.ServedName == "" || m.ServedName == m.ID {
		t.Fatalf("served name %q, id %q: the test needs them to differ", m.ServedName, m.ID)
	}
	if _, found := cat.Find(m.ServedName); found {
		t.Fatalf("Find(%q) succeeded: the served name is not a catalog id", m.ServedName)
	}

	var r evals.Result
	fillBuild(&r, m)
	if r.Model != m.ID {
		t.Errorf("model %q, want the catalog id %q", r.Model, m.ID)
	}
	if r.HFRepo != m.HFRepo || r.Revision != m.Revision || r.Engine != string(m.EngineName()) || r.Image != m.Image {
		t.Errorf("build: repo %q revision %q engine %q image %q", r.HFRepo, r.Revision, r.Engine, r.Image)
	}
	if len(r.Args) != len(m.Args) {
		t.Errorf("%d args, want %d", len(r.Args), len(m.Args))
	}
	if len(r.Covers) != 0 {
		t.Errorf("covers %q, want empty until a run fills it", r.Covers)
	}
}

func TestFillBuildWritesVLLMWhenTheEngineIsUnset(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	m, ok := cat.Find("qwen4-35b-team-1m")
	if !ok {
		t.Fatal("the catalog has no qwen4-35b-team-1m")
	}
	if m.Engine != "" {
		t.Fatalf("engine %q, want unset so the default is vllm", m.Engine)
	}
	var r evals.Result
	fillBuild(&r, m)
	if r.Engine != "vllm" {
		t.Errorf("engine %q, want vllm", r.Engine)
	}
}

func TestResultNameForAStackIsTheCatalogID(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	m, ok := cat.Find("qwen4-35b-premium-512k")
	if !ok {
		t.Fatal("the catalog has no qwen4-35b-premium-512k")
	}
	if got := resultName(true, m.ServedName, m); got != m.ID {
		t.Errorf("stack result name %q, want %q", got, m.ID)
	}
	if got := resultName(false, "dev-tiny", m); got != "dev-tiny" {
		t.Errorf("server result name %q, want the name that was asked for", got)
	}
}
