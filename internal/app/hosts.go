package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// ---- the app on another computer (D70). The window always talks to its own
// server. When it shows another computer, that server passes the calls on over
// internal/remote's line, and the host's server answers them.

// here are the calls that belong to the computer the window is on, whichever
// computer it shows. A paired computer can't make them on the host: it can't let
// others in, replace the program or open anything on the host's screen.
var here = map[string]bool{
	"/api/app/hosts":      true,
	"/api/app/hosts/pair": true,
	"/api/app/hosts/use":  true,
	"/api/app/host":       true,
	"/api/app/update":     true,
	"/api/app/command":    true,
	"/api/app/open":       true,
	"/api/app/notify":     true,
	"/api/app/folder":     true,
	"/api/app/erase":      true,
	othersPath:            true,
}

// signIns are the calls after which a host may have a page to open here.
var signIns = map[string]bool{
	"/api/app/github/connect":   true,
	"/api/app/accounts/connect": true,
	"/api/app/accounts/page":    true,
	"/api/app/programs":         true,
}

// passedOn answers a call with the computer the window shows, when that is
// another one.
func (s *server) passedOn(w http.ResponseWriter, r *http.Request) bool {
	if s.guest == nil || here[r.URL.Path] || !strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	l := s.guest.Active()
	// A page belongs to the computer it was loaded for. After another window
	// chose another one, what it says is about the wrong computer.
	if page := r.Header.Get("X-Vramless-Computer"); page != "" && page != shownAs(l) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the window shows another computer now", "moved": true})
		return true
	}
	if l == nil || r.URL.Path == "/api/app/wait" && s.slow.has(r.URL.Query().Get("id")) {
		return false
	}
	if signIns[r.URL.Path] && r.Method == http.MethodPost {
		s.pagesUntil.Store(time.Now().Add(20 * time.Minute).UnixNano())
		s.pages.Store(1)
	}
	r.Body = http.MaxBytesReader(w, r.Body, ocPromptBodyLimit)
	l.ServeHTTP(w, r)
	return true
}

// shownAs is how a page names the computer it is about.
func shownAs(l *remote.Link) string {
	if l == nil {
		return "here"
	}
	return l.Host().ID()
}

// openForHost opens a page that the host has for the person: a sign-in's, and
// only while there is one: a page for each.
func (s *server) openForHost(page string) {
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || s.openURL == nil || time.Now().UnixNano() > s.pagesUntil.Load() || s.pages.Add(-1) < 0 {
		s.log.Warn("the other computer asked for a page that isn't a sign-in's")
		return
	}
	if err := s.openURL(u.String()); err != nil {
		s.log.Warn("the browser didn't open", slog.String("error", err.Error()))
	}
}

// opener opens a page in the browser of the computer that asks; nil where
// there is none.
func (s *server) opener(r *http.Request) func(string) error {
	if id := remote.GuestOf(r.Context()); id != "" {
		return func(page string) error { return s.host.OpenPage(id, page) }
	}
	return s.openURL
}

// atTheHost refuses what only works in front of this computer.
func atTheHost(w http.ResponseWriter, r *http.Request, what string) bool {
	if remote.GuestOf(r.Context()) == "" {
		return false
	}
	writeError(w, http.StatusConflict, fmt.Errorf("%s on %s itself, in Vramless there", what, remote.ThisName()))
	return true
}

// serveGuest answers a paired computer. Its key was checked already.
func (s *server) serveGuest(w http.ResponseWriter, r *http.Request) {
	if here[r.URL.Path] {
		writeError(w, http.StatusForbidden, errors.New("that can only be done on "+remote.ThisName()))
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r) // the window's files are its own computer's
		return
	}
	if r.URL.Path == sharedServers || r.URL.Path == sharedChat {
		s.sharedHandler(w, r)
		return
	}
	s.serveAPI(w, r)
}

// hostsHandler lists the other computers (GET, with ?look also whether they are
// there) or ends a pairing (DELETE {"id"}).
func (s *server) hostsHandler(w http.ResponseWriter, r *http.Request) {
	if s.guest == nil {
		writeError(w, http.StatusNotImplemented, errors.New("this app can't use another computer"))
		return
	}
	if r.Method == http.MethodDelete {
		var in struct{ ID string }
		if !readJSON(w, r, &in) {
			return
		}
		if err := s.guest.Forget(in.ID); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		s.giveUpModel(in.ID)
	}
	list, err := s.guest.Hosts(r.Context(), r.URL.Query().Has("look"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	type place struct {
		remote.Place
		Older string `json:"older,omitempty"` // as below
	}
	v := struct {
		Name    string  `json:"name"` // this computer's
		Version string  `json:"version"`
		Active  string  `json:"active"`          // the host the window shows; empty: this computer
		State   string  `json:"state,omitempty"` // of the line to it
		Older   string  `json:"older,omitempty"` // here or there: the one that needs an update
		Hosts   []place `json:"hosts"`
	}{Name: remote.ThisName(), Version: s.release, Hosts: []place{}}
	for _, p := range list {
		v.Hosts = append(v.Hosts, place{p, s.older(p.Version)})
	}
	if l := s.guest.Active(); l != nil {
		v.Active, v.State, v.Older = l.Host().ID(), l.State(), s.older(l.Version())
	}
	writeJSON(w, http.StatusOK, v)
}

// older says which of this computer and one with that version needs an update:
// here, there, or neither.
func (s *server) older(there string) string {
	switch {
	case newer(there, s.release):
		return "here"
	case newer(s.release, there):
		return "there"
	}
	return ""
}

func (s *server) pairHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ Address, Code string }
	if !readJSON(w, r, &in) {
		return
	}
	if s.guest == nil {
		writeError(w, http.StatusNotImplemented, errors.New("this app can't use another computer"))
		return
	}
	c, err := s.guest.Pair(r.Context(), in.Address, in.Code)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": c.ID(), "name": c.Name})
}

// useHandler shows another computer in the window, or this one: {"id":""}.
func (s *server) useHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID *string }
	if !readJSON(w, r, &in) {
		return
	}
	if s.guest == nil {
		writeError(w, http.StatusNotImplemented, errors.New("this app can't use another computer"))
		return
	}
	if in.ID == nil {
		writeError(w, http.StatusBadRequest, errors.New("which computer?"))
		return
	}
	if err := s.guest.Use(*in.ID); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// hostState is GET /api/app/host: how others use this computer, and whether the
// system starts Vramless for them at each login; null where it can't (D97).
type hostState struct {
	remote.HostState
	AtLogin *bool `json:"at_login"`
}

// loginState is what the system last said about the start at login. The page asks
// every other second, and on Windows the answer takes a program.
type loginState struct {
	mu sync.Mutex
	at time.Time
	on bool
}

func (s *server) startsAtLogin(ctx context.Context) *bool {
	if s.atLogin == nil || s.byLogin == nil {
		return nil
	}
	s.login.mu.Lock()
	defer s.login.mu.Unlock()
	if s.login.at.IsZero() || time.Since(s.login.at) > time.Minute {
		s.login.on, s.login.at = s.byLogin(ctx), time.Now()
	}
	on := s.login.on
	return &on
}

// startAtLogin has the system start `vramless host` at each login, or no longer.
func (s *server) startAtLogin(ctx context.Context, on bool) error {
	if s.atLogin == nil {
		return errors.New("Vramless can't start at login on this computer") //nolint:staticcheck,revive // ST1005: a name
	}
	if on && !s.host.Letting() {
		return errors.New("let your other computers use this one first")
	}
	s.login.mu.Lock()
	defer s.login.mu.Unlock()
	s.login.at = time.Time{} // whatever happens, the system is asked again
	if err := s.atLogin(ctx, on); err != nil {
		return fmt.Errorf("the start at login: %w", err)
	}
	return nil
}

// hostHandler is this computer as the one that others use: who may (GET), and
// PUT {"on"}, {"at_login"}, {"code":true} or {"remove":"<id>"}.
func (s *server) hostHandler(w http.ResponseWriter, r *http.Request) {
	if s.host == nil {
		writeError(w, http.StatusNotImplemented, errors.New("this app can't let other computers in"))
		return
	}
	if r.Method == http.MethodPut {
		var in struct {
			On      *bool
			AtLogin *bool `json:"at_login"`
			Code    bool
			Remove  string
		}
		if !readJSON(w, r, &in) {
			return
		}
		var err error
		switch {
		case in.On != nil:
			err = s.letIn(r.Context(), *in.On)
		case in.AtLogin != nil:
			err = s.startAtLogin(r.Context(), *in.AtLogin)
		case in.Code:
			_, _, err = s.host.Code()
		case in.Remove != "":
			err = s.host.Forget(in.Remove)
		default:
			writeError(w, http.StatusBadRequest, errors.New("on, at_login, code or remove"))
			return
		}
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	v, err := s.host.State()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, hostState{v, s.startsAtLogin(r.Context())})
}

// unpairAll ends the pairings with other computers, in both directions.
func (s *server) unpairAll(ctx context.Context) error {
	if s.host != nil {
		v, err := s.host.State()
		if err != nil {
			return err
		}
		if v.On {
			if err := s.letIn(ctx, false); err != nil {
				return err
			}
		}
		for _, c := range v.Paired {
			if err := s.host.Forget(c.ID); err != nil {
				return err
			}
		}
	}
	if s.guest == nil {
		return nil
	}
	list, err := s.guest.Hosts(ctx, false)
	if err != nil {
		return err
	}
	for _, c := range list {
		if err := s.guest.Forget(c.ID); err != nil {
			return err
		}
	}
	return nil
}

// letIn turns the switch. Nobody let in, nothing to start at login either: that
// ends with it. Turning it on starts nothing at login, the person chooses that.
func (s *server) letIn(ctx context.Context, on bool) error {
	was := s.host.Letting()
	if err := s.host.Turn(on); err != nil {
		return err
	}
	s.stays()
	if !on {
		if was && s.atLogin != nil {
			if err := s.startAtLogin(ctx, false); err != nil {
				s.log.Warn("Vramless still starts at login", slog.String("error", err.Error()))
			}
		}
		return nil
	}
	// The first look at the network is a moment away.
	for range 30 {
		if v, err := s.host.State(); err != nil || len(v.Addresses) > 0 || v.Problem != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if v, err := s.host.State(); err == nil && len(v.Paired) == 0 {
		_, _, err = s.host.Code() // what the person needs next
		return err
	}
	return nil
}

// ---- the folders of the computer that answers, where its own dialog would open
// on the wrong screen

// maxFolders is how many folders of one place are listed.
const maxFolders = 1000

type folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git,omitempty"`
}

type folders struct {
	Dir     string   `json:"dir"`
	Parent  string   `json:"parent"` // empty at the top
	Folders []folder `json:"folders"`
	Drives  []string `json:"drives,omitempty"` // Windows, when there are several
}

// foldersHandler lists the folders in ?dir, or in the person's home.
func (s *server) foldersHandler(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("dir")
	if dir == "" {
		dir = homeDir()
	}
	if !filepath.IsAbs(dir) {
		writeError(w, http.StatusBadRequest, errors.New("the folder's whole path is needed"))
		return
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusConflict, fmt.Errorf("%s can't be read", dir))
		return
	}
	v := folders{Dir: dir, Folders: []folder{}, Drives: drives()}
	if p := filepath.Dir(dir); p != dir {
		v.Parent = p
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "$") || len(v.Folders) == maxFolders {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if !e.IsDir() { // a link to a folder is one too
			if info, err := os.Stat(path); err != nil || !info.IsDir() || !info.Mode().IsDir() { //nolint:gosec // G703: listing the folder the person asks for is what this is
				continue
			}
		}
		_, err := os.Stat(filepath.Join(path, ".git")) //nolint:gosec // G703: as above
		v.Folders = append(v.Folders, folder{Name: e.Name(), Path: path, Git: err == nil})
	}
	slices.SortStableFunc(v.Folders, func(a, b folder) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	writeJSON(w, http.StatusOK, v)
}

// drives are Windows' drives, when there is a choice.
func drives() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	var out []string
	for d := 'C'; d <= 'Z'; d++ {
		root := string(d) + `:\`
		if _, err := os.Stat(root); err == nil {
			out = append(out, root)
		}
	}
	if len(out) < 2 {
		return nil
	}
	return out
}
