// Package stackstate keeps a GPU stack's Terraform state where every computer
// signed in to the AWS account can reach it (PLAN.md, Phase 11D): an object in
// the account's state bucket, next to a copy of the variables the stack was
// last applied with. The stack's directory on a computer holds a cache of those
// variables, which Pull and Prepare bring up to date.
package stackstate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/tf"
)

// Options say which stack, and on which machine's directory.
type Options struct {
	Account string
	Region  string
	Stack   string
	// Dir is ~/.vramless/stacks/<stack>.
	Dir string
	// Version is the release, for the state bucket's tags.
	Version string
	// Create makes the state bucket when there is none. Without it a missing
	// bucket means there is no state, and nothing is made.
	Create bool
	// ReadOnly is for a dry run: nothing is made or moved. A state from before
	// Phase 11D stays in the directory, and Prepare returns no store for it, so
	// that the plan reads the file there.
	ReadOnly bool
	// GroupExists reports whether the stack's instance group is in AWS. With
	// it, a state from before Phase 11D that doesn't hold the group is not
	// moved to S3 when the group is there: it isn't the stack's state.
	GroupExists func(ctx context.Context) (bool, error)
}

// Store is one stack's state in S3.
type Store struct {
	Bucket awsx.Bucket
	// Moved is set when Prepare moved a state from before Phase 11D to S3.
	Moved bool
	o     Options
}

// Remote is what Terraform needs to use the state in S3, and to keep the
// variables next to it.
func (s *Store) Remote() tf.Remote {
	return tf.Remote{
		Bucket: s.Bucket.Name,
		Key:    awsx.StateKey(s.o.Stack),
		Region: s.o.Region,
		SaveVars: func(ctx context.Context, data []byte) error {
			return s.Bucket.Put(ctx, awsx.VarsKey(s.o.Stack), data)
		},
	}
}

// ForeignStateError is a state from before Phase 11D that isn't the stack's.
type ForeignStateError struct {
	Stack, Group, Dir string
	Resources         int
}

func (e *ForeignStateError) Error() string {
	return fmt.Sprintf("stack %q is already set up in AWS (its instance group %s is there), but this computer's old state in %s holds %d resources and not that group: "+
		"an earlier attempt left them, and moving them to S3 would give the stack a state that isn't its own. "+
		"Run `vramless down --remove` here to delete what that attempt made (it also deletes the stack's API key), "+
		"or give this computer a stack of its own: `$env:VRAMLESS_STACK = \"name\"` in PowerShell, `export VRAMLESS_STACK=name` elsewhere, then `vramless init`",
		e.Stack, e.Group, e.Dir, e.Resources)
}

// ConflictError is a state from before Phase 11D on this computer, while S3
// has one for the same stack.
type ConflictError struct{ Stack, Path, Bucket string }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("stack %q has a state in S3 (s3://%s) and an older one on this computer (%s). "+
		"Vramless won't choose between them: the one in S3 is what other computers use. "+
		"If this computer's file is out of date, move it away and run the command again; if it is the right one, run `vramless down --remove` on a computer whose state is the one you want to keep, then here",
		e.Stack, e.Bucket, e.Path)
}

// Prepare gets a stack ready for Terraform: it makes the state bucket (with
// Create), moves a state from before Phase 11D into it, and brings the
// recorded variables up to date. It returns nil, with no error, when there is
// no bucket and nothing to move: no state anywhere.
func Prepare(ctx context.Context, c awsx.S3, o Options) (*Store, error) {
	if o.ReadOnly {
		if legacyExists(o) {
			return nil, nil
		}
		o.Create = false
	}
	var bucket awsx.Bucket
	if o.Create {
		b, _, err := awsx.EnsureStateBucket(ctx, c, o.Account, o.Region, o.Version)
		if err != nil {
			return nil, err
		}
		bucket = b
	} else {
		bucket = awsx.StateBucket(c, o.Account, o.Region)
		exists, err := bucket.Exists(ctx)
		if err != nil {
			return nil, err
		}
		if !exists {
			// Nothing in S3. A state from before Phase 11D still has to be
			// reachable by `down`: make the bucket for it.
			if _, err := os.Stat(tf.LegacyStatePath(o.Dir)); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil, forget(o)
				}
				return nil, err
			}
			if bucket, _, err = awsx.EnsureStateBucket(ctx, c, o.Account, o.Region, o.Version); err != nil {
				return nil, err
			}
		}
	}
	s := &Store{Bucket: bucket, o: o}
	moved, err := s.migrate(ctx)
	if err != nil {
		return nil, err
	}
	s.Moved = moved
	if err := s.pull(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Pull brings the recorded variables of the stack up to date with S3, and
// reports whether the stack is set up: it has a state or variables in S3, or a
// state from before Phase 11D on this computer. It makes nothing.
func Pull(ctx context.Context, c awsx.S3, o Options) (bool, error) {
	bucket := awsx.StateBucket(c, o.Account, o.Region)
	exists, err := bucket.Exists(ctx)
	if err != nil {
		return false, err
	}
	if !exists {
		return legacyExists(o), forget(o)
	}
	s := &Store{Bucket: bucket, o: o}
	if err := s.pull(ctx); err != nil {
		return false, err
	}
	_, deployed, err := tf.Deployed(o.Dir)
	return deployed, err
}

// pull copies the variables from S3 to the directory. A stack that S3 doesn't
// know, and that has no state from before Phase 11D, was removed from another
// computer: what this one remembers of it goes.
func (s *Store) pull(ctx context.Context) error {
	data, err := s.Bucket.Get(ctx, awsx.VarsKey(s.o.Stack))
	switch {
	case err == nil:
		old, readErr := os.ReadFile(tf.VarsPath(s.o.Dir))
		if readErr == nil && string(old) == string(data) {
			return nil
		}
		if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
			return err
		}
		return os.WriteFile(tf.VarsPath(s.o.Dir), data, 0o600)
	case !errors.Is(err, awsx.ErrNotFound):
		return err
	}
	has, err := s.Bucket.HasState(ctx, s.o.Stack)
	if err != nil || has {
		return err
	}
	if legacyExists(s.o) {
		return nil
	}
	return forget(s.o)
}

func legacyExists(o Options) bool {
	_, err := os.Stat(tf.LegacyStatePath(o.Dir))
	return err == nil
}

// forget removes what this computer remembers of a stack that no longer exists.
func forget(o Options) error {
	for _, name := range []string{"stack.tfvars.json", "plan.tfvars.json", "vramless.tfplan", "account"} {
		if err := os.Remove(filepath.Join(o.Dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// stateFile is the part of a Terraform state this package reads.
type stateFile struct {
	Resources []struct {
		Mode string `json:"mode"`
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"resources"`
}

// migrated is what a state from before Phase 11D is renamed to once it is in S3.
const migrated = "terraform.tfstate.moved-to-s3"

// migrate moves the state kept in the directory, from before Phase 11D, to S3.
func (s *Store) migrate(ctx context.Context) (moved bool, err error) {
	path := tf.LegacyStatePath(s.o.Dir)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var st stateFile
	if err := json.Unmarshal(data, &st); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	managed, hasGroup := 0, false
	for _, r := range st.Resources {
		if r.Mode == "managed" {
			managed++
			hasGroup = hasGroup || r.Type == "aws_autoscaling_group" && r.Name == "gpu"
		}
	}
	remote, err := s.Bucket.HasState(ctx, s.o.Stack)
	if err != nil {
		return false, err
	}
	switch {
	case managed == 0:
		// Left by a destroy: nothing to keep.
		return false, removeIfExists(path)
	case remote:
		return false, &ConflictError{Stack: s.o.Stack, Path: path, Bucket: s.Bucket.Name}
	}
	if s.o.GroupExists != nil && !hasGroup {
		exists, err := s.o.GroupExists(ctx)
		if err != nil {
			return false, err
		}
		if exists {
			return false, &ForeignStateError{Stack: s.o.Stack, Group: awsx.GroupName(s.o.Stack), Dir: path, Resources: managed}
		}
	}
	// The variables first, then the state: a state with no variables can't be
	// destroyed from another computer.
	if vars, err := os.ReadFile(tf.VarsPath(s.o.Dir)); err == nil {
		if err := s.Bucket.Put(ctx, awsx.VarsKey(s.o.Stack), vars); err != nil {
			return false, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if err := s.Bucket.Put(ctx, awsx.StateKey(s.o.Stack), data); err != nil {
		return false, err
	}
	// Read back before the local file goes.
	back, err := s.Bucket.Get(ctx, awsx.StateKey(s.o.Stack))
	if err != nil {
		return false, fmt.Errorf("check the state moved to S3: %w", err)
	}
	if string(back) != string(data) {
		return false, errors.New("the state in S3 isn't the one that was written: it was left where it was")
	}
	return true, os.Rename(path, filepath.Join(s.o.Dir, migrated))
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Remove deletes the stack's state and variables from S3 (earlier versions
// stay in the versioned bucket) and what this computer remembers of it.
func (s *Store) Remove(ctx context.Context) error {
	if err := s.Bucket.DeleteStack(ctx, s.o.Stack); err != nil {
		return err
	}
	if err := removeIfExists(tf.LegacyStatePath(s.o.Dir)); err != nil {
		return err
	}
	return forget(s.o)
}

// DeleteBucketIfUnused deletes the state bucket, with its earlier versions,
// once no stack has a state in it. It reports whether it did.
func (s *Store) DeleteBucketIfUnused(ctx context.Context) (bool, error) {
	stacks, err := s.Bucket.StacksWithState(ctx)
	if err != nil || len(stacks) > 0 {
		return false, err
	}
	if err := s.Bucket.Empty(ctx); err != nil {
		return false, err
	}
	if err := s.Bucket.Delete(ctx); err != nil {
		return false, err
	}
	return true, nil
}
