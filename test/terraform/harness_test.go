// Package terraform plans the Terraform modules in deploy/terraform and checks
// the plan JSON. No AWS account is used: every API call goes to a fake on
// loopback, with made-up credentials, and nothing is ever applied.
//
// The tests need terraform and download the AWS provider, so they run only
// with VRAMLESS_TF_TEST=1 (`make tf-test`, and the terraform job in CI).
package terraform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	accountID = "111122223333"
	fakeAMI   = "ami-0123456789abcdef0"
)

// fakeAWS answers the only calls a plan of the solo module needs.
type fakeAWS struct {
	t      *testing.T
	server *httptest.Server

	mu         sync.Mutex
	parameters []string // names read from SSM
}

func newFakeAWS(t *testing.T) *fakeAWS {
	t.Helper()
	f := &fakeAWS{t: t}
	f.server = httptest.NewServer(f)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAWS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Header.Get("X-Amz-Target") == "AmazonSSM.GetParameter" {
		var in struct{ Name string }
		if err := json.Unmarshal(body, &in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.parameters = append(f.parameters, in.Name)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		reply(w, `{"Parameter":{"Name":%q,"Type":"String","Value":%q,"Version":1,"DataType":"text"}}`, in.Name, fakeAMI)
		return
	}

	form := string(body)
	w.Header().Set("Content-Type", "text/xml")
	switch {
	case strings.Contains(form, "Action=GetCallerIdentity"):
		reply(w, `<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult>`+
			`<Arn>arn:aws:iam::%[1]s:user/test</Arn><UserId>test</UserId><Account>%[1]s</Account>`+
			`</GetCallerIdentityResult></GetCallerIdentityResponse>`, accountID)
	case strings.Contains(form, "Action=DescribeAvailabilityZones"):
		// Four zones, out of order: the module takes three.
		var items strings.Builder
		for _, az := range []string{"d", "a", "e", "b"} {
			fmt.Fprintf(&items, `<item><zoneName>ca-central-1%s</zoneName><zoneState>available</zoneState></item>`, az)
		}
		reply(w, `<DescribeAvailabilityZonesResponse xmlns="http://ec2.amazonaws.com/doc/2016-11-15/">`+
			`<availabilityZoneInfo>%s</availabilityZoneInfo></DescribeAvailabilityZonesResponse>`, items.String())
	case strings.Contains(form, "Action=DescribeInstanceTypeOfferings"):
		// As in ca-central-1, g7e is in one zone, g4dn and gr6 in two, and
		// g7 in two (a and d); "none.*" types are in no zone; any other type
		// is in every zone.
		q, err := url.ParseQuery(form)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		typ := q.Get("Filter.1.Value.1")
		zones := []string{"a", "b", "d", "e"}
		switch {
		case strings.HasPrefix(typ, "g7e."):
			zones = []string{"a"}
		case strings.HasPrefix(typ, "g4dn."), strings.HasPrefix(typ, "gr6."):
			zones = []string{"a", "b"}
		case strings.HasPrefix(typ, "g7."):
			zones = []string{"a", "d"}
		case strings.HasPrefix(typ, "none."):
			zones = nil
		}
		var items strings.Builder
		for _, az := range zones {
			fmt.Fprintf(&items, `<item><instanceType>%s</instanceType><locationType>availability-zone</locationType><location>ca-central-1%s</location></item>`, typ, az)
		}
		reply(w, `<DescribeInstanceTypeOfferingsResponse xmlns="http://ec2.amazonaws.com/doc/2016-11-15/">`+
			`<instanceTypeOfferingSet>%s</instanceTypeOfferingSet></DescribeInstanceTypeOfferingsResponse>`, items.String())
	default:
		f.t.Errorf("unexpected AWS call during plan: %s %s %s", r.Method, r.Header.Get("X-Amz-Target"), form)
		http.Error(w, "not faked", http.StatusBadRequest)
	}
}

func reply(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...) // the client notices a short answer
}

func (f *fakeAWS) readParameters() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.parameters)
}

// module is an initialised copy of a Terraform module.
type module struct {
	dir string
	env []string
	bin string
	aws *fakeAWS
}

// newModule copies deploy/terraform/<name> without any local state and runs
// `terraform init` with the committed provider lock.
func newModule(t *testing.T, name string) *module {
	t.Helper()
	if os.Getenv("VRAMLESS_TF_TEST") != "1" {
		t.Skip("set VRAMLESS_TF_TEST=1 to plan the Terraform modules (make tf-test)")
	}
	bin := os.Getenv("VRAMLESS_TERRAFORM")
	if bin == "" {
		bin = "terraform"
	}

	dir := t.TempDir()
	copyModule(t, filepath.Join("..", "..", "deploy", "terraform", name), dir)
	// A module with a remote backend (the site's) plans with local state here.
	if v, err := os.ReadFile(filepath.Join(dir, "versions.tf")); err == nil && strings.Contains(string(v), `backend "s3" {}`) {
		versions := filepath.Join(dir, "versions.tf")
		local := strings.ReplaceAll(string(v), `backend "s3" {}`, "")
		if err := os.WriteFile(versions, []byte(local), 0o600); err != nil { //nolint:gosec // G703: the test's own temporary directory
			t.Fatal(err)
		}
	}

	f := newFakeAWS(t)
	// Drop the caller's AWS and Terraform settings, so that no profile,
	// endpoint or TF_VAR_ reaches the plan.
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "AWS_") || strings.HasPrefix(key, "TF_") && key != "TF_PLUGIN_CACHE_DIR" {
			continue
		}
		env = append(env, kv)
	}
	none := filepath.Join(dir, "no-such-file")
	env = append(env,
		"AWS_ACCESS_KEY_ID=test",
		"AWS_SECRET_ACCESS_KEY=test",
		"AWS_ENDPOINT_URL="+f.server.URL,
		"AWS_ENDPOINT_URL_EC2="+f.server.URL,
		"AWS_ENDPOINT_URL_SSM="+f.server.URL,
		"AWS_ENDPOINT_URL_STS="+f.server.URL,
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_CONFIG_FILE="+none,
		"AWS_SHARED_CREDENTIALS_FILE="+none,
		"NO_PROXY=127.0.0.1,localhost",
		"TF_IN_AUTOMATION=1",
	)

	m := &module{dir: dir, env: env, bin: bin, aws: f}
	if out, err := m.run("init", "-backend=false", "-input=false", "-lockfile=readonly", "-no-color"); err != nil {
		t.Fatalf("terraform init: %v\n%s", err, out)
	}
	return m
}

func copyModule(t *testing.T, src, dst string) {
	t.Helper()
	to, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = to.Close() }()
	from := os.DirFS(src)
	err = fs.WalkDir(from, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".terraform" {
				return fs.SkipDir
			}
			return to.MkdirAll(path, 0o700)
		}
		// A developer's state or variables must not shape the test.
		if strings.Contains(name, ".tfstate") || strings.HasSuffix(name, ".tfvars") {
			return nil
		}
		data, err := fs.ReadFile(from, path)
		if err != nil {
			return err
		}
		return to.WriteFile(path, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copy the module: %v", err)
	}
}

func (m *module) run(args ...string) ([]byte, error) {
	cmd := exec.CommandContext(context.Background(), m.bin, args...) //nolint:gosec // G204: the developer's terraform
	cmd.Dir = m.dir
	cmd.Env = m.env
	return cmd.CombinedOutput()
}

// plan is the part of `terraform show -json` the tests read.
type plan struct {
	ResourceChanges []resourceChange `json:"resource_changes"`
	PlannedValues   struct {
		Outputs map[string]struct {
			Value any `json:"value"`
		} `json:"outputs"`
	} `json:"planned_values"`
	Configuration struct {
		RootModule struct {
			Resources []struct {
				Mode string `json:"mode"`
				Type string `json:"type"`
			} `json:"resources"`
			ModuleCalls map[string]any `json:"module_calls"`
		} `json:"root_module"`
	} `json:"configuration"`
}

type resourceChange struct {
	Address string `json:"address"`
	Mode    string `json:"mode"`
	Type    string `json:"type"`
	Change  struct {
		Actions []string       `json:"actions"`
		After   map[string]any `json:"after"`
	} `json:"change"`
}

// tryPlan plans with the given variables and returns terraform's output on
// failure.
func (m *module) tryPlan(t *testing.T, vars map[string]any) (*plan, string, error) {
	t.Helper()
	data, err := json.Marshal(vars)
	if err != nil {
		t.Fatal(err)
	}
	varFile := filepath.Join(t.TempDir(), "test.tfvars.json")
	if err := os.WriteFile(varFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "plan.bin")
	if output, err := m.run("plan", "-input=false", "-no-color", "-var-file="+varFile, "-out="+out); err != nil {
		return nil, string(output), err
	}
	output, err := m.run("show", "-json", out)
	if err != nil {
		return nil, string(output), err
	}
	var p plan
	if err := json.Unmarshal(output, &p); err != nil {
		t.Fatalf("read the plan JSON: %v", err)
	}
	return &p, "", nil
}

func (m *module) plan(t *testing.T, vars map[string]any) *plan {
	t.Helper()
	p, output, err := m.tryPlan(t, vars)
	if err != nil {
		t.Fatalf("terraform plan: %v\n%s", err, output)
	}
	return p
}

// managed returns the planned resources of one type.
func (p *plan) managed(typ string) []resourceChange {
	var out []resourceChange
	for _, r := range p.ResourceChanges {
		if r.Mode == "managed" && r.Type == typ {
			out = append(out, r)
		}
	}
	return out
}

// one returns the planned values of the only resource of a type.
func (p *plan) one(t *testing.T, typ string) map[string]any {
	t.Helper()
	rs := p.managed(typ)
	if len(rs) != 1 {
		t.Fatalf("%s: got %d in the plan, want 1", typ, len(rs))
	}
	return rs[0].Change.After
}

// at walks nested blocks and attributes: map keys and list indexes.
func at(t *testing.T, v any, path ...any) any {
	t.Helper()
	for i, step := range path {
		switch s := step.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("%v: %T is not an object", path[:i+1], v)
			}
			v = m[s]
		case int:
			l, ok := v.([]any)
			if !ok || s >= len(l) {
				t.Fatalf("%v: no element in %v", path[:i+1], v)
			}
			v = l[s]
		}
	}
	return v
}
