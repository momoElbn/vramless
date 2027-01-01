package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/models"
)

const (
	testRegion = "ca-central-1"
	testIP     = "203.0.113.7"
)

// offlineEnv is for commands that must not reach AWS at all.
func offlineEnv() cloudEnv {
	env := realCloudEnv()
	env.aws = func(context.Context, string) (*awsx.Clients, error) { return nil, errors.New("no AWS in this test") }
	env.terraform = func(context.Context, string, string, *tf.Remote, io.Writer) (tf.Runner, error) {
		return nil, errors.New("no Terraform in this test")
	}
	return env
}

// harness is a machine with a fake AWS account, Terraform, service manager,
// opencode and agent.
type harness struct {
	t     *testing.T
	home  string
	cloud *awsfake.Cloud
	env   cloudEnv
	load  catalogLoader
	agent *httptest.Server

	mu         sync.Mutex
	agentState agent.State
	// agentMirror is what the agent reports while it copies the weights: one
	// entry per /healthz answer, "starting" each time. When it is used up the
	// agent answers with agentState.
	agentMirror []agent.Progress
	// agentExits is what the agent says about the engine's failed exits.
	agentExits *agent.EngineExits
	// onHealth runs on each /healthz, with how many there were so far.
	onHealth    func(n int)
	healthz     int
	applies     int
	destroys    int
	terraform   int // how often a workspace was opened
	serviceCmds []string
	launches    []launch
	ip          string
	agentSeen   []string     // Authorization headers of /v1 requests
	planned     tf.Vars      // the last plan's variables
	otherModule bool         // this computer's Terraform differs from what was applied
	remotes     []*tf.Remote // where each workspace kept its state; nil: in the directory
}

type launch struct {
	path      string
	args, env []string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessOn(t, nil)
}

// newComputer is a second computer signed in to the same AWS account as first:
// its own home, config, gateway service and Terraform directory, the same
// cloud, the same agent.
func newComputer(t *testing.T, first *harness) *harness {
	t.Helper()
	return newHarnessOn(t, first)
}

func newHarnessOn(t *testing.T, first *harness) *harness {
	t.Helper()
	h := &harness{t: t, agentState: agent.Ready, ip: testIP, load: cpuOnlyCatalog(t)}
	if first == nil {
		h.home, h.cloud = isolate(t), awsfake.New(testRegion)
	} else {
		h.home, h.cloud, h.agent = t.TempDir(), first.cloud, first.agent
	}
	t.Setenv(envAPIKey, "") // `up` takes it from SSM
	for _, k := range []string{"XDG_CONFIG_HOME", "AWS_PROFILE", envOpencodeConfig, envAgentBinary} {
		t.Setenv(k, "")
	}

	if h.agent == nil {
		h.agent = httptest.NewUnstartedServer(http.HandlerFunc(h.serveAgent))
		h.agent.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
		h.agent.StartTLS()
		t.Cleanup(h.agent.Close)
	}
	_, port, err := net.SplitHostPort(h.agent.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	agentPort, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}

	binary := filepath.Join(t.TempDir(), "vramless-agent")
	writeELF(t, binary)
	t.Setenv(envAgentBinary, binary)

	h.env = cloudEnv{
		opencodeEnv: opencodeEnv{
			getenv: os.Getenv,
			home:   func() (string, error) { return h.home, nil },
			cwd:    func() (string, error) { return h.home, nil },
			now:    time.Now,
			look:   func(string) (string, error) { return "/usr/bin/opencode", nil },
			run:    func(context.Context, string, ...string) ([]byte, error) { return []byte("2.3.2\n"), nil },
		},
		goos:       "linux",
		uid:        1000,
		executable: func() (string, error) { return "/opt/vramless/vramless", nil },
		environ:    func() []string { return []string{"TERM=xterm", envAPIKey + "=stale"} },
		aws:        func(context.Context, string) (*awsx.Clients, error) { return h.cloud.Clients(), nil },
		terraform: func(_ context.Context, home, stack string, remote *tf.Remote, _ io.Writer) (tf.Runner, error) {
			h.count(&h.terraform)
			h.mu.Lock()
			h.remotes = append(h.remotes, remote)
			h.mu.Unlock()
			dir := tf.StackDir(home, stack)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, err
			}
			return &fakeTF{h: h, stack: stack, dir: dir, remote: remote}, nil
		},
		serviceRun: func(_ context.Context, name string, args ...string) ([]byte, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.serviceCmds = append(h.serviceCmds, name+" "+strings.Join(args, " "))
			return nil, nil
		},
		publicIP: func(context.Context) (netip.Addr, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return netip.ParseAddr(h.ip)
		},
		gatewayStack:   func(context.Context, string) (string, error) { return "dev", nil },
		gatewayVersion: gatewayVersion,
		launch: func(_ context.Context, path string, args, env []string, _ io.Reader, _, _ io.Writer) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.launches = append(h.launches, launch{path, args, env})
			return nil
		},
		terminal:  func(io.Reader) bool { return false },
		agentPort: agentPort,
		// Never the real OpenRouter: tests that need it point it at a fake.
		frontier: frontierEnv{openRouter: openrouter.Client{Site: "http://127.0.0.1:1"}},
		timing: timing{
			fast: 5 * time.Millisecond, slow: 10 * time.Millisecond, ip: 10 * time.Millisecond,
			step: 2 * time.Millisecond, boot: 20 * time.Second, mirror: 20 * time.Second, gateway: 5 * time.Second,
		},
	}
	if first == nil {
		sum := sha256.Sum256(h.agent.Certificate().Raw)
		h.cloud.Update(func() {
			// What the agent publishes once it runs.
			h.cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(sum[:])
		})
	}
	return h
}

func (h *harness) count(n *int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	*n++
}

// serveAgent is the agent on the instance: healthy, and behind the stack's key.
func (h *harness) serveAgent(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	state := h.agentState
	var mirror *agent.Progress
	exits := h.agentExits
	if r.URL.Path == "/healthz" {
		h.healthz++
		if h.onHealth != nil {
			n := h.healthz
			h.mu.Unlock()
			h.onHealth(n)
			h.mu.Lock()
			state = h.agentState
		}
	}
	if r.URL.Path == "/healthz" && len(h.agentMirror) > 0 {
		state, mirror = agent.Starting, &h.agentMirror[0]
		h.agentMirror = h.agentMirror[1:]
	}
	if strings.HasPrefix(r.URL.Path, "/v1/") {
		h.agentSeen = append(h.agentSeen, r.Header.Get("Authorization"))
	}
	h.mu.Unlock()
	switch {
	case r.URL.Path == "/healthz":
		_ = json.NewEncoder(w).Encode(agent.Health{State: state, Model: "dev-tiny", Mirror: mirror, EngineExits: exits})
	case r.Header.Get("Authorization") != "Bearer "+h.apiKey():
		w.WriteHeader(http.StatusUnauthorized)
	case r.URL.Path == "/agent/metrics":
		_, _ = io.WriteString(w, "vramless_agent_idle_seconds 60\n")
	default:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"from":"the GPU"}`)
	}
}

func (h *harness) apiKey() string {
	var key string
	h.cloud.Update(func() { key = h.cloud.Params[awsx.APIKeyParam("dev")] })
	return key
}

// run executes a command and returns everything it printed.
func (h *harness) run(cmd *cobra.Command, stdin string, args ...string) (string, error) {
	h.t.Helper()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(append([]string{}, args...))
	cmd.SilenceUsage = true
	err := cmd.ExecuteContext(h.t.Context())
	return out.String(), err
}

func (h *harness) up(args ...string) (string, error) {
	h.t.Helper()
	return h.run(newUpCmd(h.load, h.env), "", args...)
}

func (h *harness) mustUp(args ...string) string {
	h.t.Helper()
	out, err := h.up(args...)
	if err != nil {
		h.t.Fatalf("up %v: %v\n%s", args, err, out)
	}
	return out
}

// files returns every file under the home directory with its content.
func (h *harness) files() map[string]string {
	h.t.Helper()
	out := map[string]string{}
	home := os.DirFS(h.home)
	err := fs.WalkDir(home, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(home, path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *harness) group() awsfake.Group {
	h.t.Helper()
	g, ok := h.cloud.Group(awsx.GroupName("dev"))
	if !ok {
		h.t.Fatal("the stack has no group")
	}
	return g
}

// writeELF writes the smallest file that reads as a linux/amd64 binary.
func writeELF(t *testing.T, path string) {
	t.Helper()
	header := make([]byte, 64)
	copy(header, "\x7fELF")
	header[4], header[5], header[6] = 2, 1, 1      // 64-bit, little endian, version 1
	binary.LittleEndian.PutUint16(header[16:], 2)  // executable
	binary.LittleEndian.PutUint16(header[18:], 62) // x86-64
	binary.LittleEndian.PutUint32(header[20:], 1)  // version
	binary.LittleEndian.PutUint16(header[52:], 64) // header size
	if err := os.WriteFile(path, header, 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeTF stands for Terraform on one stack: applying creates the stack in the
// fake cloud, and the state lists its resources. The state is an object in the
// state bucket, as with the real one, or a file in the stack's directory when
// there is no remote.
type fakeTF struct {
	h      *harness
	stack  string
	dir    string
	remote *tf.Remote
	next   tf.Vars
}

// fakeState is a Terraform state of the given resource addresses, in the shape
// Terraform writes: the fake keeps it and stackstate reads it.
func fakeState(addresses ...string) []byte {
	type resource struct {
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Name    string `json:"name"`
		Address string `json:"address"`
	}
	state := struct {
		Version   int        `json:"version"`
		Resources []resource `json:"resources"`
	}{Version: 4, Resources: []resource{}}
	for _, a := range addresses {
		typ, name, _ := strings.Cut(a, ".")
		name, _, _ = strings.Cut(name, "[")
		state.Resources = append(state.Resources, resource{Mode: "managed", Type: typ, Name: name, Address: a})
	}
	data, err := json.Marshal(state)
	if err != nil {
		panic(err)
	}
	return data
}

// read is the state: the object in the fake state bucket, or the file in the
// directory when there is no remote.
func (f *fakeTF) read() []byte {
	if f.remote == nil {
		data, _ := os.ReadFile(filepath.Join(f.dir, "terraform.tfstate"))
		return data
	}
	var data []byte
	f.h.cloud.Update(func() { data = f.h.cloud.Buckets[f.remote.Bucket][f.remote.Key].Data })
	return data
}

func (f *fakeTF) state() []string {
	data := f.read()
	if len(data) == 0 {
		return nil
	}
	var st struct {
		Resources []struct {
			Address string `json:"address"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(data, &st); err != nil {
		f.h.t.Error(err)
	}
	var out []string
	for _, r := range st.Resources {
		out = append(out, r.Address)
	}
	return out
}

func (f *fakeTF) setState(resources []string) error {
	data := fakeState(resources...)
	if f.remote == nil {
		return os.WriteFile(filepath.Join(f.dir, "terraform.tfstate"), data, 0o600)
	}
	f.h.cloud.Update(func() {
		if b, ok := f.h.cloud.Buckets[f.remote.Bucket]; ok {
			b[f.remote.Key] = awsfake.Object{Data: data}
		}
	})
	return nil
}

func (f *fakeTF) Plan(_ context.Context, v tf.Vars) (tf.Plan, error) {
	f.next = v
	f.h.mu.Lock()
	f.h.planned = v
	f.h.mu.Unlock()
	var p tf.Plan
	applied, _, err := tf.Deployed(f.dir)
	if err != nil {
		return p, err
	}
	state := f.state()
	switch {
	case len(state) == 0:
		p.Create = []string{"aws_autoscaling_group.gpu", "aws_security_group.gpu"}
		if v.CreateBucket {
			p.Create = append(p.Create, "aws_s3_bucket.models[0]")
		}
	case !reflect.DeepEqual(applied, v) || f.h.otherModule:
		p.Update = []string{"aws_launch_template.gpu"}
	}
	return p, nil
}

func (f *fakeTF) Apply(ctx context.Context) error {
	f.h.count(&f.h.applies)
	v := f.next
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(f.dir, "stack.tfvars.json"), data, 0o600); err != nil {
		return err
	}
	if f.remote != nil {
		if err := f.remote.SaveVars(ctx, data); err != nil {
			return err
		}
	}
	resources := []string{"aws_autoscaling_group.gpu", "aws_security_group.gpu"}
	cloud := f.h.cloud
	name := awsx.GroupName(f.stack)
	cloud.Update(func() {
		bucket := awsx.BucketName(awsfake.Account, v.Region)
		if v.CreateBucket {
			resources = append(resources, "aws_s3_bucket.models[0]")
			if _, ok := cloud.Buckets[bucket]; !ok {
				cloud.Buckets[bucket] = map[string]awsfake.Object{}
			}
		}
		g, ok := cloud.Groups[name]
		if !ok {
			g = &awsfake.Group{TemplateVersion: "1"}
			cloud.Groups[name] = g
		} else {
			version, _ := strconv.Atoi(g.TemplateVersion)
			g.TemplateVersion = strconv.Itoa(version + 1)
		}
		g.Types = slices.Clone(v.InstanceTypes)
		cloud.SecurityGroups[name] = "sg-" + f.stack
	})
	return f.setState(resources)
}

func (f *fakeTF) Resources(context.Context) ([]string, error) { return f.state(), nil }

func (f *fakeTF) Forget(_ context.Context, addresses []string) error {
	return f.setState(slices.DeleteFunc(f.state(), func(a string) bool { return slices.Contains(addresses, a) }))
}

func (f *fakeTF) Destroy(context.Context) error {
	f.h.count(&f.h.destroys)
	state := f.state()
	cloud := f.h.cloud
	name := awsx.GroupName(f.stack)
	var failed error
	cloud.Update(func() {
		delete(cloud.Groups, name)
		delete(cloud.SecurityGroups, name)
		cloud.Rules = nil
		if slices.ContainsFunc(state, func(a string) bool { return strings.HasPrefix(a, "aws_s3_bucket") }) {
			bucket := awsx.BucketName(awsfake.Account, testRegion)
			if len(cloud.Buckets[bucket]) > 0 {
				failed = errors.New("BucketNotEmpty")
				return
			}
			delete(cloud.Buckets, bucket)
		}
	})
	if failed != nil {
		return failed
	}
	return f.setState([]string{})
}

// gpuCatalog is the CPU model plus one GPU model (the team tier's Qwen4),
// pinned to a made-up repo, revision and image; the other GPU variants are
// dropped, so tests see two deployable models. The CPU model is the trial
// one, which is not a tier the CLI offers: it is the local CPU backend and
// the weights-mirror instance.
func gpuCatalog(t *testing.T) catalogLoader {
	t.Helper()
	cpuOnly := cpuOnlyCatalog(t)
	return func() (*catalog.Catalog, error) {
		c, err := cpuOnly()
		if err != nil {
			return nil, err
		}
		var kept []catalog.Model
		for _, m := range c.Models {
			switch m.Tier {
			case catalog.TierTeam:
				if m.Family != "qwen4-35b" {
					continue
				}
				m.HFRepo = "Qwen/Test-35B-FP8"
				m.Revision = strings.Repeat("c", 40)
				m.Image = "vllm/vllm-openai:v0.35.0@sha256:" + strings.Repeat("d", 64)
				kept = append(kept, m)
			case catalog.TierTrial:
				kept = append(kept, m)
			}
		}
		c.Models = kept
		return c, nil
	}
}

// cpuOnlyCatalog is the catalog with only its CPU model pinned, as it was
// before Phase 9: most tests are about one model that can be deployed.
func cpuOnlyCatalog(t *testing.T) catalogLoader {
	t.Helper()
	return func() (*catalog.Catalog, error) {
		c, err := models.Load()
		if err != nil {
			return nil, err
		}
		for i := range c.Models {
			if c.Models[i].Tier != catalog.TierTrial {
				c.Models[i].Revision, c.Models[i].Image = "", ""
			}
		}
		return c, nil
	}
}

// fastClock moves a minute on at every look.
func fastClock() func() time.Time {
	var mu sync.Mutex
	now := time.Now()
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Minute)
		return now
	}
}

func TestTheStarter(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "vramless.exe")
	env := cloudEnv{goos: "windows"}
	if got := env.starter(exe); got != "" {
		t.Errorf("without vramless-app.exe: %q", got)
	}
	app := filepath.Join(dir, "vramless-app.exe")
	if err := os.WriteFile(app, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := env.starter(exe); got != app {
		t.Errorf("starter = %q, want %q", got, app)
	}
	env.goos = "linux"
	if got := env.starter(exe); got != "" {
		t.Errorf("on Linux: %q", got)
	}
}

func TestCantStart(t *testing.T) {
	denied := &fs.PathError{Op: "open", Path: "app.log", Err: fs.ErrPermission}
	if got := cantStart(denied).Error(); !strings.Contains(got, "antivirus") || !strings.Contains(got, "app.log") {
		t.Errorf("a file it may not write: %q", got)
	}
	if got := cantStart(errors.New("disk full")).Error(); strings.Contains(got, "antivirus") || !strings.Contains(got, "disk full") {
		t.Errorf("another error: %q", got)
	}
}
