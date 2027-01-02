package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/momoElbn/vramless/internal/private"
)

// The access levels of the preferences, from the contract.
const (
	accessAsk      = "ask"      // ask for everything
	accessCommands = "commands" // ask before commands (the default)
	accessFull     = "full"     // full access
)

const (
	suggestFree   = "free"
	suggestAlways = "always"
	suggestNever  = "never"
)

func validSuggest(s string) bool {
	return s == suggestFree || s == suggestAlways || s == suggestNever
}

// defaultEffort is what new tasks ask of a model that takes an effort.
const defaultEffort = "medium"

var (
	validEffort  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	validProfile = regexp.MustCompile(`^[^\x00-\x1f\[\]]{0,128}$`)
)

// maxLimit is the highest daily limit, in USD.
const maxLimit = 10000

// maxProjects is how many folders the interface may list.
const maxProjects = 100

// Prefs are the desktop app's preferences, in <Dir>/app.json, readable by
// their owner alone.
type Prefs struct {
	Projects []string  `json:"projects"`
	Model    *ModelRef `json:"model"`
	Plan     *ModelRef `json:"plan"` // the one chosen for Plan; nil: the hybrid mode's, else Model
	// PlanAt is the hybrid mode Plan was chosen under: another one, set since,
	// goes before it.
	PlanAt  string `json:"plan_at"`
	Access  string `json:"access"`
	Effort  string `json:"effort"`  // the model's own word for it, such as medium
	InPlace bool   `json:"inplace"` // new tasks work in the project's folder, not in a copy
	Profile string `json:"profile"` // the AWS profile; empty is the environment's
	Quiet   bool   `json:"quiet"`   // no notifications
	// Limit is what a day (UTC) may cost, in USD; 0: no limit. The window
	// watches it: LimitStop turns the GPU off then, else it only says so.
	Limit     float64 `json:"limit"`
	LimitStop bool    `json:"limit_stop"`
	// Helper is the model that a task's helpers run on (D69); nil: the task's own.
	Helper *ModelRef `json:"helper"`
	Local  *Local    `json:"local"` // the person's own model server (D68); nil: none
	// NoGPU leaves the stack unused (D75): other models answer, and what is in
	// AWS waits as it is.
	NoGPU bool `json:"no_gpu"`
	// Backup is the OpenRouter model a task goes on with when a plan reaches
	// its limit (D88); nil: the first of the proposed ones.
	Backup *ModelRef `json:"backup"`
	// OpenRouter says that opencode has a key for it, so it is offered. The
	// server sets it.
	OpenRouter bool `json:"openrouter"`
	// Suggest says when the message box proposes what to write next (D100):
	// "free" only asks a model that costs nothing more, "always", or "never".
	Suggest string `json:"suggest"`
	// Panel is how wide the person made the side panel, in pixels; 0: as it
	// comes. The page keeps it between that and a third of the window.
	Panel int `json:"panel"`
}

const maxPanel = 10000

// ModelRef is one model of the catalog: the provider and the model's id.
type ModelRef struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
}

func (m *ModelRef) valid() bool { return m == nil || m.ProviderID != "" && m.ID != "" }

// defaultPrefs is what a missing file means: no projects, no model, access
// "commands".
func defaultPrefs() Prefs {
	return Prefs{Projects: []string{}, Model: nil, Access: accessCommands, Effort: defaultEffort, Suggest: suggestFree}
}

type prefsStore struct {
	mu   sync.Mutex
	path string // <Dir>/app.json
	dir  string
}

func newPrefsStore(path string) *prefsStore {
	return &prefsStore{path: path, dir: filepath.Dir(path)}
}

// load reads the file. A missing file is the default; a broken one is an
// error, and it is not overwritten silently: a PUT renames it first.
func (s *prefsStore) load() (Prefs, error) {
	s.mu.Lock() // Windows can't replace a file that is being read
	defer s.mu.Unlock()
	return s.read()
}

func (s *prefsStore) read() (Prefs, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultPrefs(), nil
	}
	if err != nil {
		return Prefs{}, fmt.Errorf("read %s: %w", s.path, err)
	}
	return parsePrefs(data, s.path)
}

// parsePrefs checks that the file holds what the interface reads. Whether a
// project folder still exists is not checked here: it may have been removed
// since it was saved.
func parsePrefs(data []byte, path string) (Prefs, error) {
	var p Prefs
	if err := json.Unmarshal(data, &p); err != nil {
		return Prefs{}, fmt.Errorf("%w: %s: %w", errBroken, path, err)
	}
	if !validAccess(p.Access) {
		return Prefs{}, fmt.Errorf("%w: %s: unknown access %q", errBroken, path, p.Access)
	}
	if !p.Model.valid() || !p.Plan.valid() || !p.Helper.valid() || !p.Backup.valid() {
		return Prefs{}, fmt.Errorf("%w: %s: model needs providerID and id", errBroken, path)
	}
	for _, proj := range p.Projects {
		if !filepath.IsAbs(proj) {
			return Prefs{}, fmt.Errorf("%w: %s: project %q is not absolute", errBroken, path, proj)
		}
	}
	if p.Projects == nil {
		p.Projects = []string{}
	}
	if !validEffort.MatchString(p.Effort) {
		p.Effort = defaultEffort // also a file from before there was one
	}
	if !validSuggest(p.Suggest) {
		p.Suggest = suggestFree // the same
	}
	return p, nil
}

// errBroken marks a preferences file that cannot be read as preferences.
var errBroken = errors.New("broken preferences")

// validatePrefs checks what a PUT may save and cleans the projects: each is
// an absolute path of an existing directory, cleaned with filepath.Clean,
// without duplicates (case-insensitive on Windows), at most 100. A project that
// was saved before may be gone since (an unplugged drive): it stays, or nothing
// else could be saved.
func validatePrefs(p Prefs, before []string) (Prefs, error) {
	out := Prefs{Projects: []string{}, Model: p.Model, Plan: p.Plan, PlanAt: p.PlanAt, Access: p.Access, Effort: p.Effort, InPlace: p.InPlace, Profile: p.Profile, Quiet: p.Quiet, Limit: p.Limit, LimitStop: p.LimitStop, Helper: p.Helper, Local: p.Local, NoGPU: p.NoGPU, Backup: p.Backup, Suggest: p.Suggest, Panel: p.Panel}
	if p.Panel < 0 || p.Panel > maxPanel {
		return Prefs{}, errors.New("panel is a width in pixels")
	}
	if p.Limit < 0 || p.Limit > maxLimit {
		return Prefs{}, fmt.Errorf("a daily limit is between $0 and $%d", maxLimit)
	}
	if out.Suggest == "" {
		out.Suggest = suggestFree
	}
	if !validSuggest(out.Suggest) {
		return Prefs{}, fmt.Errorf("suggest must be %q, %q or %q", suggestFree, suggestAlways, suggestNever)
	}
	if out.Effort == "" {
		out.Effort = defaultEffort
	}
	if !validEffort.MatchString(out.Effort) {
		return Prefs{}, fmt.Errorf("effort %q is not a word", p.Effort)
	}
	if len(p.PlanAt) > 128 {
		return Prefs{}, errors.New("plan_at is not a frontier model")
	}
	if !validProfile.MatchString(p.Profile) {
		return Prefs{}, errors.New("that isn't the name of an AWS profile")
	}
	if !validAccess(p.Access) {
		return Prefs{}, fmt.Errorf("access must be %q, %q or %q", accessAsk, accessCommands, accessFull)
	}
	if len(p.Projects) > maxProjects {
		return Prefs{}, fmt.Errorf("at most %d projects", maxProjects)
	}
	for _, proj := range p.Projects {
		if !filepath.IsAbs(proj) {
			return Prefs{}, fmt.Errorf("project %q is not an absolute path", proj)
		}
		proj = filepath.Clean(proj)
		info, err := os.Stat(proj)
		if (err != nil || !info.IsDir()) && !slices.Contains(before, proj) {
			return Prefs{}, fmt.Errorf("project %q is not an existing directory", proj)
		}
		for _, seen := range out.Projects {
			if sameFolder(seen, proj) {
				return Prefs{}, fmt.Errorf("project %q is listed twice", proj)
			}
		}
		out.Projects = append(out.Projects, proj)
	}
	if err := out.Local.check(); err != nil {
		return Prefs{}, err
	}
	if !out.Model.valid() || !out.Plan.valid() || !out.Helper.valid() || !out.Backup.valid() {
		return Prefs{}, errors.New("model needs providerID and id")
	}
	return out, nil
}

// sameFolder compares two project paths; on Windows folder names are
// case-insensitive, so "C:\Temp\a" and "c:\temp\A" are the same folder.
func sameFolder(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func validAccess(access string) bool {
	return access == accessAsk || access == accessCommands || access == accessFull
}

// set saves the validated preferences, owner only: a temporary file in the
// same directory, renamed over app.json. A file that is broken already is
// renamed to app.json.broken first, never overwritten silently.
func (s *prefsStore) set(p Prefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(p)
}

// change saves what edit makes of the preferences, if it reports a change. No
// other change comes in between.
func (s *prefsStore) change(edit func(*Prefs) bool) (Prefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.read()
	if err != nil || !edit(&p) {
		return p, err
	}
	return p, s.write(p)
}

func (s *prefsStore) write(p Prefs) error {
	if data, err := os.ReadFile(s.path); err == nil {
		if _, perr := parsePrefs(data, s.path); perr != nil {
			// Broken already: keep it as app.json.broken, never
			// overwrite it silently.
			if rerr := os.Rename(s.path, s.path+".broken"); rerr != nil {
				return fmt.Errorf("rename the broken %s: %w", s.path, rerr)
			}
		}
	}

	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("app: preferences: %w", err)
	}
	data = append(data, '\n')

	if err := private.MkdirAll(s.dir); err != nil {
		return fmt.Errorf("app: preferences directory: %w", err)
	}
	f, err := os.CreateTemp(s.dir, "app.json.*.tmp")
	if err != nil {
		return fmt.Errorf("app: preferences: %w", err)
	}
	tmp := f.Name()
	if err := writeAndRestrict(f, tmp, data); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("app: preferences: %w", err)
	}
	return nil
}

// forget deletes the file: the next load is the default.
func (s *prefsStore) forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("app: preferences: %w", err)
	}
	return nil
}

// writeAndRestrict writes data through the open file and makes it readable
// by its owner alone, removing it on any failure.
func writeAndRestrict(f *os.File, tmp string, data []byte) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("app: preferences: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("app: preferences: %w", err)
	}
	if err := private.Restrict(tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("app: preferences: %w", err)
	}
	return nil
}

// SavedProfile is the AWS profile the person chose in the app that keeps its
// files in dir; empty when they chose none.
func SavedProfile(dir string) string {
	p, err := newPrefsStore(filepath.Join(dir, "app.json")).load()
	if err != nil {
		return ""
	}
	return p.Profile
}

// NoGPU says whether the person chose, in the app that keeps its files in dir,
// to work without the stack (D75).
func NoGPU(dir string) bool {
	p, err := newPrefsStore(filepath.Join(dir, "app.json")).load()
	return err == nil && p.NoGPU
}
