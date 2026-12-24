package terraform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/agent"
)

const bucket = "vramless-" + accountID + "-ca-central-1-models"

// cpuVars are the required inputs, for the catalog's cpu profile and dev-tiny.
func cpuVars(more map[string]any) map[string]any {
	vars := map[string]any{
		"stack":            "dev",
		"vramless_version": "v0.0.1-test",
		"client_cidr":      "203.0.113.7/32",
		"gpu_profile":      "cpu",
		"instance_types":   []string{"m7i.xlarge", "m6i.xlarge"},
		"root_gb":          40,
		"model_repo":       "Qwen/Qwen2.5-Coder-1.5B-Instruct",
		"model_revision":   "2e1fd397ee46e1388853d2af2c993145b0f1098a",
		"served_name":      "dev-tiny",
		"engine_image":     "vllm/vllm-openai-cpu:v0.35.0@sha256:" + strings.Repeat("a", 64),
		"engine_args":      []string{"--model", "s3://bucket/models/m", "--max-model-len", "32768"},
	}
	maps.Copy(vars, more)
	return vars
}

// ec2Description is what EC2 accepts in a security group or rule description.
var ec2Description = regexp.MustCompile(`^[A-Za-z0-9 ._\-:/()#,@\[\]+=&;{}!$*]{0,255}$`)

// forbidden resources bill while nothing is running (PLAN.md, Phase 6).
var forbidden = regexp.MustCompile(`^aws_(nat_gateway|lb|alb|elb|eip|eip_association)$|^aws_(lb|alb)_`)

// untagged are the types in the module that have no tags in AWS.
var untagged = []string{
	"aws_route", "aws_route_table_association", "aws_iam_role_policy",
	"aws_s3_bucket_public_access_block", "aws_s3_bucket_server_side_encryption_configuration",
	"aws_s3_bucket_lifecycle_configuration",
}

func TestSoloPlan(t *testing.T) {
	m := newModule(t, filepath.Join("solo"))

	t.Run("cpu defaults", func(t *testing.T) {
		p := m.plan(t, cpuVars(nil))
		checkNothingBillsWhileIdle(t, p)
		checkTags(t, p, "dev")
		checkNetwork(t, p)
		checkAutoScalingGroup(t, p, []string{"m7i.xlarge", "m6i.xlarge"})
		checkLaunchTemplate(t, p, 40)
		checkStorage(t, p)
		checkIAM(t, p, "dev")

		if got := m.aws.readParameters(); !slices.Contains(got, "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64") {
			t.Errorf("the cpu profile read %v, want the Amazon Linux 2023 AMI", got)
		}
		for _, typ := range []string{"aws_fis_experiment_template", "aws_budgets_budget"} {
			if n := len(p.managed(typ)); n != 0 {
				t.Errorf("%s: %d planned by default, want none", typ, n)
			}
		}
		for name, want := range map[string]string{
			"asg_name": "vramless-dev-gpu", "bucket": bucket, "log_group": "vramless-dev-gpu", "region": "ca-central-1",
		} {
			if got := p.PlannedValues.Outputs[name].Value; got != want {
				t.Errorf("output %s = %v, want %q", name, got, want)
			}
		}

		if got := p.PlannedValues.Outputs["zones"].Value; !slices.Equal(toStrings(got), []string{"ca-central-1a", "ca-central-1b", "ca-central-1d", "ca-central-1e"}) {
			t.Errorf("zones = %v, want every subnet's zone", got)
		}

		script, files := userData(t, p)
		checkBoot(t, script, files)
		if want := "--model\ns3://bucket/models/m\n--max-model-len\n32768\n"; files["/etc/vramless/engine.args"] != want {
			t.Errorf("engine.args = %q, want %q", files["/etc/vramless/engine.args"], want)
		}
		if strings.Contains(script, "sha256sum") {
			t.Error("user data checks the agent's hash although none was given")
		}
		if !strings.Contains(script, "source_url='s3://"+bucket+"/agent/v0.0.1-test/vramless-agent'") {
			t.Error("user data doesn't download the agent from the models bucket")
		}
		// vLLM streams the weights from S3: nothing is copied to the instance.
		if !strings.Contains(files["/etc/vramless/boot.env"], "VRAMLESS_ENGINE=vllm\n") || strings.Contains(script, "instance store") {
			t.Errorf("a vLLM model gets llama.cpp's setup:\n%s", files["/etc/vramless/boot.env"])
		}
		if env := files["/etc/vramless/agent.env"]; !strings.Contains(env, "VRAMLESS_MODEL_FILES=\n") || !strings.Contains(env, "VRAMLESS_MODEL_DIR=\n") {
			t.Errorf("agent.env names files or a local directory for vLLM:\n%s", files["/etc/vramless/agent.env"])
		}
	})

	t.Run("llama.cpp on an L4 or a T4", func(t *testing.T) {
		p := m.plan(t, cpuVars(map[string]any{
			"gpu_profile":    "budget-gpu",
			"instance_types": []string{"g6.4xlarge", "g6.2xlarge", "gr6.4xlarge", "g4dn.4xlarge"},
			"root_gb":        120,
			"engine":         "llamacpp",
			"engine_image":   "ghcr.io/ggml-org/llama.cpp:server-cuda@sha256:" + strings.Repeat("c", 64),
			"engine_args":    []string{"--alias", "vramless/budget", "--model", "/models/Q4/m-00001-of-00002.gguf"},
			"model_files":    []string{"Q4/*"},
		}))
		// g6 is in all four zones, gr6 and g4dn not: the group uses the
		// four, and each zone launches the types it has.
		checkMixedZonesGroup(t, p, []string{"g6.4xlarge", "g6.2xlarge", "gr6.4xlarge", "g4dn.4xlarge"})
		if got := p.PlannedValues.Outputs["zones"].Value; !slices.Equal(toStrings(got), []string{"ca-central-1a", "ca-central-1b", "ca-central-1d", "ca-central-1e"}) {
			t.Errorf("zones = %v, want every subnet's zone", got)
		}
		if lt := p.one(t, "aws_launch_template"); lt["instance_type"] != nil {
			t.Errorf("the launch template names %v: the group chooses the type", lt["instance_type"])
		}
		script, files := userData(t, p)
		checkBoot(t, script, files)
		for _, want := range [][2]string{
			{"/etc/vramless/boot.env", "VRAMLESS_ENGINE=llamacpp"},
			{"/etc/vramless/boot.env", "VRAMLESS_MODEL_DIR=/opt/vramless/models"},
			{"/etc/vramless/agent.env", "VRAMLESS_MODEL_FILES=Q4/*"},
			{"/etc/vramless/agent.env", "VRAMLESS_MODEL_DIR=/opt/vramless/models"},
			{"/etc/vramless/engine.args", "--alias\nvramless/budget\n--model\n/models/Q4/m-00001-of-00002.gguf"},
		} {
			if !strings.Contains(files[want[0]], want[1]+"\n") {
				t.Errorf("%s lacks %s", want[0], want[1])
			}
		}
		// The model goes to the instance store, mounted before the agent
		// starts copying.
		mount, agent := strings.Index(script, "mount -o noatime \"$store\" '/opt/vramless/models'"), strings.Index(script, "systemctl enable --now vramless-agent.service")
		if mount < 0 || agent < mount || !strings.Contains(script, "mount --bind /opt/dlami/nvme/vramless-models '/opt/vramless/models'") {
			t.Errorf("user data doesn't mount the instance store at /opt/vramless/models before starting the agent:\n%s", script)
		}
		if engine := files["/usr/local/bin/vramless-engine"]; !strings.Contains(engine, `--volume "$VRAMLESS_MODEL_DIR:/models:ro"`) {
			t.Error("vramless-engine doesn't give llama.cpp the model's directory")
		}
	})

	t.Run("an explicit Spot strategy", func(t *testing.T) {
		// m7i and m6i are in every zone, where the module would choose
		// capacity-optimized-prioritized: the profile's strategy wins.
		p := m.plan(t, cpuVars(map[string]any{"spot_allocation_strategy": "price-capacity-optimized"}))
		dist := at(t, p.one(t, "aws_autoscaling_group"), "mixed_instances_policy", 0, "instances_distribution", 0)
		if got := at(t, dist, "spot_allocation_strategy"); got != "price-capacity-optimized" {
			t.Errorf("spot_allocation_strategy = %v, want the profile's price-capacity-optimized", got)
		}
	})

	t.Run("Strata on the budget profile, price-capacity-optimized", func(t *testing.T) {
		types := []string{"g6.4xlarge", "gr6.4xlarge"}
		p := m.plan(t, cpuVars(map[string]any{
			"gpu_profile":              "budget-gpu",
			"instance_types":           types,
			"root_gb":                  120,
			"spot_allocation_strategy": "price-capacity-optimized",
			"engine":                   "strata",
			"engine_image":             "ghcr.io/niko1221/strata:0.2.33-cuda12@sha256:" + strings.Repeat("d", 64),
			"engine_args":              []string{"FAMILY=qwen4-35b-a3b", "MODEL=UD-IQ4_XS", "CONTEXT=524288"},
			"model_files":              []string{"m-IQ3_XXS-00001-of-00002.gguf", "ngram/m-Q8_0.gguf"},
			"engine_links":             map[string]string{"m-IQ3_XXS-00002-of-00002.gguf": "ngram/m-Q8_0.gguf"},
		}))
		checkMixedZonesGroup(t, p, types)
		script, files := userData(t, p)
		checkBoot(t, script, files)
		for _, want := range [][2]string{
			{"/etc/vramless/boot.env", "VRAMLESS_ENGINE=strata"},
			{"/etc/vramless/boot.env", "VRAMLESS_MODEL_DIR=/opt/vramless/models"},
			{"/etc/vramless/boot.env", "VRAMLESS_ENGINE_KEY=/run/vramless/engine-key"},
			{"/etc/vramless/agent.env", "VRAMLESS_MODEL_DIR=/opt/vramless/models"},
			{"/etc/vramless/agent.env", "VRAMLESS_ENGINE_KEY_FILE=/run/vramless/engine-key"},
			{"/etc/vramless/engine.args", "FAMILY=qwen4-35b-a3b\nMODEL=UD-IQ4_XS\nCONTEXT=524288"},
			{"/etc/vramless/engine.links", "m-IQ3_XXS-00002-of-00002.gguf ngram/m-Q8_0.gguf"},
		} {
			if !strings.Contains(files[want[0]], want[1]+"\n") {
				t.Errorf("%s lacks %s", want[0], want[1])
			}
		}
		if !strings.Contains(script, "mount -o noatime \"$store\" '/opt/vramless/models'") {
			t.Error("user data doesn't mount the instance store for Strata's files")
		}
		engine := files["/usr/local/bin/vramless-engine"]
		for _, want := range []string{"MODEL_PATH=/models/.strata-files", "API_KEY_FILE=/run/secrets/engine-key", "--env \"$a\""} {
			if !strings.Contains(engine, want) {
				t.Errorf("vramless-engine lacks %s for Strata", want)
			}
		}
	})

	t.Run("gpu with chaos and budget", func(t *testing.T) {
		p := m.plan(t, cpuVars(map[string]any{
			"stack":          "gpu",
			"gpu_profile":    "rtxpro6000-96g",
			"instance_types": []string{"g7e.2xlarge"},
			"root_gb":        150,
			"agent_source":   "https://example.com/vramless-agent",
			"agent_sha256":   strings.Repeat("b", 64),
			"enable_chaos":   true,
			"budget_usd":     50,
			"budget_email":   "owner@example.com",
		}))
		checkNothingBillsWhileIdle(t, p)
		checkTags(t, p, "gpu")
		checkAutoScalingGroup(t, p, []string{"g7e.2xlarge"})
		checkLaunchTemplate(t, p, 150)
		// g7e is in one zone: the group launches there only.
		if got := p.PlannedValues.Outputs["zones"].Value; !slices.Equal(toStrings(got), []string{"ca-central-1a"}) {
			t.Errorf("zones = %v, want ca-central-1a only", got)
		}

		if got := m.aws.readParameters(); !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "base-oss-nvidia-driver-gpu-amazon-linux-2023") }) {
			t.Errorf("a GPU profile read %v, want the Deep Learning AMI", got)
		}
		fis := p.one(t, "aws_fis_experiment_template")
		if got := at(t, fis, "action", 0, "action_id"); got != "aws:ec2:send-spot-instance-interruptions" {
			t.Errorf("chaos action = %v", got)
		}
		if got := at(t, fis, "target", 0, "resource_tag", 0, "value"); got != "gpu" {
			t.Errorf("chaos targets the stack tag %v, want gpu", got)
		}
		budget := p.one(t, "aws_budgets_budget")
		if got := at(t, budget, "cost_filter", 0, "values", 0); got != "user:vramless:stack$gpu" {
			t.Errorf("budget filter = %v", got)
		}

		script, files := userData(t, p)
		checkBoot(t, script, files)
		if !strings.Contains(script, strings.Repeat("b", 64)+"  $agent") {
			t.Error("user data doesn't check the agent's hash")
		}
		if !strings.Contains(files["/etc/vramless/boot.env"], "VRAMLESS_ACCELERATOR=gpu\n") {
			t.Error("boot.env doesn't say the instance has a GPU")
		}
	})

	t.Run("no client address", func(t *testing.T) {
		vars := cpuVars(nil)
		delete(vars, "client_cidr")
		p := m.plan(t, vars)
		for _, r := range p.ResourceChanges {
			if r.Type == "aws_vpc_security_group_ingress_rule" {
				t.Errorf("%s planned although no client_cidr was given: nothing may get in", r.Address)
			}
		}
	})

	t.Run("existing bucket", func(t *testing.T) {
		p := m.plan(t, cpuVars(map[string]any{"create_bucket": false}))
		for _, r := range p.ResourceChanges {
			if strings.HasPrefix(r.Type, "aws_s3_bucket") {
				t.Errorf("%s planned although create_bucket is false", r.Address)
			}
		}
		if got := p.PlannedValues.Outputs["bucket"].Value; got != bucket {
			t.Errorf("output bucket = %v, want %s", got, bucket)
		}
	})

	t.Run("a type in no zone", func(t *testing.T) {
		_, output, err := m.tryPlan(t, cpuVars(map[string]any{"instance_types": []string{"m7i.xlarge", "none.xlarge"}}))
		flat := strings.Join(strings.Fields(output), " ") // terraform wraps its messages
		if err == nil || !strings.Contains(flat, "No zone of this stack's subnets offers none.xlarge") {
			t.Errorf("planned a type no zone offers: %v\n%s", err, output)
		}
	})

	t.Run("team table", func(t *testing.T) {
		// A solo stack has no team table.
		solo := m.plan(t, cpuVars(nil))
		for _, r := range solo.ResourceChanges {
			if r.Type == "aws_dynamodb_table" {
				t.Errorf("%s planned although team is false", r.Address)
			}
		}
		if got := solo.PlannedValues.Outputs["team_table"].Value; got != "" {
			t.Errorf("solo output team_table = %v, want empty", got)
		}

		// A team stack adds it: on-demand, keyed by pk, tagged, and the output
		// names it. No per-member IAM: the account is the trust boundary.
		p := m.plan(t, cpuVars(map[string]any{"team": true}))
		table := p.one(t, "aws_dynamodb_table")
		if got := table["name"]; got != "vramless-dev-team" {
			t.Errorf("table name = %v, want vramless-dev-team", got)
		}
		if got := table["billing_mode"]; got != "PAY_PER_REQUEST" {
			t.Errorf("billing_mode = %v, want PAY_PER_REQUEST", got)
		}
		if got := table["hash_key"]; got != "pk" {
			t.Errorf("hash_key = %v, want pk", got)
		}
		if got := p.PlannedValues.Outputs["team_table"].Value; got != "vramless-dev-team" {
			t.Errorf("output team_table = %v, want vramless-dev-team", got)
		}
		for _, r := range p.ResourceChanges {
			if r.Type == "aws_iam_user" || r.Type == "aws_iam_group" {
				t.Errorf("%s: a team stack makes no per-member IAM", r.Address)
			}
		}
		checkTags(t, p, "dev")
	})

	t.Run("rejected inputs", func(t *testing.T) {
		for _, tc := range []struct {
			name, variable string
			value          any
		}{
			{"open to the world", "client_cidr", "0.0.0.0/0"},
			{"a whole network", "client_cidr", "203.0.113.0/24"},
			{"a long stack name", "stack", strings.Repeat("a", 21)},
			{"an unpinned image", "engine_image", "vllm/vllm-openai:latest"},
			{"a branch as revision", "model_revision", "main"},
			{"a line break in an argument", "engine_args", []string{"--a\nb"}},
			{"an unknown engine", "engine", "tgi"},
			{"an unknown Spot strategy", "spot_allocation_strategy", "cheapest"},
			{"a link out of the model's folder", "engine_links", map[string]string{"x.gguf": "../etc/passwd"}},
			{"a comma in a file pattern", "model_files", []string{"a,b"}},
			{"a quote in the agent URL", "agent_source", "https://example.com/'; true"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, output, err := m.tryPlan(t, cpuVars(map[string]any{tc.variable: tc.value}))
				if err == nil {
					t.Fatalf("%s = %q was accepted", tc.variable, tc.value)
				}
				if !strings.Contains(output, "Invalid value for variable") || !strings.Contains(output, tc.variable) {
					t.Errorf("want a validation error for %s, got:\n%s", tc.variable, output)
				}
			})
		}
	})
}

func checkNothingBillsWhileIdle(t *testing.T, p *plan) {
	t.Helper()
	if len(p.ResourceChanges) == 0 {
		t.Fatal("the plan is empty")
	}
	for _, r := range p.ResourceChanges {
		if forbidden.MatchString(r.Type) {
			t.Errorf("%s: the solo stack must not have it", r.Address)
		}
		// An interface endpoint bills by the hour; a gateway endpoint is free.
		if r.Type == "aws_vpc_endpoint" && r.Change.After["vpc_endpoint_type"] != "Gateway" {
			t.Errorf("%s: type %v, want Gateway", r.Address, r.Change.After["vpc_endpoint_type"])
		}
	}
	// The configuration also lists what these variables left out (count = 0).
	for _, r := range p.Configuration.RootModule.Resources {
		if forbidden.MatchString(r.Type) {
			t.Errorf("the module declares a %s", r.Type)
		}
	}
	if n := len(p.Configuration.RootModule.ModuleCalls); n != 0 {
		t.Errorf("the module calls %d modules; this test would not see their resources", n)
	}
}

func checkTags(t *testing.T, p *plan, stack string) {
	t.Helper()
	want := map[string]any{"vramless:stack": stack, "vramless:version": "v0.0.1-test", "vramless:managed": "true"}
	has := func(address string, tags map[string]any) {
		for k, v := range want {
			if tags[k] != v {
				t.Errorf("%s: tag %s = %v, want %v", address, k, tags[k], v)
			}
		}
	}
	for _, r := range p.ResourceChanges {
		if r.Mode != "managed" || slices.Contains(untagged, r.Type) {
			continue
		}
		if r.Type == "aws_autoscaling_group" {
			tags := map[string]any{}
			for _, tag := range at(t, r.Change.After, "tag").([]any) {
				if at(t, tag, "propagate_at_launch") != true {
					t.Errorf("%s: tag %v doesn't reach instances", r.Address, at(t, tag, "key"))
				}
				tags[fmt.Sprint(at(t, tag, "key"))] = at(t, tag, "value")
			}
			has(r.Address, tags)
			continue
		}
		tags, ok := r.Change.After["tags_all"].(map[string]any)
		if !ok {
			t.Errorf("%s: no tags", r.Address)
			continue
		}
		has(r.Address, tags)
	}

	launched := map[string]bool{}
	for _, spec := range at(t, p.one(t, "aws_launch_template"), "tag_specifications").([]any) {
		kind := fmt.Sprint(at(t, spec, "resource_type"))
		launched[kind] = true
		has("launch template "+kind, at(t, spec, "tags").(map[string]any))
	}
	for _, kind := range []string{"instance", "volume", "network-interface"} {
		if !launched[kind] {
			t.Errorf("the launch template doesn't tag the %s", kind)
		}
	}
}

func checkNetwork(t *testing.T, p *plan) {
	t.Helper()
	if got := p.one(t, "aws_vpc")["cidr_block"]; got != "10.42.0.0/16" {
		t.Errorf("VPC = %v", got)
	}
	zones := map[any]any{}
	for _, s := range p.managed("aws_subnet") {
		zones[s.Change.After["availability_zone"]] = s.Change.After["cidr_block"]
	}
	want := map[any]any{"ca-central-1a": "10.42.0.0/24", "ca-central-1b": "10.42.1.0/24", "ca-central-1d": "10.42.2.0/24", "ca-central-1e": "10.42.3.0/24"}
	if !maps.Equal(zones, want) {
		t.Errorf("subnets = %v, want %v", zones, want)
	}

	in := p.one(t, "aws_vpc_security_group_ingress_rule")
	out := p.one(t, "aws_vpc_security_group_egress_rule")
	for _, rule := range []struct {
		name string
		got  map[string]any
		cidr string
	}{{"inbound", in, "203.0.113.7/32"}, {"outbound", out, "0.0.0.0/0"}} {
		if rule.got["cidr_ipv4"] != rule.cidr || rule.got["from_port"] != 443.0 || rule.got["to_port"] != 443.0 || rule.got["ip_protocol"] != "tcp" {
			t.Errorf("%s rule = %v, want tcp 443 with %s", rule.name, rule.got, rule.cidr)
		}
	}
	// EC2 refuses other characters only at apply time.
	for _, r := range p.ResourceChanges {
		if !strings.HasPrefix(r.Type, "aws_security_group") && !strings.HasPrefix(r.Type, "aws_vpc_security_group_") {
			continue
		}
		if d, _ := r.Change.After["description"].(string); !ec2Description.MatchString(d) {
			t.Errorf("%s: EC2 doesn't accept the description %q", r.Address, d)
		}
	}
	// Any other way of adding a rule would widen what was just checked.
	if n := len(p.managed("aws_security_group_rule")); n != 0 {
		t.Errorf("%d aws_security_group_rule resources, want none", n)
	}
	for _, typ := range []string{"aws_security_group", "aws_default_security_group"} {
		for _, key := range []string{"ingress", "egress"} {
			if rules, ok := p.one(t, typ)[key].([]any); ok && len(rules) != 0 {
				t.Errorf("%s has inline %s rules: %v", typ, key, rules)
			}
		}
	}
}

func checkAutoScalingGroup(t *testing.T, p *plan, types []string) {
	t.Helper()
	g := p.one(t, "aws_autoscaling_group")
	for key, want := range map[string]any{"min_size": 0.0, "max_size": 1.0, "desired_capacity": 0.0, "capacity_rebalance": true} {
		if g[key] != want {
			t.Errorf("auto scaling group %s = %v, want %v", key, g[key], want)
		}
	}
	dist := at(t, g, "mixed_instances_policy", 0, "instances_distribution", 0)
	for key, want := range map[string]any{
		"spot_allocation_strategy":                 "capacity-optimized-prioritized",
		"on_demand_base_capacity":                  0.0,
		"on_demand_percentage_above_base_capacity": 0.0,
	} {
		if got := at(t, dist, key); got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	var got []string
	for _, o := range at(t, g, "mixed_instances_policy", 0, "launch_template", 0, "override").([]any) {
		got = append(got, fmt.Sprint(at(t, o, "instance_type")))
	}
	if !slices.Equal(got, types) {
		t.Errorf("instance types = %v, want %v in that order", got, types)
	}
}

// checkMixedZonesGroup checks a group whose types aren't all in every zone:
// it lists them as allowed types, and AWS chooses per zone.
func checkMixedZonesGroup(t *testing.T, p *plan, types []string) {
	t.Helper()
	g := p.one(t, "aws_autoscaling_group")
	dist := at(t, g, "mixed_instances_policy", 0, "instances_distribution", 0)
	for key, want := range map[string]any{
		"spot_allocation_strategy":                 "price-capacity-optimized",
		"on_demand_allocation_strategy":            "lowest-price",
		"on_demand_base_capacity":                  0.0,
		"on_demand_percentage_above_base_capacity": 0.0,
	} {
		if got := at(t, dist, key); got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	overrides := at(t, g, "mixed_instances_policy", 0, "launch_template", 0, "override").([]any)
	if len(overrides) != 1 {
		t.Fatalf("%d overrides, want one with the allowed types", len(overrides))
	}
	if typ := at(t, overrides[0], "instance_type"); typ != nil && typ != "" {
		t.Errorf("the override names %v", typ)
	}
	// The provider refuses a minimum under 1, but only on apply.
	for _, key := range []string{"vcpu_count", "memory_mib"} {
		if min, _ := at(t, overrides[0], "instance_requirements", 0, key, 0, "min").(float64); min < 1 {
			t.Errorf("instance_requirements %s min = %v, want at least 1", key, min)
		}
	}
	if got := toStrings(at(t, overrides[0], "instance_requirements", 0, "allowed_instance_types")); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(types))) {
		t.Errorf("allowed types = %v, want %v", got, types)
	}
}

func checkLaunchTemplate(t *testing.T, p *plan, rootGB float64) {
	t.Helper()
	lt := p.one(t, "aws_launch_template")
	if lt["image_id"] != fakeAMI {
		t.Errorf("image_id = %v, want the SSM parameter's value", lt["image_id"])
	}
	if key, ok := lt["key_name"].(string); ok && key != "" {
		t.Errorf("key pair %q: there is no SSH", key)
	}
	imds := at(t, lt, "metadata_options", 0)
	if at(t, imds, "http_tokens") != "required" || at(t, imds, "http_put_response_hop_limit") != 2.0 {
		t.Errorf("metadata options = %v, want IMDSv2 with hop limit 2", imds)
	}
	ebs := at(t, lt, "block_device_mappings", 0, "ebs", 0)
	if at(t, ebs, "volume_type") != "gp3" || at(t, ebs, "encrypted") != "true" || at(t, ebs, "volume_size") != rootGB {
		t.Errorf("root volume = %v, want %v GiB of encrypted gp3", ebs, rootGB)
	}
}

func checkStorage(t *testing.T, p *plan) {
	t.Helper()
	if got := p.one(t, "aws_s3_bucket")["bucket"]; got != bucket {
		t.Errorf("bucket = %v, want %s", got, bucket)
	}
	block := p.one(t, "aws_s3_bucket_public_access_block")
	for _, key := range []string{"block_public_acls", "block_public_policy", "ignore_public_acls", "restrict_public_buckets"} {
		if block[key] != true {
			t.Errorf("%s = %v, want true", key, block[key])
		}
	}
	sse := p.one(t, "aws_s3_bucket_server_side_encryption_configuration")
	if got := at(t, sse, "rule", 0, "apply_server_side_encryption_by_default", 0, "sse_algorithm"); got != "AES256" {
		t.Errorf("bucket encryption = %v, want SSE-S3", got)
	}
	lifecycle := p.one(t, "aws_s3_bucket_lifecycle_configuration")
	at(t, lifecycle, "rule", 0, "abort_incomplete_multipart_upload", 0, "days_after_initiation")
	if got := p.one(t, "aws_cloudwatch_log_group")["retention_in_days"]; got != 7.0 {
		t.Errorf("log retention = %v days, want 7", got)
	}
}

// checkIAM pins the instance's permissions: anything added shows up here.
func checkIAM(t *testing.T, p *plan, stack string) {
	t.Helper()
	var doc struct {
		Statement []struct {
			Sid       string
			Effect    string
			Action    any
			Resource  any
			Condition map[string]map[string]any
		}
	}
	if err := json.Unmarshal([]byte(p.one(t, "aws_iam_role_policy")["policy"].(string)), &doc); err != nil {
		t.Fatalf("policy: %v", err)
	}

	arn := "ca-central-1:" + accountID
	s3 := "arn:aws:s3:::" + bucket
	want := map[string]struct {
		actions, resources []string
		tagged             bool
	}{
		"ReadModelsAndAgent":     {[]string{"s3:GetObject"}, []string{s3 + "/agent/*", s3 + "/models/*"}, false},
		"ListModelsAndAgent":     {[]string{"s3:ListBucket"}, []string{s3}, false},
		"MirrorModels":           {[]string{"s3:AbortMultipartUpload", "s3:ListMultipartUploadParts", "s3:PutObject"}, []string{s3 + "/models/*"}, false},
		"ReadStackParameters":    {[]string{"ssm:GetParameter"}, []string{"arn:aws:ssm:" + arn + ":parameter/vramless/" + stack + "/*"}, true},
		"PublishCertificateHash": {[]string{"ssm:PutParameter"}, []string{"arn:aws:ssm:" + arn + ":parameter/vramless/" + stack + "/cert-sha256"}, true},
		"WriteLogs":              {[]string{"logs:CreateLogStream", "logs:PutLogEvents"}, []string{"arn:aws:logs:" + arn + ":log-group:vramless-" + stack + "-gpu:*"}, false},
		"ScaleOwnGroup":          {[]string{"autoscaling:SetDesiredCapacity"}, []string{"arn:aws:autoscaling:" + arn + ":autoScalingGroup:*:autoScalingGroupName/vramless-" + stack + "-gpu"}, true},
	}
	if len(doc.Statement) != len(want) {
		t.Errorf("the policy has %d statements, want %d", len(doc.Statement), len(want))
	}
	for _, s := range doc.Statement {
		w, ok := want[s.Sid]
		if !ok {
			t.Errorf("unexpected statement %q", s.Sid)
			continue
		}
		if s.Effect != "Allow" {
			t.Errorf("%s: effect %s", s.Sid, s.Effect)
		}
		if got := stringSet(s.Action); !slices.Equal(got, w.actions) {
			t.Errorf("%s: actions %v, want %v", s.Sid, got, w.actions)
		}
		if got := stringSet(s.Resource); !slices.Equal(got, w.resources) {
			t.Errorf("%s: resources %v, want %v", s.Sid, got, w.resources)
		}
		if w.tagged && s.Condition["StringEquals"]["aws:ResourceTag/vramless:stack"] != stack {
			t.Errorf("%s: not conditioned on the stack tag: %v", s.Sid, s.Condition)
		}
	}
}

// stringSet reads a policy field that is a string or a list of strings.
func stringSet(v any) []string {
	if s, ok := v.(string); ok {
		return []string{s}
	}
	var out []string
	if l, ok := v.([]any); ok {
		for _, e := range l {
			out = append(out, fmt.Sprint(e))
		}
	}
	slices.Sort(out)
	return out
}

var fileLine = regexp.MustCompile(`(?m)^echo '([A-Za-z0-9+/=]*)' \| base64 --decode >'([^']+)'$`)

// userData decodes the launch template's boot script and the files it writes.
func userData(t *testing.T, p *plan) (string, map[string]string) {
	t.Helper()
	encoded, _ := p.one(t, "aws_launch_template")["user_data"].(string)
	script, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(script) == 0 {
		t.Fatalf("user data: %d bytes, %v", len(script), err)
	}
	if len(script) > 16*1024 {
		t.Errorf("user data is %d bytes; EC2 takes 16 KiB", len(script))
	}
	files := map[string]string{}
	for _, m := range fileLine.FindAllStringSubmatch(string(script), -1) {
		content, err := base64.StdEncoding.DecodeString(m[1])
		if err != nil {
			t.Fatalf("%s: %v", m[2], err)
		}
		files[m[2]] = string(content)
	}
	return string(script), files
}

func checkBoot(t *testing.T, script string, files map[string]string) {
	t.Helper()
	for _, path := range []string{
		"/etc/vramless/agent.env", "/etc/vramless/boot.env", "/etc/vramless/engine.args", "/etc/vramless/engine.links",
		"/usr/local/bin/vramless-engine",
		"/etc/systemd/system/vramless-agent.service", "/etc/systemd/system/vramless-engine.service",
		"/etc/systemd/system/vramless-scale-down.service",
	} {
		if _, ok := files[path]; !ok {
			t.Errorf("user data doesn't write %s", path)
		}
	}
	for _, line := range []string{
		"VRAMLESS_BUCKET=" + bucket, "VRAMLESS_IDLE_TIMEOUT=15m", "VRAMLESS_MAX_UPTIME=12h",
		"VRAMLESS_MODEL=dev-tiny", "VRAMLESS_MODEL_REVISION=2e1fd397ee46e1388853d2af2c993145b0f1098a",
	} {
		if !strings.Contains(files["/etc/vramless/agent.env"], line+"\n") {
			t.Errorf("agent.env lacks %s", line)
		}
	}
	// The agent on the instance accepts the environment it is given.
	env := map[string]string{}
	for line := range strings.SplitSeq(files["/etc/vramless/agent.env"], "\n") {
		name, value, _ := strings.Cut(line, "=")
		env[name] = value
	}
	if _, err := agent.ConfigFromEnv(func(name string) string { return env[name] }); err != nil {
		t.Errorf("agent.env: %v", err)
	}
	if !strings.Contains(script, "trap 'on_error $LINENO' ERR") {
		t.Error("a failed boot doesn't turn the instance off")
	}

	shellCheck(t, "user data", script)
	shellCheck(t, "vramless-engine", files["/usr/local/bin/vramless-engine"])
}

// shellCheck parses a script with bash, and lints it where shellcheck is
// installed (CI).
func shellCheck(t *testing.T, name, script string) {
	t.Helper()
	if strings.Contains(script, "\r") {
		t.Errorf("%s has carriage returns; bash on the instance would fail", name)
	}
	file := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][]string{{"bash", "-n"}, {"shellcheck"}} {
		if _, err := exec.LookPath(c[0]); err != nil {
			t.Logf("%s not installed: %s not checked with it", c[0], name)
			continue
		}
		cmd := exec.CommandContext(context.Background(), c[0], append(c[1:], "script.sh")...) //nolint:gosec // G204: fixed commands
		cmd.Dir = filepath.Dir(file)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s %s: %v\n%s", c[0], name, err, out)
		}
	}
}

// toStrings is a JSON list of strings, or nil.
func toStrings(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}
