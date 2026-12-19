package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/tf"
)

var testStateBucket = awsx.StateBucketName(awsfake.Account, testRegion)

// stateObject is an object of the stack's state in the fake state bucket.
func (h *harness) stateObject(key string) (string, bool) {
	var data string
	var ok bool
	h.cloud.Update(func() {
		o, found := h.cloud.Buckets[testStateBucket][key]
		data, ok = string(o.Data), found
	})
	return data, ok
}

// stackStates lists the stacks with a state in the state bucket.
func (h *harness) stackStates() []string {
	h.t.Helper()
	got, err := awsx.StateBucket(h.cloud, awsfake.Account, testRegion).StacksWithState(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

// A GPU stack's state is in S3, in a bucket the CLI makes, and no state file
// stays on the computer.
func TestUpKeepsTheStateInS3(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")

	state, ok := h.stateObject("dev/terraform.tfstate")
	if !ok || !strings.Contains(state, "aws_autoscaling_group") {
		t.Fatalf("the state in S3 = %q, %v", state, ok)
	}
	vars, ok := h.stateObject("dev/stack.tfvars.json")
	if !ok || !strings.Contains(vars, `"stack": "dev"`) && !strings.Contains(vars, `"stack":"dev"`) {
		t.Errorf("the variables in S3 = %q, %v", vars, ok)
	}
	if st := h.cloud.BucketSettings[testStateBucket]; st == nil || !st.Versioning || !st.Encrypted || !st.PublicBlocked || st.Tags["vramless:managed"] != "true" {
		t.Errorf("the state bucket = %+v", st)
	}
	if _, has, err := tf.Deployed(tf.StackDir(h.home, "dev")); err != nil || !has {
		t.Errorf("deployed = %v, %v", has, err)
	}
	// The first plan of a first setup starts from nothing, with no bucket yet;
	// the apply that follows is against the bucket.
	if len(h.remotes) != 2 || h.remotes[0] != nil {
		t.Fatalf("workspaces opened = %+v, want a plan from nothing, then the bucket", h.remotes)
	}
	if r := h.remotes[1]; r == nil || r.Bucket != testStateBucket || r.Key != "dev/terraform.tfstate" || r.Region != testRegion || r.NoLock {
		t.Errorf("Terraform kept its state at %+v", r)
	}
}

// The first up in an account makes the state bucket after the question, not before.
func TestUpMakesTheStateBucketOnlyAfterTheQuestion(t *testing.T) {
	h := newHarness(t)
	out, err := h.up("--model", "dev-tiny") // no --yes, no terminal: it can't ask
	if err == nil {
		t.Fatalf("up went ahead without an answer\n%s", out)
	}
	if got := h.cloud.Mutations(); len(got) != 0 {
		t.Errorf("changed AWS before the question was answered: %v", got)
	}
	if _, made := h.cloud.Buckets[testStateBucket]; made {
		t.Error("the state bucket was made")
	}
}

func TestUpDryRunMakesNothingAndTakesNoLock(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--dry-run", "--model", "dev-tiny")
	if got := h.cloud.Mutations(); len(got) != 0 {
		t.Errorf("a dry run changed AWS: %v", got)
	}
	if len(h.remotes) != 1 || h.remotes[0] != nil {
		t.Errorf("with no bucket the plan starts from nothing, in the directory: %+v", h.remotes)
	}

	// With a stack there, it plans against the state in S3, without the lock
	// (the lock is an object written to the bucket).
	h.mustUp("--model", "dev-tiny", "--yes")
	h.remotes = nil
	before := len(h.cloud.Mutations())
	h.mustUp("--dry-run", "--model", "dev-tiny")
	if got := h.cloud.Mutations()[before:]; len(got) != 0 {
		t.Errorf("a dry run changed AWS: %v", got)
	}
	if len(h.remotes) != 1 || h.remotes[0] == nil || !h.remotes[0].NoLock {
		t.Errorf("remotes = %+v, want one that takes no lock", h.remotes)
	}
}

// The point of Phase 11D: a second computer signed in to the same account uses
// the stack the first one set up, and makes nothing new.
func TestAnotherComputerUsesTheStack(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	before := len(a.cloud.Mutations())
	groups := len(a.cloud.Groups)

	b := newComputer(t, a)
	out := b.mustUp("--model", "dev-tiny", "--yes")
	if strings.Contains(out, "Set it up and start") || strings.Contains(out, "Create this and start") {
		t.Errorf("the second computer set the stack up again:\n%s", out)
	}
	if got := a.cloud.Mutations()[before:]; anyCallStarts(got, "CreateBucket") || anyCallStarts(got, "PutBucketVersioning") {
		t.Errorf("the second computer made a bucket: %v", got)
	}
	if len(a.cloud.Groups) != groups || len(a.stackStates()) != 1 {
		t.Errorf("groups %d, states %v", len(a.cloud.Groups), a.stackStates())
	}
	// What it learned of the stack came from S3.
	v, has, err := tf.Deployed(tf.StackDir(b.home, "dev"))
	if err != nil || !has || v.Stack != "dev" {
		t.Errorf("the second computer's record = %+v, %v, %v", v, has, err)
	}
	for _, r := range b.remotes {
		if r == nil || r.Bucket != testStateBucket {
			t.Errorf("the second computer used %+v", r)
		}
	}
	// Its gateway is its own.
	if len(b.serviceCmds) == 0 {
		t.Error("the second computer installed no gateway")
	}
}

func anyCallStarts(calls []string, prefix string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// Taking the stack down from the other computer works, and the first one then
// reads it as gone.
func TestTakingTheStackDownFromAnotherComputer(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	b := newComputer(t, a)

	b.mustDown("--remove", "--yes")
	if group, _, _ := a.deployed(); group {
		t.Error("the instance group is still there")
	}
	if got := a.stackStates(); len(got) != 0 {
		t.Errorf("states left in S3: %v", got)
	}
	if _, ok := a.stateObject("dev/stack.tfvars.json"); ok {
		t.Error("the recorded variables are still in S3")
	}

	// The first computer still has its record of the stack. Up forgets it, and
	// sets the stack up again from nothing.
	if _, has, _ := tf.Deployed(tf.StackDir(a.home, "dev")); !has {
		t.Fatal("the first computer should still remember the stack until it looks")
	}
	out := a.mustUp("--model", "dev-tiny", "--yes")
	contains(t, out, "Creating the AWS setup")
	if group, _, _ := a.deployed(); !group {
		t.Error("up didn't set the stack up again")
	}
	if got := a.stackStates(); len(got) != 1 {
		t.Errorf("states in S3 = %v", got)
	}
}

// status on a computer that never ran up shows the stack the other one set up.
func TestStatusOnAnotherComputer(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	b := newComputer(t, a)
	b.status()
	if v, has, _ := tf.Deployed(tf.StackDir(b.home, "dev")); !has || v.ServedName == "" {
		t.Errorf("status didn't read the stack's record from S3: %+v, %v", v, has)
	}
	if got := b.cloud.Mutations(); anyCallStarts(got[len(got)-1:], "Put") && !anyCallStarts(got, "PutObject") {
		t.Errorf("status changed something: %v", got)
	}
}

// A dry run on a computer with an old state moves nothing to S3 and plans from
// the file in the directory.
func TestUpDryRunLeavesAnOldStateWhereItIs(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	h.makeItAnOldStack()
	before, remotes := len(h.cloud.Mutations()), len(h.remotes)

	h.mustUp("--dry-run", "--model", "dev-tiny")
	if got := h.cloud.Mutations()[before:]; len(got) != 0 {
		t.Errorf("a dry run changed AWS: %v", got)
	}
	if _, ok := h.stateObject("dev/terraform.tfstate"); ok {
		t.Error("the state was moved to S3 by a dry run")
	}
	if _, ok := h.files()[".vramless/stacks/dev/terraform.tfstate"]; !ok {
		t.Error("the old state file is gone")
	}
	if got := h.remotes[remotes:]; len(got) != 1 || got[0] != nil {
		t.Errorf("remotes = %+v, want the plan to use the directory", got)
	}
}

// A stack an older Vramless set up has its state on that computer. Its next up
// (or down) moves it to S3, and says so.
func TestUpMovesAStateFromBeforeToS3(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	h.makeItAnOldStack()

	out := h.mustUp("--model", "dev-tiny", "--yes")
	contains(t, out, "moved from this computer to")
	if state, ok := h.stateObject("dev/terraform.tfstate"); !ok || !strings.Contains(state, "aws_autoscaling_group") {
		t.Errorf("the state in S3 = %q, %v", state, ok)
	}
	if _, ok := h.files()[".vramless/stacks/dev/terraform.tfstate"]; ok {
		t.Error("the old state file is still where Terraform would find it")
	}
	// And a second computer now sees the stack.
	b := newComputer(t, h)
	b.mustUp("--model", "dev-tiny", "--yes")
	if len(h.cloud.Groups) != 1 {
		t.Errorf("groups = %d", len(h.cloud.Groups))
	}
}

func TestDownMovesAStateFromBeforeAndDeletesTheStack(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	h.makeItAnOldStack()

	out := h.mustDown("--remove", "--yes")
	contains(t, out, "moved from this computer to")
	if group, _, _ := h.deployed(); group {
		t.Error("the stack is still there")
	}
	if got := h.stackStates(); len(got) != 0 {
		t.Errorf("states left in S3: %v", got)
	}
}

// makeItAnOldStack leaves the stack as an older Vramless would have: its state
// in a file in the stack's directory, and nothing in S3.
func (h *harness) makeItAnOldStack() {
	h.t.Helper()
	state, ok := h.stateObject("dev/terraform.tfstate")
	if !ok {
		h.t.Fatal("no state to turn into an old one")
	}
	if err := writeFile(tf.LegacyStatePath(tf.StackDir(h.home, "dev")), state); err != nil {
		h.t.Fatal(err)
	}
	h.cloud.Update(func() { delete(h.cloud.Buckets, testStateBucket); delete(h.cloud.BucketSettings, testStateBucket) })
}

// A stack set up by an older Vramless on another computer has no state in S3
// yet: up refuses to set it up a second time.
func TestUpRefusesAStackThatHasNoStateInS3(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	a.makeItAnOldStack()

	b := newComputer(t, a)
	before := len(a.cloud.Mutations())
	applies := b.applies
	out, err := b.up("--model", "dev-tiny", "--yes")
	if err == nil || !strings.Contains(err.Error(), "no Terraform state for it in S3") || !strings.Contains(err.Error(), "VRAMLESS_STACK") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if b.applies != applies {
		t.Error("it applied")
	}
	// The bucket it made on the way is the one mutation allowed: nothing of the stack.
	for _, c := range a.cloud.Mutations()[before:] {
		if !strings.Contains(c, "Bucket") && !strings.Contains(c, "PublicAccess") {
			t.Errorf("changed %s", c)
		}
	}
}

// The failed attempt of Phase 11C's live check: a half-built state in S3, with
// no instance group, while the group is in AWS.
func TestUpRefusesAStateThatIsNotTheStacks(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	b := newComputer(t, a)
	a.cloud.Update(func() {
		a.cloud.Buckets[testStateBucket]["dev/terraform.tfstate"] = awsfake.Object{Data: fakeState("aws_vpc.this", "aws_subnet.public[\"a\"]")}
	})
	applies := b.applies
	out, err := b.up("--model", "dev-tiny", "--yes")
	if err == nil || !strings.Contains(err.Error(), "holds 2 resources") || !strings.Contains(err.Error(), "down --remove") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if b.applies != applies {
		t.Error("it applied")
	}
}

// The old state of a failed attempt isn't moved over a stack that exists.
func TestUpDoesNotMoveAnOldStateThatIsNotTheStacks(t *testing.T) {
	a := newHarness(t)
	a.mustUp("--model", "dev-tiny", "--yes")
	a.makeItAnOldStack()
	b := newComputer(t, a)
	if err := writeFile(tf.LegacyStatePath(tf.StackDir(b.home, "dev")), string(fakeState("aws_vpc.this"))); err != nil {
		t.Fatal(err)
	}
	_, err := b.up("--model", "dev-tiny", "--yes")
	if err == nil || !strings.Contains(err.Error(), "holds 1 resources and not that group") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := a.stateObject("dev/terraform.tfstate"); ok {
		t.Error("the failed attempt's state was put in S3 as the stack's")
	}
}

// --purge deletes the state bucket with the last stack's state, and not before.
func TestPurgeDeletesTheStateBucketWithTheLastStack(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	h.cloud.Update(func() {
		h.cloud.Buckets[testStateBucket]["work/terraform.tfstate"] = awsfake.Object{Data: fakeState("aws_vpc.this")}
	})
	h.mustDown("--remove", "--purge", "--yes")
	if _, ok := h.cloud.Buckets[testStateBucket]; !ok {
		t.Fatal("the state bucket went while another stack's state was in it")
	}

	if _, err := h.cloud.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
		Bucket: aws.String(testStateBucket), ExpectedBucketOwner: aws.String(awsfake.Account),
		Delete: deleteKeys("work/terraform.tfstate"),
	}); err != nil {
		t.Fatal(err)
	}
	out := h.mustDown("--remove", "--purge", "--yes")
	contains(t, out, "state bucket")
	if _, ok := h.cloud.Buckets[testStateBucket]; ok {
		t.Error("the state bucket is still there with no state in it")
	}
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

func deleteKeys(keys ...string) *s3types.Delete {
	d := &s3types.Delete{}
	for _, k := range keys {
		d.Objects = append(d.Objects, s3types.ObjectIdentifier{Key: aws.String(k)})
	}
	return d
}
