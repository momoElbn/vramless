package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/ec2/imds"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/vllm"
)

const (
	testKey      = "test-key"
	testGroup    = "vramless-dev-gpu"
	testRevision = "2e1fd397ee46e1388853d2af2c993145b0f1098a"
	testRepo     = "Qwen/Qwen2.5-Coder-1.5B-Instruct"
)

var launchTime = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

// insecureClient talks to the agent without checking its certificate. The
// pinning itself is tested through the gateway's vllm backend.
var insecureClient = &http.Client{Transport: &http.Transport{
	TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // G402: tests of the status codes, on loopback
}}

// clock is a time that moves only when a test says so.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: launchTime.Add(time.Minute)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// fakeIMDS is the instance metadata service, IMDSv2 only.
type fakeIMDS struct {
	mu     sync.Mutex
	notice string // the Spot instance-action document; empty means none
	polls  int
}

func (f *fakeIMDS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const token = "imds-token"
	if r.Method == http.MethodPut && r.URL.Path == "/latest/api/token" {
		w.Header().Set("X-Aws-Ec2-Metadata-Token-Ttl-Seconds", r.Header.Get("X-Aws-Ec2-Metadata-Token-Ttl-Seconds"))
		_, _ = io.WriteString(w, token)
		return
	}
	if r.Header.Get("X-Aws-Ec2-Metadata-Token") != token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/latest/dynamic/instance-identity/document":
		_, _ = fmt.Fprintf(w, `{"instanceId":"i-0123456789abcdef0","pendingTime":%q,"region":"ca-central-1"}`, launchTime.Format(time.RFC3339))
	case "/latest/meta-data/tags/instance/aws:autoscaling:groupName":
		_, _ = io.WriteString(w, testGroup)
	case "/latest/meta-data/spot/instance-action":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.polls++
		if f.notice == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, f.notice)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeIMDS) interrupt() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notice = `{"action":"terminate","time":"2026-12-14T10:30:00Z"}`
}

func imdsClient(t *testing.T, f *fakeIMDS) *imds.Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return imds.New(imds.Options{Endpoint: srv.URL, EnableFallback: aws.FalseTernary, Retryer: aws.NopRetryer{}})
}

type fakeSSM struct {
	mu     sync.Mutex
	params map[string]string
}

func (f *fakeSSM) GetParameter(_ context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.params[aws.ToString(in.Name)]
	if !ok {
		return nil, errors.New("ParameterNotFound")
	}
	if !aws.ToBool(in.WithDecryption) {
		v = "encrypted"
	}
	return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Value: aws.String(v)}}, nil
}

func (f *fakeSSM) PutParameter(_ context.Context, in *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.params[aws.ToString(in.Name)]; ok && !aws.ToBool(in.Overwrite) {
		return nil, errors.New("ParameterAlreadyExists")
	}
	f.params[aws.ToString(in.Name)] = aws.ToString(in.Value)
	return &ssm.PutParameterOutput{}, nil
}

func (f *fakeSSM) get(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.params[name]
}

type fakeASG struct {
	mu    sync.Mutex
	calls []autoscaling.SetDesiredCapacityInput
	fail  int // how many calls fail first
}

func (f *fakeASG) SetDesiredCapacity(_ context.Context, in *autoscaling.SetDesiredCapacityInput, _ ...func(*autoscaling.Options)) (*autoscaling.SetDesiredCapacityOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, *in)
	if f.fail > 0 {
		f.fail--
		return nil, errors.New("throttled")
	}
	return &autoscaling.SetDesiredCapacityOutput{}, nil
}

func (f *fakeASG) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func crc(b []byte) string { return strconv.FormatUint(uint64(crc32.ChecksumIEEE(b)), 16) }

// fakeStore is the models bucket in memory.
type fakeStore struct {
	mu       sync.Mutex
	objects  map[string][]byte
	uploads  map[string]map[int32][]byte // by upload ID
	nextID   int
	puts     []string // keys, in the order they appeared
	aborted  int
	pageSize int      // objects per ListObjectsV2 page; 0 means all
	gets     []string // GetObject keys and ranges
	failGets int      // the next GetObject calls to fail
}

func newFakeStore() *fakeStore {
	return &fakeStore{objects: map[string][]byte{}, uploads: map[string]map[int32][]byte{}}
}

func (f *fakeStore) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.objects))
}

func (f *fakeStore) object(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.objects[key])
}

func (f *fakeStore) ListObjectsV2(_ context.Context, in *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.objects {
		if strings.HasPrefix(k, aws.ToString(in.Prefix)) && k > aws.ToString(in.ContinuationToken) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := &s3.ListObjectsV2Output{}
	if f.pageSize > 0 && len(keys) > f.pageSize {
		keys = keys[:f.pageSize]
		out.IsTruncated = aws.Bool(true)
		out.NextContinuationToken = aws.String(keys[len(keys)-1])
	}
	for _, k := range keys {
		out.Contents = append(out.Contents, types.Object{Key: aws.String(k), Size: aws.Int64(int64(len(f.objects[k])))})
	}
	return out, nil
}

func (f *fakeStore) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key, rng := aws.ToString(in.Key), aws.ToString(in.Range)
	f.gets = append(f.gets, strings.TrimSpace(key+" "+rng))
	if f.failGets > 0 {
		f.failGets--
		return nil, errors.New("InternalError: we encountered an internal error")
	}
	body, ok := f.objects[key]
	if !ok {
		return nil, &types.NoSuchKey{}
	}
	if rng != "" {
		var start, end int
		if _, err := fmt.Sscanf(rng, "bytes=%d-%d", &start, &end); err != nil || start > end || start >= len(body) {
			return nil, fmt.Errorf("InvalidRange: %q", rng)
		}
		body = body[start:min(end+1, len(body))]
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(slices.Clone(body))), ContentLength: aws.Int64(int64(len(body)))}, nil
}

func (f *fakeStore) getCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.gets)
}

func (f *fakeStore) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	body, err := io.ReadAll(in.Body)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[aws.ToString(in.Key)] = body
	f.puts = append(f.puts, aws.ToString(in.Key))
	return &s3.PutObjectOutput{}, nil
}

func (f *fakeStore) CreateMultipartUpload(_ context.Context, in *s3.CreateMultipartUploadInput, _ ...func(*s3.Options)) (*s3.CreateMultipartUploadOutput, error) {
	if in.ChecksumAlgorithm != types.ChecksumAlgorithmCrc32 {
		return nil, errors.New("InvalidRequest: parts carry a CRC32 the upload didn't declare")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := strconv.Itoa(f.nextID)
	f.uploads[id] = map[int32][]byte{}
	return &s3.CreateMultipartUploadOutput{UploadId: aws.String(id)}, nil
}

func (f *fakeStore) UploadPart(_ context.Context, in *s3.UploadPartInput, _ ...func(*s3.Options)) (*s3.UploadPartOutput, error) {
	body, err := io.ReadAll(in.Body)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploads[aws.ToString(in.UploadId)][aws.ToInt32(in.PartNumber)] = body
	sum := sha256.Sum256(body)
	return &s3.UploadPartOutput{ETag: aws.String(hex.EncodeToString(sum[:])), ChecksumCRC32: aws.String(crc(body))}, nil
}

func (f *fakeStore) CompleteMultipartUpload(_ context.Context, in *s3.CompleteMultipartUploadInput, _ ...func(*s3.Options)) (*s3.CompleteMultipartUploadOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := f.uploads[aws.ToString(in.UploadId)]
	var body []byte
	for i, p := range in.MultipartUpload.Parts {
		n := aws.ToInt32(p.PartNumber)
		sum := sha256.Sum256(parts[n])
		if int(n) != i+1 || aws.ToString(p.ETag) != hex.EncodeToString(sum[:]) || aws.ToString(p.ChecksumCRC32) != crc(parts[n]) {
			return nil, errors.New("InvalidPart")
		}
		body = append(body, parts[n]...)
	}
	if len(in.MultipartUpload.Parts) != len(parts) {
		return nil, errors.New("InvalidPart: a part is missing")
	}
	delete(f.uploads, aws.ToString(in.UploadId))
	f.objects[aws.ToString(in.Key)] = body
	f.puts = append(f.puts, aws.ToString(in.Key))
	return &s3.CompleteMultipartUploadOutput{}, nil
}

func (f *fakeStore) AbortMultipartUpload(_ context.Context, in *s3.AbortMultipartUploadInput, _ ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.uploads, aws.ToString(in.UploadId))
	f.aborted++
	return &s3.AbortMultipartUploadOutput{}, nil
}

// fakeHub serves a model repository the way huggingface.co does: a paged
// tree listing and one URL per file.
type fakeHub struct {
	files map[string]string
	// What the Hub sends for a file instead of its content.
	serve map[string]string
	cut   map[string]bool // end the connection halfway through

	mu       sync.Mutex
	requests []string
}

func newFakeHub(files map[string]string) *fakeHub {
	return &fakeHub{files: files, serve: map[string]string{}, cut: map[string]bool{}}
}

func (h *fakeHub) requested() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.requests)
}

func (h *fakeHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.requests = append(h.requests, r.URL.Path)
	h.mu.Unlock()
	if r.URL.Path == "/api/models/"+testRepo+"/tree/"+testRevision {
		h.tree(w, r)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/"+testRepo+"/resolve/"+testRevision+"/")
	body, found := h.files[name]
	if !ok || !found {
		http.NotFound(w, r)
		return
	}
	if other, ok := h.serve[name]; ok {
		body = other
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if h.cut[name] {
		_, _ = io.WriteString(w, body[:len(body)/2])
		_ = http.NewResponseController(w).Flush() // the client sees half a body, not none
		panic(http.ErrAbortHandler)
	}
	_, _ = io.WriteString(w, body)
}

// tree lists one file per page. Files ending in .safetensors are in LFS, so
// they carry a SHA-256.
func (h *fakeHub) tree(w http.ResponseWriter, r *http.Request) {
	names := slices.Sorted(maps.Keys(h.files))
	page, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
	name := names[page]
	entry := map[string]any{"type": "file", "path": name, "size": len(h.files[name])}
	if strings.HasSuffix(name, ".safetensors") {
		sum := sha256.Sum256([]byte(h.files[name]))
		entry["lfs"] = map[string]any{"oid": hex.EncodeToString(sum[:])}
	}
	entries := []any{entry}
	if page == 0 {
		entries = append(entries, map[string]any{"type": "directory", "path": "onnx", "size": 0})
	}
	if page+1 < len(names) {
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?recursive=true&cursor=%d>; rel="next"`, r.Host, r.URL.Path, page+1))
	}
	_ = json.NewEncoder(w).Encode(entries)
}

// fakeVLLM answers like vLLM. While hold is open, a completion sends its
// first event and waits.
type fakeVLLM struct {
	mu      sync.Mutex
	healthy bool
	hold    chan struct{}
	auth    []string // Authorization headers received
	health  string   // /health's body, as Strata's says whether its model is loaded
	accept  string   // the Accept header of the last /metrics request
}

const (
	firstEvent = "data: {\"n\":1}\n\n"
	lastEvent  = "data: [DONE]\n\n"
)

func (v *fakeVLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	healthy, hold, health := v.healthy, v.hold, v.health
	v.auth = append(v.auth, r.Header.Get("Authorization"))
	if r.URL.Path == "/metrics" {
		v.accept = r.Header.Get("Accept")
	}
	v.mu.Unlock()
	switch r.URL.Path {
	case "/health":
		if !healthy {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_, _ = io.WriteString(w, health)
	case "/metrics":
		_, _ = io.WriteString(w, "vllm:num_requests_running 0\n")
	case "/v1/models":
		_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
	case "/v1/chat/completions":
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, firstEvent)
		_ = http.NewResponseController(w).Flush()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, lastEvent)
	default:
		http.NotFound(w, r)
	}
}

func (v *fakeVLLM) setHealthy(ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.healthy = ok
}

// holdAnswers makes the next completions wait until release is called.
func (v *fakeVLLM) holdAnswers() (release func()) {
	ch := make(chan struct{})
	v.mu.Lock()
	v.hold = ch
	v.mu.Unlock()
	return sync.OnceFunc(func() { close(ch) })
}

// testAgent is a running agent with its fakes.
type testAgent struct {
	t     *testing.T
	agent *Agent
	clock *clock
	imds  *fakeIMDS
	ssm   *fakeSSM
	asg   *fakeASG
	store *fakeStore
	hub   *fakeHub
	vllm  *fakeVLLM
	url   string // https://127.0.0.1:port
	cfg   Config
	gpu   bool // whether the instance has an NVIDIA GPU
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{ //nolint:gosec // G101: parameter names, not credentials
		Stack: "dev", Region: "ca-central-1", Bucket: "vramless-123456789012-ca-central-1-models",
		Model: "dev-tiny", ModelRepo: testRepo, ModelRevision: testRevision,
		IdleTimeout: 15 * time.Minute, MaxUptime: 12 * time.Hour, LogGroup: testGroup,
		APIKeyParam: "/vramless/dev/api-key", CertParam: "/vramless/dev/cert-sha256",
		WeightsReady: t.TempDir() + "/run/weights-ready",
	}
}

// startAgent runs an agent against fakes. before may change them first.
func startAgent(t *testing.T, before ...func(*testAgent)) *testAgent {
	t.Helper()
	a := &testAgent{
		t:     t,
		clock: newClock(),
		imds:  &fakeIMDS{},
		ssm:   &fakeSSM{params: map[string]string{"/vramless/dev/api-key": testKey, "/vramless/dev/cert-sha256": "unset"}},
		asg:   &fakeASG{},
		store: newFakeStore(),
		hub:   newFakeHub(map[string]string{"config.json": "{}", "model.safetensors": "weights"}),
		vllm:  &fakeVLLM{healthy: true},
		cfg:   testConfig(t),
	}
	for _, f := range before {
		f(a)
	}
	hub := httptest.NewServer(a.hub)
	t.Cleanup(hub.Close)
	vllmServer := httptest.NewServer(a.vllm)
	t.Cleanup(vllmServer.Close)
	md := imdsClient(t, a.imds)
	instance, err := Identify(t.Context(), md)
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	a.agent, err = New(a.cfg, Options{
		Instance: instance, IMDS: md, SSM: a.ssm, ASG: a.asg, Store: a.store,
		Logger:  slog.New(slog.DiscardHandler),
		VLLMURL: vllmServer.URL, HubURL: hub.URL, Now: a.clock.Now, HasGPU: func() bool { return a.gpu },
		SpotInterval: 2 * time.Millisecond, HealthInterval: 2 * time.Millisecond, TickInterval: 2 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a.url = "https://" + ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.agent.Run(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Run didn't stop")
		}
	})
	eventually(t, "the certificate's hash", func() bool { return a.ssm.get(a.cfg.CertParam) != "unset" })
	return a
}

// ready waits until the agent says vLLM is ready.
func (a *testAgent) ready() *testAgent {
	a.t.Helper()
	eventually(a.t, "ready", func() bool { return a.health().State == Ready })
	return a
}

// backend is the gateway's own client of the agent: it trusts the published
// certificate hash and nothing else.
func (a *testAgent) backend(key string) *vllm.Backend {
	a.t.Helper()
	b, err := vllm.New(vllm.Config{BaseURL: a.url + "/v1", APIKey: key, CertSHA256: a.ssm.get(a.cfg.CertParam)})
	if err != nil {
		a.t.Fatal(err)
	}
	return b
}

func (a *testAgent) chat() (backend.Stream, error) {
	return a.backend(testKey).Chat(a.t.Context(), &backend.Request{
		Path: backend.PathChatCompletions, Model: "dev-tiny", Stream: true,
		Body: []byte(`{"model":"dev-tiny","stream":true}`),
	})
}

// request sends one request without checking the certificate, for what the
// gateway's backend doesn't ask.
func (a *testAgent) request(method, path, key string) (status int, header http.Header, body string) {
	a.t.Helper()
	req, err := http.NewRequestWithContext(a.t.Context(), method, a.url+path, strings.NewReader("{}"))
	if err != nil {
		a.t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := insecureClient.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp.StatusCode, resp.Header, string(b)
}

func (a *testAgent) health() Health {
	a.t.Helper()
	status, _, body := a.request(http.MethodGet, "/healthz", "")
	var h Health
	if err := json.Unmarshal([]byte(body), &h); status != http.StatusOK || err != nil {
		a.t.Fatalf("healthz: HTTP %d %q: %v", status, body, err)
	}
	return h
}

// settle gives the agent's loops many turns, to show that nothing happens.
func settle() { time.Sleep(60 * time.Millisecond) }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
