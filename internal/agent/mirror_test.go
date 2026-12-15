package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	testPrefix = "models/" + testRepo + "/" + testRevision
	marker     = testPrefix + ".complete"
)

var modelFiles = map[string]string{
	"config.json":               `{"model_type":"qwen2"}`,
	"model-00001.safetensors":   strings.Repeat("0123456789", 10), // several parts
	"model-00002.safetensors":   strings.Repeat("abcdefgh", 4),    // exactly four parts
	"tokenizer/tokenizer.model": "tok",
}

func testMirror(t *testing.T, hub *fakeHub, store *fakeStore) *mirror {
	t.Helper()
	srv := httptest.NewServer(hub)
	t.Cleanup(srv.Close)
	m := newMirror(testConfig(t), store, srv.URL, slog.New(slog.DiscardHandler))
	m.partSize, m.retryDelay = 8, time.Millisecond
	return m
}

func TestMirrorCopiesTheRevision(t *testing.T) {
	hub, store := newFakeHub(modelFiles), newFakeStore()
	if err := testMirror(t, hub, store).run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	for name, want := range modelFiles {
		if got := store.object(testPrefix + "/" + name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := store.puts[len(store.puts)-1]; got != marker {
		t.Errorf("last object = %s, want the marker, written only when all else is there", got)
	}
	var manifest struct {
		Repo, Revision string
		Files          []hubFile
	}
	if err := json.Unmarshal([]byte(store.object(marker)), &manifest); err != nil {
		t.Fatalf("marker: %v", err)
	}
	if manifest.Repo != testRepo || manifest.Revision != testRevision || len(manifest.Files) != len(modelFiles) {
		t.Errorf("manifest = %+v", manifest)
	}
	if len(store.uploads) != 0 {
		t.Errorf("%d multipart uploads left open", len(store.uploads))
	}
}

func TestMirrorIsSkippedWhenTheObjectsExist(t *testing.T) {
	store := newFakeStore()
	store.pageSize = 1
	for name, body := range modelFiles {
		store.objects[testPrefix+"/"+name] = []byte(body)
	}
	store.objects[marker] = []byte("{}")
	hub := newFakeHub(modelFiles)
	if err := testMirror(t, hub, store).run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := hub.requested(); len(got) != 0 {
		t.Errorf("asked Hugging Face for %v", got)
	}
	if len(store.puts) != 0 {
		t.Errorf("uploaded %v", store.puts)
	}
}

func TestMirrorResumes(t *testing.T) {
	store := newFakeStore()
	store.pageSize = 1
	done := testPrefix + "/model-00001.safetensors"
	store.objects[done] = []byte(modelFiles["model-00001.safetensors"])
	store.objects[testPrefix+"/config.json"] = []byte("{}") // another size: not this file
	hub := newFakeHub(modelFiles)
	if err := testMirror(t, hub, store).run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if slices.Contains(store.puts, done) {
		t.Error("uploaded a file that was there already")
	}
	if got := store.object(testPrefix + "/config.json"); got != modelFiles["config.json"] {
		t.Errorf("config.json = %q", got)
	}
}

func TestMirrorRefusesBadDownloads(t *testing.T) {
	good := modelFiles["model-00001.safetensors"]
	for _, tc := range []struct {
		name string
		file string
		harm func(*fakeHub, string)
		want string
	}{
		{"other content", "model-00001.safetensors", func(h *fakeHub, f string) { h.serve[f] = strings.Repeat("x", len(good)) }, "SHA-256"},
		{"too short", "model-00001.safetensors", func(h *fakeHub, f string) { h.serve[f] = good[:40] }, "of the 100 bytes"},
		{"too long", "model-00001.safetensors", func(h *fakeHub, f string) { h.serve[f] = good + "more" }, "more than the 100 bytes"},
		{"cut connection", "model-00001.safetensors", func(h *fakeHub, f string) { h.cut[f] = true }, "unexpected EOF"},
		{"cut small file", "tokenizer/tokenizer.model", func(h *fakeHub, f string) { h.cut[f] = true }, "unexpected EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub, store := newFakeHub(modelFiles), newFakeStore()
			tc.harm(hub, tc.file)
			err := testMirror(t, hub, store).run(t.Context())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("run: %v, want an error saying %q", err, tc.want)
			}
			for _, key := range []string{testPrefix + "/" + tc.file, marker} {
				if slices.Contains(store.keys(), key) {
					t.Errorf("%s is in the bucket", key)
				}
			}
			if len(store.uploads) != 0 {
				t.Errorf("%d multipart uploads left open", len(store.uploads))
			}
		})
	}
}

func TestHubFileList(t *testing.T) {
	m := testMirror(t, newFakeHub(map[string]string{"../escape": "x"}), newFakeStore())
	if err := m.run(t.Context()); err == nil || !strings.Contains(err.Error(), "refusing the file") {
		t.Errorf("a path outside the model: %v", err)
	}
	base, _ := url.Parse("https://huggingface.co/api/models/a/b/tree/c")
	if _, err := nextPage(`<https://example.com/next>; rel="next"`, base); err == nil {
		t.Error("followed a next page on another host")
	}
	if got, err := nextPage("", base); got != "" || err != nil {
		t.Errorf("no Link header: %q, %v", got, err)
	}
}

func TestWeightsReadyAfterTheMirror(t *testing.T) {
	a := startAgent(t)
	eventually(t, "the weights-ready file", func() bool {
		_, err := os.Stat(a.cfg.WeightsReady)
		return err == nil
	})
	if got := a.store.object(testPrefix + "/model.safetensors"); got != "weights" {
		t.Errorf("weights in the bucket = %q", got)
	}
	eventually(t, "boot.weights", func() bool { return a.health().Boot.Weights != nil })
}

func TestNoWeightsReadyWithoutAMirror(t *testing.T) {
	a := startAgent(t, func(a *testAgent) { a.hub.cut["model.safetensors"] = true })
	settle()
	if _, err := os.Stat(a.cfg.WeightsReady); err == nil {
		t.Error("vLLM was told to start although the weights aren't in S3")
	}
}

func TestMirrorStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := testMirror(t, newFakeHub(modelFiles), newFakeStore()).run(ctx); err == nil {
		t.Error("run succeeded with a cancelled context")
	}
}

// snapshotStore records the mirror's progress each time something is stored.
type snapshotStore struct {
	*fakeStore
	m *mirror

	mu    sync.Mutex
	seen  []Progress
	empty int // stores that saw no copy running
}

func (s *snapshotStore) record() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.m.progress.snapshot(); p != nil {
		s.seen = append(s.seen, *p)
	} else {
		s.empty++
	}
}

func (s *snapshotStore) PutObject(ctx context.Context, in *s3.PutObjectInput, opts ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	s.record()
	return s.fakeStore.PutObject(ctx, in, opts...)
}

func (s *snapshotStore) UploadPart(ctx context.Context, in *s3.UploadPartInput, opts ...func(*s3.Options)) (*s3.UploadPartOutput, error) {
	s.record()
	return s.fakeStore.UploadPart(ctx, in, opts...)
}

func totalSize() (n int64) {
	for _, body := range modelFiles {
		n += int64(len(body))
	}
	return n
}

func TestMirrorReportsItsProgress(t *testing.T) {
	store := &snapshotStore{fakeStore: newFakeStore()}
	m := testMirror(t, newFakeHub(modelFiles), store.fakeStore)
	m.store, store.m = store, m
	if m.progress.snapshot() != nil {
		t.Error("progress before the copy started")
	}
	if err := m.run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(store.seen) == 0 {
		t.Fatal("no progress seen while storing")
	}
	var last int64
	for _, p := range store.seen {
		if p.Total != totalSize() {
			t.Errorf("total = %d, want %d", p.Total, totalSize())
		}
		if p.Copied < last || p.Copied > p.Total {
			t.Errorf("copied = %d after %d, of %d", p.Copied, last, p.Total)
		}
		last = p.Copied
	}
	if store.seen[len(store.seen)-1].Copied == 0 {
		t.Error("nothing counted as copied")
	}
	if m.progress.snapshot() != nil {
		t.Error("progress after the copy ended")
	}
}

func TestMirrorCountsTheFilesThatAreThere(t *testing.T) {
	store := &snapshotStore{fakeStore: newFakeStore()}
	big := modelFiles["model-00001.safetensors"]
	store.objects[testPrefix+"/model-00001.safetensors"] = []byte(big)
	m := testMirror(t, newFakeHub(modelFiles), store.fakeStore)
	m.store, store.m = store, m
	if err := m.run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, p := range store.seen {
		if p.Copied < int64(len(big)) {
			t.Errorf("copied = %d, want at least the %d bytes that were there", p.Copied, len(big))
		}
	}
}

func TestMirrorTakesBackWhatAFailedAttemptCounted(t *testing.T) {
	hub := newFakeHub(modelFiles)
	hub.cut["model-00001.safetensors"] = true
	m := testMirror(t, hub, newFakeStore())
	m.progress.begin(totalSize(), 0)
	f := hubFile{Path: "model-00001.safetensors", Size: int64(len(modelFiles["model-00001.safetensors"]))}
	if err := m.copyFile(t.Context(), f); err == nil {
		t.Fatal("a cut download succeeded")
	}
	if got := m.progress.copied.Load(); got != 0 {
		t.Errorf("copied = %d after a failed attempt, want 0", got)
	}
}
