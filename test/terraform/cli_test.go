package terraform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/tf"
)

// What `vramless up` does before it asks: write the embedded module into the
// stack's directory, init and plan it with the CLI's variables.
func TestTheCLIPlansTheEmbeddedModule(t *testing.T) {
	if os.Getenv("VRAMLESS_TF_TEST") != "1" {
		t.Skip("set VRAMLESS_TF_TEST=1 to plan the Terraform modules (make tf-test)")
	}
	bin := os.Getenv("VRAMLESS_TERRAFORM")
	if bin == "" {
		bin = "terraform"
	}
	bin, err := exec.LookPath(bin)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "dev")
	f := newFakeAWS(t)
	env := map[string]string{}
	for _, kv := range os.Environ() {
		key, value, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(key)
		if key == "" || strings.HasPrefix(upper, "AWS_") || strings.HasPrefix(upper, "TF_") && upper != "TF_PLUGIN_CACHE_DIR" {
			continue
		}
		env[key] = value
	}
	none := filepath.Join(t.TempDir(), "no-such-file")
	for k, v := range map[string]string{
		"AWS_ACCESS_KEY_ID": "test", "AWS_SECRET_ACCESS_KEY": "test",
		"AWS_ENDPOINT_URL": f.server.URL, "AWS_ENDPOINT_URL_EC2": f.server.URL,
		"AWS_ENDPOINT_URL_SSM": f.server.URL, "AWS_ENDPOINT_URL_STS": f.server.URL,
		"AWS_EC2_METADATA_DISABLED": "true", "AWS_CONFIG_FILE": none,
		"AWS_SHARED_CREDENTIALS_FILE": none, "NO_PROXY": "127.0.0.1,localhost",
	} {
		env[k] = v
	}

	ctx := context.Background()
	w, err := tf.Open(ctx, tf.Options{Exec: bin, Dir: dir, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := w.Resources(ctx); err != nil || len(got) != 0 {
		t.Fatalf("resources before an apply: %v, %v", got, err)
	}
	p, err := w.Plan(ctx, tf.Vars{
		Stack: "dev", Region: "ca-central-1", VramlessVersion: "v0.0.1-test",
		GPUProfile: "cpu", InstanceTypes: []string{"m7i.xlarge", "m6i.xlarge"}, RootGB: 40,
		ModelRepo: "Qwen/Qwen2.5-Coder-1.5B-Instruct", ModelRevision: "2e1fd397ee46e1388853d2af2c993145b0f1098a",
		ServedName: "dev-tiny", EngineImage: "vllm/vllm-openai-cpu:v0.35.0@sha256:" + strings.Repeat("a", 64),
		EngineArgs:  []string{"--model", "s3://bucket/models/m/"},
		IdleTimeout: "15m", MaxUptime: "12h", CreateBucket: true,
	})
	if err != nil {
		log, _ := os.ReadFile(tf.LogPath(dir))
		t.Fatalf("%v\n%s", err, log)
	}
	if !p.Changes() || len(p.Update)+len(p.Delete) != 0 {
		t.Errorf("plan = %+v", p)
	}
	all := strings.Join(p.Create, "\n")
	for _, want := range []string{"aws_autoscaling_group.gpu", "aws_s3_bucket.models[0]", "aws_security_group.gpu"} {
		if !strings.Contains(all, want) {
			t.Errorf("%s isn't planned:\n%s", want, all)
		}
	}
	if strings.Contains(all, "aws_vpc_security_group_ingress_rule") {
		t.Errorf("an inbound rule is planned: the CLI owns it\n%s", all)
	}
	// Planning isn't deploying.
	if v, hasState, err := tf.Deployed(dir); err != nil || hasState || v.Stack != "" {
		t.Errorf("after a plan: %+v, %v, %v", v, hasState, err)
	}
}
