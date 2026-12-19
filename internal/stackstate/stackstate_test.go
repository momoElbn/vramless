package stackstate_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/stackstate"
	"github.com/momoElbn/vramless/internal/tf"
)

const region = "ca-central-1"

func opts(dir string) stackstate.Options {
	return stackstate.Options{Account: awsfake.Account, Region: region, Stack: "dev", Dir: dir, Version: "v1", Create: true}
}

const (
	groupState  = `{"resources":[{"mode":"managed","type":"aws_autoscaling_group","name":"gpu"},{"mode":"managed","type":"aws_vpc","name":"this"},{"mode":"data","type":"aws_caller_identity","name":"current"}]}`
	orphanState = `{"resources":[{"mode":"managed","type":"aws_vpc","name":"this"},{"mode":"managed","type":"aws_subnet","name":"public"}]}`
	emptyState  = `{"version":4,"resources":[]}`
	varsJSON    = `{"stack":"dev","region":"ca-central-1","served_name":"vramless/qwen4-35b"}`
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func object(t *testing.T, cloud *awsfake.Cloud, key string) (string, bool) {
	t.Helper()
	var data string
	var ok bool
	cloud.Update(func() {
		o, found := cloud.Buckets[awsx.StateBucketName(awsfake.Account, region)][key]
		data, ok = string(o.Data), found
	})
	return data, ok
}

func TestPrepareMakesTheBucketAndPullsNothingForANewStack(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	s, err := stackstate.Prepare(t.Context(), cloud, opts(dir))
	if err != nil || s == nil {
		t.Fatalf("store = %v, err = %v", s, err)
	}
	r := s.Remote()
	if r.Bucket != awsx.StateBucketName(awsfake.Account, region) || r.Key != "dev/terraform.tfstate" || r.Region != region || r.SaveVars == nil {
		t.Errorf("remote = %+v", r)
	}
	if _, deployed, _ := tf.Deployed(dir); deployed {
		t.Error("a new stack reads as set up")
	}
	// What Terraform's apply calls with the variables.
	if err := r.SaveVars(t.Context(), []byte(varsJSON)); err != nil {
		t.Fatal(err)
	}
	if got, _ := object(t, cloud, "dev/stack.tfvars.json"); got != varsJSON {
		t.Errorf("vars in S3 = %q", got)
	}
}

// The other computer: no files here, the stack is in S3.
func TestAnotherComputerSeesTheStack(t *testing.T) {
	cloud := awsfake.New(region)
	first := t.TempDir()
	s, err := stackstate.Prepare(t.Context(), cloud, opts(first))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remote().SaveVars(t.Context(), []byte(varsJSON)); err != nil {
		t.Fatal(err)
	}
	cloud.Update(func() {
		cloud.Buckets[s.Bucket.Name]["dev/terraform.tfstate"] = awsfake.Object{Data: []byte(groupState)}
	})

	second := t.TempDir()
	o := opts(second)
	o.Create = false
	deployed, err := stackstate.Pull(t.Context(), cloud, o)
	if err != nil || !deployed {
		t.Fatalf("Pull = %v, %v", deployed, err)
	}
	v, has, err := tf.Deployed(second)
	if err != nil || !has || v.Stack != "dev" || v.ServedName != "vramless/qwen4-35b" {
		t.Errorf("vars = %+v, has = %v, err = %v", v, has, err)
	}
	for _, call := range cloud.Mutations() {
		if strings.HasPrefix(call, "CreateBucket") && !strings.Contains(call, awsx.StateBucketName(awsfake.Account, region)) {
			t.Errorf("Pull made %s", call)
		}
	}
}

// Another computer took the stack down: this one forgets it.
func TestAStackRemovedElsewhereIsForgotten(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	s, err := stackstate.Prepare(t.Context(), cloud, opts(dir))
	if err != nil {
		t.Fatal(err)
	}
	write(t, tf.VarsPath(dir), varsJSON)
	write(t, filepath.Join(dir, "account"), awsfake.Account)
	// Nothing in S3 for this stack, and no state from before Phase 11D here.
	if err := s.Bucket.DeleteStack(t.Context(), "dev"); err != nil {
		t.Fatal(err)
	}
	deployed, err := stackstate.Pull(t.Context(), cloud, opts(dir))
	if err != nil || deployed {
		t.Fatalf("Pull = %v, %v", deployed, err)
	}
	if exists(tf.VarsPath(dir)) || exists(filepath.Join(dir, "account")) {
		t.Error("this computer still remembers the stack")
	}
}

func TestAStateFromBeforeIsMovedToS3(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	write(t, tf.LegacyStatePath(dir), groupState)
	write(t, tf.VarsPath(dir), varsJSON)
	o := opts(dir)
	o.GroupExists = func(context_ context.Context) (bool, error) { return true, nil }
	if _, err := stackstate.Prepare(t.Context(), cloud, o); err != nil {
		t.Fatal(err)
	}
	if got, _ := object(t, cloud, "dev/terraform.tfstate"); got != groupState {
		t.Errorf("state in S3 = %q", got)
	}
	if got, _ := object(t, cloud, "dev/stack.tfvars.json"); got != varsJSON {
		t.Errorf("vars in S3 = %q", got)
	}
	if exists(tf.LegacyStatePath(dir)) || !exists(filepath.Join(dir, "terraform.tfstate.moved-to-s3")) {
		t.Error("the old file wasn't moved aside, or is still where Terraform would use it")
	}
	if _, deployed, _ := tf.Deployed(dir); !deployed {
		t.Error("the stack no longer reads as set up")
	}
	// Run again: nothing to move.
	if _, err := stackstate.Prepare(t.Context(), cloud, o); err != nil {
		t.Fatalf("second time: %v", err)
	}
}

// Two computers with the old kind of state for one name: S3 keeps the first,
// and the second is told, not overwritten.
func TestAnOldStateIsNotWrittenOverOneInS3(t *testing.T) {
	cloud := awsfake.New(region)
	s, err := stackstate.Prepare(t.Context(), cloud, opts(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	cloud.Update(func() {
		cloud.Buckets[s.Bucket.Name]["dev/terraform.tfstate"] = awsfake.Object{Data: []byte(groupState)}
	})
	dir := t.TempDir()
	write(t, tf.LegacyStatePath(dir), orphanState)
	_, err = stackstate.Prepare(t.Context(), cloud, opts(dir))
	var conflict *stackstate.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if got, _ := object(t, cloud, "dev/terraform.tfstate"); got != groupState {
		t.Errorf("the state in S3 was changed to %q", got)
	}
	if !exists(tf.LegacyStatePath(dir)) {
		t.Error("the old file was moved away")
	}
}

// The failed attempt on a second computer: its state holds a network and no
// instance group, while the group is in AWS from the first one.
func TestAnOldStateThatIsNotTheStacksIsNotMoved(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	write(t, tf.LegacyStatePath(dir), orphanState)
	o := opts(dir)
	o.GroupExists = func(context_ context.Context) (bool, error) { return true, nil }
	_, err := stackstate.Prepare(t.Context(), cloud, o)
	var foreign *stackstate.ForeignStateError
	if !errors.As(err, &foreign) || foreign.Resources != 2 {
		t.Fatalf("err = %v, want a foreign state of 2 resources", err)
	}
	if _, ok := object(t, cloud, "dev/terraform.tfstate"); ok {
		t.Error("it was moved to S3 anyway")
	}
	if !exists(tf.LegacyStatePath(dir)) {
		t.Error("the file was moved away")
	}

	// Without the guard (down), it is moved: destroying it is how it goes away.
	o.GroupExists = nil
	if _, err := stackstate.Prepare(t.Context(), cloud, o); err != nil {
		t.Fatal(err)
	}
	if got, _ := object(t, cloud, "dev/terraform.tfstate"); got != orphanState {
		t.Errorf("state in S3 = %q", got)
	}
}

func TestAnEmptyOldStateIsDropped(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	write(t, tf.LegacyStatePath(dir), emptyState)
	if _, err := stackstate.Prepare(t.Context(), cloud, opts(dir)); err != nil {
		t.Fatal(err)
	}
	if exists(tf.LegacyStatePath(dir)) {
		t.Error("an empty state is still there")
	}
	if _, ok := object(t, cloud, "dev/terraform.tfstate"); ok {
		t.Error("an empty state was put in S3")
	}
}

// A dry run moves nothing: the old state stays, and the plan reads it there.
func TestReadOnlyLeavesAnOldStateWhereItIs(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	write(t, tf.LegacyStatePath(dir), groupState)
	o := opts(dir)
	o.ReadOnly = true
	s, err := stackstate.Prepare(t.Context(), cloud, o)
	if err != nil || s != nil {
		t.Fatalf("store = %v, err = %v", s, err)
	}
	if got := cloud.Mutations(); len(got) != 0 {
		t.Errorf("changed AWS: %v", got)
	}
	if !exists(tf.LegacyStatePath(dir)) {
		t.Error("the old file was moved")
	}
	// And with nothing old, it makes no bucket either.
	o.Dir = t.TempDir()
	if s, err = stackstate.Prepare(t.Context(), cloud, o); err != nil || s != nil || len(cloud.Mutations()) != 0 {
		t.Errorf("store = %v, err = %v, mutations = %v", s, err, cloud.Mutations())
	}
}

// down on a computer with no bucket and no state makes nothing.
func TestPrepareWithoutCreateMakesNothing(t *testing.T) {
	cloud := awsfake.New(region)
	o := opts(t.TempDir())
	o.Create = false
	s, err := stackstate.Prepare(t.Context(), cloud, o)
	if err != nil || s != nil {
		t.Fatalf("store = %v, err = %v", s, err)
	}
	if got := cloud.Mutations(); len(got) != 0 {
		t.Errorf("changed AWS: %v", got)
	}
	// With a state from before Phase 11D, down needs the bucket to move it to.
	write(t, tf.LegacyStatePath(o.Dir), groupState)
	if s, err = stackstate.Prepare(t.Context(), cloud, o); err != nil || s == nil {
		t.Fatalf("store = %v, err = %v", s, err)
	}
}

func TestRemoveAndTheBucketWithTheLastStack(t *testing.T) {
	cloud := awsfake.New(region)
	dir := t.TempDir()
	s, err := stackstate.Prepare(t.Context(), cloud, opts(dir))
	if err != nil {
		t.Fatal(err)
	}
	cloud.Update(func() {
		cloud.Buckets[s.Bucket.Name]["dev/terraform.tfstate"] = awsfake.Object{Data: []byte(groupState)}
		cloud.Buckets[s.Bucket.Name]["site/terraform.tfstate"] = awsfake.Object{Data: []byte(groupState)}
	})
	write(t, tf.VarsPath(dir), varsJSON)
	if err := s.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := object(t, cloud, "dev/terraform.tfstate"); ok || exists(tf.VarsPath(dir)) {
		t.Error("the stack is still there")
	}
	if deleted, err := s.DeleteBucketIfUnused(t.Context()); err != nil || deleted {
		t.Fatalf("deleted the bucket with another stack's state in it: %v, %v", deleted, err)
	}
	if err := s.Bucket.DeleteStack(t.Context(), "site"); err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.DeleteBucketIfUnused(t.Context()); err != nil || !deleted {
		t.Fatalf("deleted = %v, err = %v", deleted, err)
	}
	if ok, _ := s.Bucket.Exists(t.Context()); ok {
		t.Error("the bucket is still there")
	}
}
