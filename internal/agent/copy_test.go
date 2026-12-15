package agent

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// ggufFiles are a GGUF repository's: two quantizations, a README.
var ggufFiles = map[string]string{
	"README.md":                    "readme",
	"Q4/model-00001-of-00002.gguf": strings.Repeat("q4-part-one.", 7),
	"Q4/model-00002-of-00002.gguf": strings.Repeat("ngram", 5),
	"Q8/model.gguf":                "q8",
	"MTP/mtp.gguf":                 "mtp",
}

func ggufMirror(t *testing.T, hub *fakeHub, store *fakeStore, patterns ...string) *mirror {
	t.Helper()
	m := testMirror(t, hub, store)
	m.patterns = patterns
	return m
}

func TestMirrorCopiesOnlyTheFilesThatMatch(t *testing.T) {
	hub, store := newFakeHub(ggufFiles), newFakeStore()
	m := ggufMirror(t, hub, store, "Q4/*")
	if err := m.run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := []string{marker, testPrefix + "/Q4/model-00001-of-00002.gguf", testPrefix + "/Q4/model-00002-of-00002.gguf"}
	if got := store.keys(); !slices.Equal(got, want) {
		t.Errorf("bucket = %v, want %v", got, want)
	}
	var man manifest
	if err := json.Unmarshal([]byte(store.object(marker)), &man); err != nil || len(man.Files) != 2 {
		t.Errorf("marker = %s (%v), want the two files", store.object(marker), err)
	}
	if len(m.files) != 2 || m.files[0].Path != "Q4/model-00001-of-00002.gguf" {
		t.Errorf("files = %+v", m.files)
	}
}

// A later boot reads the marker instead of asking Hugging Face; a pattern the
// marker doesn't cover mirrors what is missing and keeps the rest.
func TestMirrorWithPatternsUsesTheMarker(t *testing.T) {
	store := newFakeStore()
	if err := ggufMirror(t, newFakeHub(ggufFiles), store, "Q4/*").run(t.Context()); err != nil {
		t.Fatal(err)
	}

	hub := newFakeHub(ggufFiles)
	m := ggufMirror(t, hub, store, "Q4/*")
	if err := m.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := hub.requested(); len(got) != 0 || len(m.files) != 2 {
		t.Errorf("asked Hugging Face for %v; files %+v", got, m.files)
	}

	m = ggufMirror(t, hub, store, "Q4/*", "MTP/*")
	if err := m.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, r := range hub.requested() {
		if strings.Contains(r, "/Q4/") {
			t.Errorf("downloaded %s again", r)
		}
	}
	var man manifest
	if err := json.Unmarshal([]byte(store.object(marker)), &man); err != nil || len(man.Files) != 3 || len(m.files) != 3 {
		t.Errorf("marker = %s, files %+v: want the three files", store.object(marker), m.files)
	}
}

func TestMirrorRefusesAPatternThatMatchesNothing(t *testing.T) {
	store := newFakeStore()
	err := ggufMirror(t, newFakeHub(ggufFiles), store, "Q4/*", "Q2/*").run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "matches no file") {
		t.Errorf("run = %v, want an error naming the pattern", err)
	}
	if len(store.keys()) != 0 {
		t.Errorf("copied %v", store.keys())
	}
}

func testCopy(t *testing.T, store *fakeStore) *localCopy {
	t.Helper()
	cfg := testConfig(t)
	cfg.ModelDir = t.TempDir()
	c := newLocalCopy(cfg, store, slog.New(slog.DiscardHandler))
	c.partSize, c.partsAtOnce, c.retryDelay = 5, 3, time.Millisecond
	return c
}

// bucketed puts the files in the store and returns their list.
func bucketed(store *fakeStore, names ...string) []hubFile {
	var files []hubFile
	for _, n := range names {
		store.objects[testPrefix+"/"+n] = []byte(ggufFiles[n])
		files = append(files, hubFile{Path: n, Size: int64(len(ggufFiles[n]))})
	}
	return files
}

func TestLocalCopyWritesTheFilesInRanges(t *testing.T) {
	store := newFakeStore()
	files := bucketed(store, "Q4/model-00001-of-00002.gguf", "Q4/model-00002-of-00002.gguf")
	store.failGets = 2 // retried
	c := testCopy(t, store)
	if err := c.run(t.Context(), files); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(c.dir, f.Path))
		if err != nil || string(got) != ggufFiles[f.Path] {
			t.Errorf("%s = %q, %v", f.Path, got, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(c.dir, "Q4", "*.partial")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	// 84 and 25 bytes in parts of 5, plus the two failures.
	if n := store.getCount(); n != 17+5+2 {
		t.Errorf("%d reads, want one per part and one per failure", n)
	}
	if c.progress.snapshot() != nil {
		t.Error("the copy still shows progress once done")
	}
}

func TestLocalCopyKeepsWhatIsThere(t *testing.T) {
	store := newFakeStore()
	files := bucketed(store, "Q4/model-00001-of-00002.gguf", "Q4/model-00002-of-00002.gguf")
	c := testCopy(t, store)
	if err := c.run(t.Context(), files); err != nil {
		t.Fatal(err)
	}
	before := store.getCount()
	if err := c.run(t.Context(), files); err != nil {
		t.Fatal(err)
	}
	if n := store.getCount(); n != before {
		t.Errorf("%d more reads for files already on the disk", n-before)
	}
}

func TestLocalCopyGivesUp(t *testing.T) {
	store := newFakeStore()
	files := bucketed(store, "Q4/model-00002-of-00002.gguf")
	store.failGets = 100
	c := testCopy(t, store)
	if err := c.run(t.Context(), files); err == nil || !strings.Contains(err.Error(), "copy Q4/model-00002-of-00002.gguf") {
		t.Errorf("run = %v, want an error naming the file", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(c.dir, "Q4")); len(entries) != 0 {
		t.Errorf("left %v on the disk", entries)
	}
}

// On a GPU instance the model is on the disk before the engine may start; the
// CPU instance that only mirrors the weights doesn't copy them.
func TestModelIsCopiedToTheDiskBeforeTheEngineStarts(t *testing.T) {
	for _, gpu := range []bool{true, false} {
		dir := t.TempDir()
		a := startAgent(t, func(a *testAgent) {
			a.gpu = gpu
			a.cfg.ModelDir, a.cfg.ModelFiles = dir, []string{"*.safetensors"}
		})
		eventually(t, "the weights-ready file", func() bool {
			_, err := os.Stat(a.cfg.WeightsReady)
			return err == nil
		})
		got, err := os.ReadFile(filepath.Join(dir, "model.safetensors"))
		switch {
		case gpu && string(got) != "weights":
			t.Errorf("with a GPU, the disk has %q, %v", got, err)
		case !gpu && err == nil:
			t.Error("without a GPU, the model was copied to the disk")
		}
		if _, err := os.Stat(filepath.Join(dir, "config.json")); err == nil {
			t.Error("copied a file the patterns don't match")
		}
	}
}

// llama.cpp's /health answers 503 while the model loads: the agent is ready
// only once it answers 200.
func TestReadyOnlyOnceTheEngineAnswers(t *testing.T) {
	a := startAgent(t, func(a *testAgent) { a.vllm.healthy = false })
	settle()
	if h := a.health(); h.State != Starting || h.Boot.Ready != nil {
		t.Fatalf("health = %+v while the engine answers 503", h)
	}
	a.vllm.setHealthy(true)
	a.ready()
	if a.health().Boot.Ready == nil {
		t.Error("boot.ready is unset once the engine answered")
	}
}
