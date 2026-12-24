// Package team is the shared state of a Team-tier stack (PLAN.md, Phase 12):
// who has joined, the context each reserves, and what each has used. There are
// no admins, no IAM roles or groups and no approvals: the AWS account is the
// trust boundary, and every member uses their own existing credentials. The
// state lives in a DynamoDB table the stack's Terraform makes, so every
// computer signed in to the account sees the same team.
package team

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"
)

// Context is the context size a member reserves on the shared GPU. The server
// runs at the Team model's measured maximum; these are the limits opencode is
// told and the admission slots a member takes, not separate servers.
type Context int

// The context sizes a member can reserve.
const (
	Context512K Context = 524288
	Context1M   Context = 1048576
)

// ParseContext reads a context size from what a person typed ("512k", "1M").
func ParseContext(s string) (Context, error) {
	switch normalize(s) {
	case "512k", "524288":
		return Context512K, nil
	case "1m", "1048576", "1m ":
		return Context1M, nil
	}
	return 0, fmt.Errorf("context %q: use 512k or 1m", s)
}

func normalize(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			out = append(out, r+('a'-'A'))
		case r == ' ' || r == '\t':
			// ignored
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

// String is the context as it is shown.
func (c Context) String() string {
	switch c {
	case Context512K:
		return "512K"
	case Context1M:
		return "1M"
	}
	return fmt.Sprintf("%d", int(c))
}

// Units is the share of the GPU's context budget this size takes: a 1M session
// holds about twice a 512K one. Admission counts these.
func (c Context) Units() int {
	if c >= Context1M {
		return 2
	}
	return 1
}

// Valid reports whether c is one of the sizes a member can reserve.
func (c Context) Valid() bool { return c == Context512K || c == Context1M }

// State is whether a member is connected now.
type State string

// The states a member is in.
const (
	// StateActive is a member whose gateway has sent a heartbeat recently.
	StateActive State = "active"
	// StateOffline is a member whose membership and key remain, but whose
	// gateway has not been heard from: their context reservation is released.
	StateOffline State = "offline"
)

// Member is one teammate. UserID is generated when they join and never
// changes; Username is what they chose and may change; usage history follows
// the UserID, so renaming keeps it.
type Member struct {
	// UserID is the generated, immutable id.
	UserID string
	// Username is the display name, not necessarily unique.
	Username string
	// Context is the size they reserve.
	Context Context
	// State is computed from Heartbeat when members are listed.
	State State
	// Heartbeat is when their gateway last said it is running.
	Heartbeat time.Time
	// Joined is when they joined.
	Joined time.Time
	// Address is the public address their computer was last on, which the
	// stack's security group lets in; the zero Addr when it isn't known.
	Address netip.Addr
}

// AddressWindow is how long after a member's last heartbeat the security group
// still lets their address in. It is long, so that a laptop closed for the
// night finds its rule again; past it, the gateway adds the rule back within a
// minute of starting.
const AddressWindow = 24 * time.Hour

// Addresses are the public addresses a team's security group lets in: those of
// the members heard from within AddressWindow.
func Addresses(members []Member, now time.Time) []netip.Addr {
	var out []netip.Addr
	for _, m := range members {
		if m.Address.IsValid() && now.Sub(m.Heartbeat) <= AddressWindow {
			out = append(out, m.Address)
		}
	}
	return out
}

// Usage is one member's usage on one UTC day.
type Usage struct {
	UserID           string
	Day              string // YYYY-MM-DD
	Requests         int
	PromptTokens     int
	CompletionTokens int
}

// Total is the member's tokens that day.
func (u Usage) Total() int { return u.PromptTokens + u.CompletionTokens }

// Capacity is the shared GPU's context budget, in context units (a 512K
// session takes one, a 1M session two). Measured reports whether it comes from
// a committed team-capacity result: without one, nothing is enforced and no
// number is claimed, because the repo's rule is that a number only appears
// with a committed result behind it.
type Capacity struct {
	// Units is the budget in context units.
	Units int
	// Measured is false until a team-capacity result is committed.
	Measured bool
}

// Result is what an admission check decided. Admitted is whether the join or
// context change went through. Fits512K and Fits1M report which sizes fit
// right now, so the caller can offer the ones that do when the chosen one
// does not.
type Result struct {
	Admitted bool
	Fits512K bool
	Fits1M   bool
}

// Errors from the Store.
var (
	// ErrNotFound is a member the team doesn't have.
	ErrNotFound = errors.New("member not found")
	// ErrExists is a member that has already joined.
	ErrExists = errors.New("already a member")
)

// Store keeps a team's members and usage. It is safe for concurrent use: a
// join or a context change checks the capacity and reserves it in one step,
// so two members joining at once can't both take the last slot.
type Store interface {
	// Join admits a member at the given context, or reports which sizes fit
	// and admits nobody. It makes no member when the context doesn't fit.
	Join(ctx context.Context, m Member, cap Capacity) (Result, error)
	// ChangeContext moves a member to a new context if it fits, releasing
	// the old reservation in the same step. It keeps the old context and
	// reports what fits when the new one doesn't.
	ChangeContext(ctx context.Context, userID string, c Context, cap Capacity) (Result, error)
	// Leave removes a member, releasing their reservation. Their usage rows
	// stay for the reports.
	Leave(ctx context.Context, userID string) error
	// GetMember returns one member.
	GetMember(ctx context.Context, userID string) (Member, error)
	// ListMembers returns every member, State computed from Heartbeat.
	ListMembers(ctx context.Context) ([]Member, error)
	// Heartbeat says a member's gateway is running now.
	Heartbeat(ctx context.Context, userID string) error
	// SetAddress records the public address a member's computer is on. A
	// member who left is ErrNotFound, not made again.
	SetAddress(ctx context.Context, userID string, addr netip.Addr) error
	// RecordUsage adds a request's tokens to a member's day.
	RecordUsage(ctx context.Context, userID string, prompt, completion int) error
	// Usage returns every member's usage on a UTC day, YYYY-MM-DD.
	Usage(ctx context.Context, day string) ([]Usage, error)
	// Close releases the store.
	Close() error
}

// Day returns the UTC day key for a time.
func Day(t time.Time) string { return t.UTC().Format("2006-01-02") }

// Fits reports which context sizes fit next to a team's members, setting aside
// user's own reservation. It reserves nothing: Join and ChangeContext check
// again.
func Fits(members []Member, user string, cap Capacity) Result { return admit(members, user, cap) }

// Has reports whether the context fits.
func (r Result) Has(c Context) bool { return admits(r, c) }

// admit computes which context sizes fit alongside the active members, except
// exclude, whose own reservation is set aside (a context change releases it in
// the same step, so it must not count against the member moving).
func admit(members []Member, exclude string, cap Capacity) Result {
	r := Result{Fits512K: true, Fits1M: true}
	if !cap.Measured {
		// Nothing is measured: nothing is enforced, and every size is
		// offered. The caller says the capacity is not measured yet.
		return r
	}
	used := 0
	for _, m := range members {
		if m.UserID == exclude {
			continue
		}
		if m.State == StateActive {
			used += m.Context.Units()
		}
	}
	r.Fits512K = used+Context512K.Units() <= cap.Units
	r.Fits1M = used+Context1M.Units() <= cap.Units
	return r
}
