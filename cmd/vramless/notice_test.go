package main

import (
	"io"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
)

const (
	noticeModel    = "mistral-5-nano-team-1m"
	noticeQuestion = "Do you still want to proceed? [y/N]"
)

// noticeCatalog is the GPU catalog with the shipped entry that has a notice,
// deployable: the team tier then has two families, Qwen4 first.
func noticeCatalog(t *testing.T) catalogLoader {
	t.Helper()
	base, shipped := gpuCatalog(t), cpuOnlyCatalog(t)
	return func() (*catalog.Catalog, error) {
		c, err := base()
		if err != nil {
			return nil, err
		}
		all, err := shipped()
		if err != nil {
			return nil, err
		}
		m, ok := all.Find(noticeModel)
		if !ok || m.Notice == "" {
			t.Fatalf("%s: found %t, notice %q", noticeModel, ok, m.Notice)
		}
		m.Revision = strings.Repeat("e", 40)
		m.Image = "vllm/vllm-openai:nightly@sha256:" + strings.Repeat("f", 64)
		c.Models = append(c.Models, m)
		return c, nil
	}
}

func noticeHarness(t *testing.T, terminal bool) *harness {
	t.Helper()
	h := newHarness(t)
	h.load = noticeCatalog(t)
	h.env.terminal = func(io.Reader) bool { return terminal }
	return h
}

func TestInitNotice(t *testing.T) {
	// Team, Mistral, yes, the context, the username; no frontier model.
	h := noticeHarness(t, true)
	out, err := h.init("\n1\n2\ny\n1\n\n4\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "⚠️  Mistral 5 Nano has its own license", noticeQuestion)
	contains(t, h.configFile(), "model: "+noticeModel)

	// Enter is no: back to the tier question, then Qwen4, which has no notice.
	h = noticeHarness(t, true)
	out, err = h.init("\n1\n2\n\n1\n1\n1\n\n4\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if tiers, asked := strings.Count(out, "Which tier?"), strings.Count(out, noticeQuestion); tiers != 2 || asked != 1 {
		t.Errorf("the tier question came %d times and the notice %d, want 2 and 1:\n%s", tiers, asked, out)
	}
	contains(t, h.configFile(), "model: qwen4-35b-team-1m")

	// Named by --model, and refused: the questions start from the first.
	h = noticeHarness(t, true)
	out, err = h.init("\nn\n1\n1\n1\n\n4\n", "--model", noticeModel)
	if err != nil {
		t.Fatalf("init --model: %v\n%s", err, out)
	}
	if asked, tier := strings.Index(out, noticeQuestion), strings.Index(out, "Which tier?"); asked < 0 || tier < asked {
		t.Errorf("want the notice, then the tier question:\n%s", out)
	}
	contains(t, h.configFile(), "model: qwen4-35b-team-1m")

	// No one to ask: it is printed, and init goes on.
	h = noticeHarness(t, false)
	out, err = h.init("", "--model", noticeModel, "--fallback", "off", "--yes")
	if err != nil {
		t.Fatalf("init --yes: %v\n%s", err, out)
	}
	contains(t, out, "⚠️  Mistral 5 Nano has its own license")
	if strings.Contains(out, noticeQuestion) {
		t.Errorf("--yes was asked:\n%s", out)
	}
	contains(t, h.configFile(), "model: "+noticeModel)
}

func TestUpNotice(t *testing.T) {
	// The first up of a stack, refused: from the first question. The input
	// then ends, which cancels the setup before anything is made.
	h := noticeHarness(t, true)
	out, err := h.run(newUpCmd(h.load, h.env), "n\n\n", "--model", noticeModel)
	if err == nil || strings.Contains(out, "Creating the AWS setup") {
		t.Fatalf("up went on without answers: %v\n%s", err, out)
	}
	if asked, tier := strings.Index(out, noticeQuestion), strings.Index(out, "Which tier?"); asked < 0 || tier < asked {
		t.Errorf("want the notice, then the tier question:\n%s", out)
	}

	// A stack that exists: no changes nothing.
	h = noticeHarness(t, true)
	if out, err := h.init("", "--model", "qwen4-35b-team-1m", "--fallback", "off", "--yes"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	before := h.configFile()
	out, err = h.run(newUpCmd(h.load, h.env), "n\n", "--model", noticeModel)
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, noticeQuestion, "Nothing was changed: the stack keeps its model.")
	if after := h.configFile(); after != before {
		t.Errorf("the config changed:\n%s", after)
	}
}
