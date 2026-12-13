package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
)

func TestModelsListTable(t *testing.T) {
	c := &catalog.Catalog{Models: []catalog.Model{
		{
			ID: "big", Status: catalog.StatusStable, GPUProfile: "gpu-96g", Fallback: "sonnet",
			HFRepo: "Example/Big", Revision: strings.Repeat("a", 40), VLLMImage: "img@sha256:" + strings.Repeat("b", 64),
		},
		{ID: "small", Status: catalog.StatusCandidate, GPUProfile: "cpu", Fallback: "off"},
	}}
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return c, nil })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("models list: %v", err)
	}
	want := "" +
		"ID     STATUS     PROFILE  ENABLED  FALLBACK\n" +
		"big    stable     gpu-96g  yes      sonnet\n" +
		"small  candidate  cpu      no       -\n"
	if out.String() != want {
		t.Errorf("models list printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestModelsListLoadError(t *testing.T) {
	boom := errors.New("bad catalog")
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return nil, boom })
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); !errors.Is(err, boom) {
		t.Errorf("models list: err = %v, want %v", err, boom)
	}
}

// The real binary lists the embedded catalog.
func TestModelsListEmbeddedCatalog(t *testing.T) {
	out, err := execute(t, "models", "list")
	if err != nil {
		t.Fatalf("models list: %v", err)
	}
	for _, id := range []string{"qwen4-35b ", "qwen4-35b-budget ", "dev-tiny "} {
		if !strings.Contains(out, "\n"+id) {
			t.Errorf("models list lacks %s:\n%s", id, out)
		}
	}
}
