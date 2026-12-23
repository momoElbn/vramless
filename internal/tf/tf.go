// Package tf runs Terraform for the CLI (PLAN.md, Phase 8): it installs the
// pinned release into ~/.vramless/bin when it is missing, writes the embedded
// module into the stack's directory, ~/.vramless/stacks/<stack>/, and keeps
// the state in the account's state bucket (Phase 11D), or there when there is no
// bucket.
package tf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	goversion "github.com/hashicorp/go-version"
	"github.com/hashicorp/hc-install/product"
	"github.com/hashicorp/hc-install/releases"
	"github.com/hashicorp/terraform-exec/tfexec"

	"github.com/momoElbn/vramless/deploy/terraform/solo"
	"github.com/momoElbn/vramless/internal/private"
)

// Version is the Terraform release the CLI installs and runs; CI tests the
// module with it.
const Version = "1.17.3"

// Files in a stack's directory.
const (
	// varsFile records what was last applied, for down and status; a plan
	// that is never applied leaves it alone.
	varsFile     = "stack.tfvars.json"
	planVarsFile = "plan.tfvars.json"
	planFile     = "vramless.tfplan"
	stateFile    = "terraform.tfstate" // a state from before Phase 11D; later states are in S3
	logFile      = "terraform.log"
)

// lockTimeout is how long a command waits for another computer's run on the
// same stack to end, before it gives up.
const lockTimeout = "2m"

// backendBlock is the module's empty S3 backend (versions.tf), which Open fills
// in from a Remote or, with none, takes out.
const backendBlock = `backend "s3" {}`

// Vars are the module's inputs. The CLI sets them from the config and the
// model catalog.
type Vars struct {
	Stack           string            `json:"stack"`
	Region          string            `json:"region"`
	VramlessVersion string            `json:"vramless_version"`
	ClientCIDR      string            `json:"client_cidr"`
	GPUProfile      string            `json:"gpu_profile"`
	InstanceTypes   []string          `json:"instance_types"`
	RootGB          int               `json:"root_gb"`
	SpotAllocation  string            `json:"spot_allocation_strategy,omitempty"` // empty: the module chooses
	ModelRepo       string            `json:"model_repo"`
	ModelRevision   string            `json:"model_revision"`
	ServedName      string            `json:"served_name"`
	Engine          string            `json:"engine,omitempty"` // empty: vllm, the module's default
	EngineImage     string            `json:"engine_image"`
	EngineArgs      []string          `json:"engine_args"`
	ModelFiles      []string          `json:"model_files"`
	EngineLinks     map[string]string `json:"engine_links,omitempty"` // Strata: local name -> the repository's path
	AgentSHA256     string            `json:"agent_sha256"`
	IdleTimeout     string            `json:"idle_timeout"`
	MaxUptime       string            `json:"max_uptime"`
	CreateBucket    bool              `json:"create_bucket"`
	EnableChaos     bool              `json:"enable_chaos"`
	// Team makes the module add the stack's DynamoDB team table (Phase 12):
	// the shared state of a Team-tier stack — members, their context
	// reservations and their usage. No per-member IAM: the account is the
	// trust boundary.
	Team bool `json:"team,omitempty"`
}

// Plan is what an apply would do, by resource address.
type Plan struct {
	Create, Update, Delete []string
}

// Changes reports whether an apply would do anything.
func (p Plan) Changes() bool { return len(p.Create)+len(p.Update)+len(p.Delete) > 0 }

// Runner is Terraform on one stack. *Workspace implements it.
type Runner interface {
	// Plan writes the variables and plans them.
	Plan(ctx context.Context, v Vars) (Plan, error)
	// Apply applies the last plan.
	Apply(ctx context.Context) error
	// Resources lists the addresses in the state; empty before the first apply.
	Resources(ctx context.Context) ([]string, error)
	// Forget takes resources out of the state without destroying them.
	Forget(ctx context.Context, addresses []string) error
	// Destroy destroys what the state holds.
	Destroy(ctx context.Context) error
}

// StackDir is ~/.vramless/stacks/<stack>.
func StackDir(home, stack string) string { return filepath.Join(home, ".vramless", "stacks", stack) }

// BinDir is ~/.vramless/bin.
func BinDir(home string) string { return filepath.Join(home, ".vramless", "bin") }

// Remote is where a stack's Terraform state lives: an object in an S3 bucket
// of the account, so that every computer signed in to it sees the same stack.
type Remote struct {
	Bucket string
	Key    string
	Region string
	// NoLock plans without the state lock, which writes a small object to the
	// bucket: for a dry run, which changes nothing.
	NoLock bool
	// SaveVars keeps a copy of the variables, which Terraform's state doesn't
	// hold, next to the state. Apply calls it before it applies: a stack that
	// is half applied has to be destroyable from another computer too.
	SaveVars func(ctx context.Context, data []byte) error
}

// VarsPath is where the variables last applied are kept in the stack's directory.
func VarsPath(dir string) string { return filepath.Join(dir, varsFile) }

// LegacyStatePath is where a state from before Phase 11D was kept.
func LegacyStatePath(dir string) string { return filepath.Join(dir, stateFile) }

// Deployed returns the variables the stack was last applied with, and whether
// it was set up: it has recorded variables, or a state from before Phase 11D.
// What is in the directory is as the last sync with S3 left it (the stackstate
// package); the state itself is in S3.
func Deployed(dir string) (v Vars, hasState bool, err error) {
	if _, err := os.Stat(LegacyStatePath(dir)); err == nil {
		hasState = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return v, false, err
	}
	data, err := os.ReadFile(VarsPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return v, hasState, nil
	}
	if err != nil {
		return v, hasState, err
	}
	hasState = true
	if err := json.Unmarshal(data, &v); err != nil {
		return v, hasState, fmt.Errorf("%s: %w", filepath.Join(dir, varsFile), err)
	}
	return v, hasState, nil
}

// Install returns the path of the pinned Terraform in binDir, downloading it
// (checksum and signature verified) when it isn't there.
func Install(ctx context.Context, binDir string, out io.Writer) (string, error) {
	name := product.Terraform.BinaryName()
	path := filepath.Join(binDir, name)
	if v, err := binaryVersion(ctx, path); err == nil && v == Version {
		return path, nil
	}
	fmt.Fprintf(out, "Installing Terraform %s into %s...\n", Version, binDir)
	if err := private.MkdirAll(binDir); err != nil {
		return "", fmt.Errorf("install Terraform: %w", err)
	}
	v, err := goversion.NewVersion(Version)
	if err != nil {
		return "", fmt.Errorf("install Terraform: %w", err)
	}
	// Installed next to the target and renamed into place, so that a download
	// cut off leaves no half binary behind.
	tmp, err := os.MkdirTemp(binDir, "install-*")
	if err != nil {
		return "", fmt.Errorf("install Terraform: %w", err)
	}
	defer os.RemoveAll(tmp)
	src := &releases.ExactVersion{Product: product.Terraform, Version: v, InstallDir: tmp}
	got, err := src.Install(ctx)
	if err != nil {
		return "", fmt.Errorf("install Terraform %s: %w", Version, err)
	}
	if err := os.Rename(got, path); err != nil {
		return "", fmt.Errorf("install Terraform: %w", err)
	}
	return path, nil
}

func binaryVersion(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "version", "-json").Output()
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// Options configure Open.
type Options struct {
	// Exec is the terraform binary.
	Exec string
	// Dir is the stack's directory.
	Dir string
	// Remote keeps the state in S3. Nil keeps it in Dir, as before Phase 11D.
	Remote *Remote
	// Env replaces the environment terraform runs in; nil means this process's.
	Env map[string]string
}

// Workspace is Terraform in a stack's directory.
type Workspace struct {
	dir    string
	tf     *tfexec.Terraform
	remote *Remote
}

var _ Runner = (*Workspace)(nil)

// Open writes the module into the stack's directory and runs `terraform init`.
// Terraform's output goes to terraform.log there.
func Open(ctx context.Context, o Options) (*Workspace, error) {
	if err := private.MkdirAll(o.Dir); err != nil {
		return nil, fmt.Errorf("terraform: %w", err)
	}
	if err := writeModule(o.Dir, o.Remote != nil); err != nil {
		return nil, fmt.Errorf("terraform: write the module: %w", err)
	}
	t, err := tfexec.NewTerraform(o.Dir, o.Exec)
	if err != nil {
		return nil, fmt.Errorf("terraform: %w", err)
	}
	if o.Env != nil {
		if err := t.SetEnv(tfexec.CleanEnv(o.Env)); err != nil {
			return nil, fmt.Errorf("terraform: %w", err)
		}
	}
	w := &Workspace{dir: o.Dir, tf: t, remote: o.Remote}
	var init []tfexec.InitOption
	if r := o.Remote; r != nil {
		// Reconfigure: the bucket and key come from here every time, not from
		// what an earlier init left in .terraform.
		init = append(init, tfexec.Reconfigure(true),
			tfexec.BackendConfig("bucket="+r.Bucket), tfexec.BackendConfig("key="+r.Key), tfexec.BackendConfig("region="+r.Region),
			tfexec.BackendConfig("encrypt=true"), tfexec.BackendConfig("use_lockfile=true"))
	}
	if err := w.logged(func() error { return t.Init(ctx, init...) }); err != nil {
		return nil, fmt.Errorf("terraform init: %w", err)
	}
	return w, nil
}

// logged runs a terraform command with its output appended to terraform.log.
func (w *Workspace) logged(run func() error) error {
	f, err := os.OpenFile(filepath.Join(w.dir, logFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w.tf.SetStdout(f)
	w.tf.SetStderr(f)
	defer func() {
		w.tf.SetStdout(io.Discard)
		w.tf.SetStderr(io.Discard)
		_ = f.Close()
	}()
	return run()
}

// writeModule copies the embedded module into dir, replacing the files of an
// older release. The variables and the logs stay. Without a remote state the
// module's S3 backend is taken out, and the state goes in dir.
func writeModule(dir string, remote bool) error {
	old, err := filepath.Glob(filepath.Join(dir, "*.tf*"))
	if err != nil {
		return err
	}
	for _, p := range old {
		if name := filepath.Base(p); strings.HasSuffix(name, ".tf") || strings.HasSuffix(name, ".tftpl") {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, "files")); err != nil {
		return err
	}
	return fs.WalkDir(solo.Module, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		to := filepath.Join(dir, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		data, err := solo.Module.ReadFile(path)
		if err != nil {
			return err
		}
		if !remote && d.Name() == "versions.tf" {
			if !strings.Contains(string(data), backendBlock) {
				return fmt.Errorf("versions.tf has no %s to take out", backendBlock)
			}
			data = []byte(strings.Replace(string(data), backendBlock, "", 1))
		}
		return os.WriteFile(to, data, 0o600)
	})
}

// Plan implements Runner.
func (w *Workspace) Plan(ctx context.Context, v Vars) (Plan, error) {
	var p Plan
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return p, fmt.Errorf("terraform plan: %w", err)
	}
	path := filepath.Join(w.dir, planVarsFile)
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return p, fmt.Errorf("terraform plan: %w", err)
	}
	opts := []tfexec.PlanOption{tfexec.VarFile(path), tfexec.Out(planFile), tfexec.LockTimeout(lockTimeout)}
	if w.remote != nil && w.remote.NoLock {
		opts = append(opts, tfexec.Lock(false))
	}
	err = w.logged(func() error {
		_, err := w.tf.Plan(ctx, opts...)
		return err
	})
	if err != nil {
		return p, fmt.Errorf("terraform plan: %w", err)
	}
	shown, err := w.tf.ShowPlanFile(ctx, planFile)
	if err != nil {
		return p, fmt.Errorf("terraform show: %w", err)
	}
	for _, rc := range shown.ResourceChanges {
		if rc.Change == nil || rc.Mode != "managed" {
			continue
		}
		a := rc.Change.Actions
		switch {
		case a.Create():
			p.Create = append(p.Create, rc.Address)
		case a.Update():
			p.Update = append(p.Update, rc.Address)
		case a.Delete():
			p.Delete = append(p.Delete, rc.Address)
		case a.Replace():
			p.Delete = append(p.Delete, rc.Address)
			p.Create = append(p.Create, rc.Address)
		}
	}
	return p, nil
}

// Apply implements Runner.
func (w *Workspace) Apply(ctx context.Context) error {
	// Recorded first: a half-applied stack has to be destroyable.
	if err := os.Rename(filepath.Join(w.dir, planVarsFile), VarsPath(w.dir)); err != nil {
		return fmt.Errorf("terraform apply: plan first: %w", err)
	}
	if w.remote != nil && w.remote.SaveVars != nil {
		data, err := os.ReadFile(VarsPath(w.dir))
		if err != nil {
			return fmt.Errorf("terraform apply: %w", err)
		}
		if err := w.remote.SaveVars(ctx, data); err != nil {
			return fmt.Errorf("terraform apply: keep the variables in S3: %w", err)
		}
	}
	if err := w.logged(func() error { return w.tf.Apply(ctx, tfexec.DirOrPlan(planFile), tfexec.LockTimeout(lockTimeout)) }); err != nil {
		return fmt.Errorf("terraform apply: %w", err)
	}
	return nil
}

// Resources implements Runner.
func (w *Workspace) Resources(ctx context.Context) ([]string, error) {
	state, err := w.tf.Show(ctx)
	if err != nil {
		return nil, fmt.Errorf("terraform show: %w", err)
	}
	var out []string
	if state.Values != nil && state.Values.RootModule != nil {
		for _, r := range state.Values.RootModule.Resources {
			if r.Mode == "managed" {
				out = append(out, r.Address)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// Forget implements Runner.
func (w *Workspace) Forget(ctx context.Context, addresses []string) error {
	for _, a := range addresses {
		if err := w.logged(func() error { return w.tf.StateRm(ctx, a, tfexec.LockTimeout(lockTimeout)) }); err != nil {
			return fmt.Errorf("terraform state rm %s: %w", a, err)
		}
	}
	return nil
}

// Destroy implements Runner.
func (w *Workspace) Destroy(ctx context.Context) error {
	path := VarsPath(w.dir)
	if err := w.logged(func() error { return w.tf.Destroy(ctx, tfexec.VarFile(path), tfexec.LockTimeout(lockTimeout)) }); err != nil {
		return fmt.Errorf("terraform destroy: %w", err)
	}
	return nil
}

// LogPath is where Terraform's output of a stack goes.
func LogPath(dir string) string { return filepath.Join(dir, logFile) }
