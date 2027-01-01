package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/tf"
)

// Erase deletes every stack in the config from AWS, with the model's files, and
// then the settings, the usage and the notes about the stacks on this computer
// (D79). A team that others have joined stays for them, and the person leaves it.
// While something is left in AWS, nothing is forgotten here: it can be asked again.
func (g *stackGPU) Erase(ctx context.Context) error {
	g.saving.Lock()
	defer g.saving.Unlock()
	r, err := g.env.loadStack(g.which())
	if err != nil {
		return err
	}
	g.mu.Lock()
	starting, stopping := g.starting || g.restarting, g.stopping
	g.mu.Unlock()
	switch {
	case starting:
		return errors.New("your GPU is starting: stop it, or wait until it's ready")
	case stopping:
		return errors.New("your GPU is turning off: try again when it's off")
	}
	// Without a config there is the default stack, which nobody set up.
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(r.cfg.Stacks)), func(name string) bool { return !config.Configured(r.path, name) })
	if len(names) > 0 {
		if out := g.signedOut(ctx); out != nil {
			return out
		}
	}
	for _, name := range names {
		own, err := g.env.loadStack(name)
		if err != nil {
			return err
		}
		stays, err := g.leaveToOthers(ctx, own)
		if err != nil {
			return err
		}
		if stays {
			continue
		}
		if err := g.purge(ctx, name); err != nil {
			return err
		}
	}
	if err := g.forget(ctx, r, names); err != nil {
		return err
	}
	return g.reload()
}

// purge runs `vramless down --purge` and waits for it.
func (g *stackGPU) purge(ctx context.Context, name string) error {
	ended, err := g.down("--stack", name, "--purge", "--yes")
	if err != nil {
		return err
	}
	select {
	case err = <-ended:
	case <-ctx.Done():
		err = ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopping = false
	if err != nil {
		g.failure, g.kept = err.Error(), true
		return fmt.Errorf("not everything is deleted from AWS: %w", err)
	}
	return nil
}

// leaveToOthers has the person leave a team that others have joined, and reports
// whether there is one. Also a stack that this computer has as one person's may
// be a team's by now.
func (g *stackGPU) leaveToOthers(ctx context.Context, r stackRef) (bool, error) {
	clients, account, err := downAccount(ctx, g.env, r)
	if err != nil {
		return false, err
	}
	if !r.stack.IsTeam() {
		rec, err := recordedVars(ctx, clients, account, r.stack.Region, r.name)
		if err != nil || rec == nil || !rec.Team {
			return false, err
		}
	}
	members, err := teamMembers(ctx, clients, r.name)
	if err != nil {
		return false, err
	}
	user := ""
	if r.stack.Team != nil {
		user = r.stack.Team.User
	}
	if len(others(members, user)) == 0 {
		return false, nil
	}
	if user == "" {
		return true, nil
	}
	// The gateway first: it would say that it is there again.
	if services := g.env.services(r.home); services.Installed(r.name) {
		if err := services.Remove(ctx, r.name); err != nil {
			return false, fmt.Errorf("stop the gateway: %w", err)
		}
	}
	if err := team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(r.name)).Leave(ctx, user); err != nil {
		return false, fmt.Errorf("leave the team: %w", err)
	}
	return true, nil
}

// others names the members but user, connected or not.
func others(members []team.Member, user string) []string {
	out := []string{}
	for _, m := range members {
		if m.UserID != user {
			out = append(out, m.Username)
		}
	}
	return out
}

// forget stops the gateways of the stacks, a terminal's too, and deletes the
// config and all that this computer keeps about them.
func (g *stackGPU) forget(ctx context.Context, r stackRef, names []string) error {
	g.gateway.Lock()
	defer g.gateway.Unlock()
	services := g.env.services(r.home)
	for _, name := range names {
		if !services.Installed(name) {
			continue
		}
		if err := services.Remove(ctx, name); err != nil {
			return fmt.Errorf("stop the gateway: %w", err)
		}
	}
	dir := filepath.Dir(g.log)
	gone := []string{r.path, g.stackPath(), filepath.Join(dir, "app-scores.json"), filepath.Join(dir, "usage.db"), filepath.Join(dir, "usage.db-wal"), filepath.Join(dir, "usage.db-shm"), filepath.Join(dir, "shown"), tf.BinDir(r.home)}
	for _, name := range names {
		gone = append(gone, tf.StackDir(r.home, name))
	}
	for _, path := range gone {
		if err := removeAll(ctx, path); err != nil {
			return fmt.Errorf("everything is deleted from AWS, and not all from this computer: %w", err)
		}
	}
	g.mu.Lock()
	g.moved, g.failure, g.kept = "", "", false
	g.mu.Unlock()
	return nil
}

// removeAll deletes a file or a folder. Windows refuses while a program that is
// just ending, or a look at the usage, still has it open.
func removeAll(ctx context.Context, path string) error {
	for tries := 0; ; tries++ {
		err := os.RemoveAll(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if tries == 20 {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(100 * time.Millisecond):
		}
	}
}
