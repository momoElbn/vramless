package app

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/momoElbn/vramless/internal/antigravity"
	"github.com/momoElbn/vramless/internal/remote"
)

// maxJSONBody is the limit for the JSON bodies the app itself takes
// (preferences); a prompt to opencode may be larger and is limited in the
// proxy.
const maxJSONBody = 1 << 20 // 1 MiB

// serverConfig is what newServer needs. Tests build it with a fake
// opencode URL and a testing/fstest.MapFS interface.
type serverConfig struct {
	HostPort   string // "127.0.0.1:<port>": the only Host and Origin allowed
	Key        string // the one-time key in the window's URL
	Session    string // the value of the cookie the key buys
	ModelKey   string // opencode's, for the model of another computer; empty: none
	OcURL      string // opencode's base URL, http://127.0.0.1:<port>
	OcPassword string // opencode's HTTP Basic password
	PrefsDir   string // ~/.vramless, where app.json lives
	GPU        GPU
	Version    string // for /api/app/info
	Release    string // the release's tag, or empty
	UI         fs.FS  // the interface
	Log        *slog.Logger
	Stack      Stack                                               // nil: none
	PickFolder func(context.Context) (string, error)               // nil: no dialog
	OpenURL    func(url string) error                              // nil: no browser
	SkillsDir  string                                              // empty: ~/.agents/skills
	Reveal     func(path string) error                             // nil: the system's file manager
	UseProfile func(name string)                                   // nil: the AWS profile isn't the app's to change
	Notify     func(ctx context.Context, title, body string) error // nil: no notifications
	Opencode   *keeper                                             // nil in the tests of the rest
	SignIn     SignIn                                              // nil: none
	Command    Command                                             // nil: none
	Upgrade    Upgrade                                             // nil: none
	Quit       func()                                              // closes the window, and with it the app
	Install    func(ctx context.Context, name string, progress func(done, total int64)) error
	Guest      *remote.Guest                            // nil: no other computers
	Host       *remote.Host                             // nil: none are let in
	Hosting    func(on bool)                            // others may use this computer, or no longer
	AtLogin    func(ctx context.Context, on bool) error // starts `vramless host` at each sign-in; nil when it can't
	ByLogin    func(ctx context.Context) bool           // whether it does
	Front      func()
	OpenApp    func() error
	Agy        *antigravity.Agent                                                              // nil: one of its own
	Life       context.Context                                                                 //nolint:containedctx // the window's life, for what outlives a request
	Run        runFunc                                                                         // nil: runProgram
	Follow     func(ctx context.Context, line func(string), name string, args ...string) error // nil: followProgram
	Has        func(ctx context.Context, name string) bool                                     // nil: hasProgram
	AskClaude  func(ctx context.Context, dir string) ([]byte, error)                           // nil: askClaude
	OpenRouter string                                                                          // its site; empty: openrouter.DefaultSite
}

type server struct {
	hostPort   string
	key        string
	session    string
	modelKey   string
	cookieName string
	proxy      *ocProxy
	prefs      *prefsStore
	gpus       *gpuCache
	version    string
	release    string
	ui         fs.FS
	log        *slog.Logger
	fetches    fetches
	copying    sync.Mutex // one removal or restore of copies at a time
	dir        string     // ~/.vramless
	stack      Stack
	pickFolder func(context.Context) (string, error)
	openURL    func(url string) error
	skillsDir  string // where the person's own skills go
	reveal     func(path string) error
	useProfile func(name string)
	notify     func(ctx context.Context, title, body string) error
	run        runFunc
	follow     func(ctx context.Context, line func(string), name string, args ...string) error
	has        func(ctx context.Context, name string) bool
	install    func(ctx context.Context, name string, progress func(done, total int64)) error
	opencode   *keeper
	signIn     SignIn
	command    Command
	upgrade    Upgrade
	upgrading  upgrading
	quit       func()
	life       context.Context //nolint:containedctx // see serverConfig
	github     ghCache
	ghLogin    ghConnect
	accounts   accountConnect
	pace       time.Duration            // between two looks at a sign-in
	loading    time.Duration            // how long opencode may take to know its services
	loaded     atomic.Pointer[ocTarget] // the opencode that has had that time
	installs   installing
	updates    updates
	slow       patience
	guest      *remote.Guest
	host       *remote.Host
	hosting    func(on bool)
	atLogin    func(ctx context.Context, on bool) error
	byLogin    func(ctx context.Context) bool
	login      loginState
	windows    joined
	windowless atomic.Bool  // this process's own window is closed, and the server goes on
	pagesUntil atomic.Int64 // until when a host may open a page here, in Unix nanoseconds
	pages      atomic.Int32 // how many it may still open
	front      func()       // brings this process's window to the front
	openApp    func() error // opens a window in a process of its own
	opening    sync.Mutex
	agy        *antigravity.Agent
	freshening sync.Mutex // one look at Antigravity's models at a time
	askClaude  func(ctx context.Context, dir string) ([]byte, error)
	plans      plansCache
	watches    *watches
	me         atomic.Value // the person's name on GitHub, a string

	openRouterSite string
	orModels       openRouterCache
}

func newServer(c serverConfig) *server {
	// The cookie's name holds the port: two app servers on two ports keep
	// two cookies, and neither reads the other's.
	port := c.HostPort
	if i := strings.LastIndex(port, ":"); i >= 0 {
		port = port[i+1:]
	}
	s := &server{
		hostPort:   c.HostPort,
		key:        c.Key,
		session:    c.Session,
		modelKey:   c.ModelKey,
		cookieName: "vramless_app_" + port,
		proxy:      newOcProxy(c.OcURL, c.OcPassword, c.Log),
		prefs:      newPrefsStore(filepath.Join(c.PrefsDir, "app.json")),
		gpus:       newGPUCache(c.GPU),
		version:    c.Version,
		release:    c.Release,
		ui:         c.UI,
		log:        c.Log,
		dir:        c.PrefsDir,
		stack:      c.Stack,
		pickFolder: c.PickFolder,
		openURL:    c.OpenURL,
		skillsDir:  c.SkillsDir,
		reveal:     c.Reveal,
		useProfile: c.UseProfile,
		notify:     c.Notify,
		run:        c.Run,
		follow:     c.Follow,
		has:        c.Has,
		install:    c.Install,
		opencode:   c.Opencode,
		signIn:     c.SignIn,
		command:    c.Command,
		upgrade:    c.Upgrade,
		quit:       c.Quit,
		life:       c.Life,
		pace:       500 * time.Millisecond,
		loading:    5 * time.Second,
		guest:      c.Guest,
		host:       c.Host,
		hosting:    c.Hosting,
		atLogin:    c.AtLogin,
		byLogin:    c.ByLogin,
		front:      c.Front,
		openApp:    c.OpenApp,
		agy:        c.Agy,
		watches:    newWatches(c.PrefsDir),
	}
	s.proxy.rp.ModifyResponse = s.addAgy
	if s.agy == nil {
		s.agy = antigravity.New(antigravity.Options{Dir: filepath.Join(s.dir, "antigravity"), Version: s.version, Prepare: ownConsole, Log: s.log})
	}
	if s.life == nil {
		s.life = context.Background()
	}
	if s.skillsDir == "" {
		s.skillsDir = filepath.Join(homeDir(), ".agents", "skills")
	}
	if s.reveal == nil {
		s.reveal = reveal
	}
	s.openRouterSite = c.OpenRouter
	if s.askClaude = c.AskClaude; s.askClaude == nil {
		s.askClaude = askClaude
	}
	if s.follow == nil {
		s.follow = followProgram
	}
	if s.has == nil {
		s.has = hasProgram
	}
	if s.stack == nil {
		s.stack = noStack{}
	}
	if s.run == nil {
		s.run = runProgram
	}
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Every answer carries these: the app is local and private, its files
	// are never cached, and nothing may frame it.
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")

	// The server can run commands on this computer, so these checks are
	// never optional: another Host is DNS rebinding, another Origin is a
	// page from elsewhere, and a state change from a cross-site page is
	// refused by Sec-Fetch-Site.
	if r.Host != s.hostPort {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.hostPort {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}

	// The one-time key in the window's URL: compared in constant time,
	// then exchanged for the cookie.
	if r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Has("key") {
		s.handleKey(w, r, r.URL.Query().Get("key"))
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/running" { // before the key is sent here
		_, _ = io.WriteString(w, runningProof(s.key, r.URL.Query().Get("ask")))
		return
	}
	if strings.HasPrefix(r.URL.Path, openRouterPath+"/") { // opencode's too
		s.openRouterRelay(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, modelPath+"/") { // opencode's, with a key of its own
		s.modelHandler(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, remote.ShownPath) { // its address is the key
		if site := r.Header.Get("Sec-Fetch-Site"); !methodIs(r, http.MethodGet, http.MethodHead) || site == "cross-site" || site == "same-site" {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Security-Policy", shownPolicy)
		if !s.passedOn(w, r) {
			s.shownHandler(w, r)
		}
		return
	}
	if !s.hasCookie(r) {
		http.Error(w, "not signed in", http.StatusUnauthorized)
		return
	}

	switch {
	case r.URL.Path == "/api/app/window" && r.Method == http.MethodGet: // this process's own, for another one's window
		s.windowHandler(w, r)
	case r.URL.Path == "/api/app/end" && r.Method == http.MethodPost:
		s.endHandler(w, r)
	case s.passedOn(w, r):
	case strings.HasPrefix(r.URL.Path, "/api/"):
		s.serveAPI(w, r)
	default:
		if !methodIs(r, http.MethodGet, http.MethodHead) {
			methodNotAllowed(w)
			return
		}
		// Windows reads the types from the registry, where another program may
		// have made .js plain text; with nosniff the page would then be empty.
		if t := uiTypes[path.Ext(r.URL.Path)]; t != "" {
			h.Set("Content-Type", t)
		}
		http.FileServerFS(s.ui).ServeHTTP(w, r)
	}
}

// serveAPI answers a call of this computer's window or of a paired one's. Who
// asks was checked before.
func (s *server) serveAPI(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/app/wait":
		s.slow.wait(w, r, answerWithin)
	case strings.HasPrefix(r.URL.Path, remote.ShownPath): // a paired computer's window asks
		s.shownHandler(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/app/"):
		route, ok := s.appRoutes()[r.URL.Path]
		switch {
		case !ok:
			http.NotFound(w, r)
		case !methodIs(r, route.methods...):
			methodNotAllowed(w)
		default:
			s.slow.patiently(w, r, answerWithin, s.timed(route.serve))
		}
	case strings.HasPrefix(r.URL.Path, "/api/oc/"):
		s.timed(s.serveOc)(w, r)
	default:
		http.NotFound(w, r)
	}
}

// noticeable is how long a call may take before the log says so.
const noticeable = time.Second

// timed writes a call that took long to the log, so that a slow app can be
// looked into: its path, never what was asked or answered.
func (s *server) timed(serve http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		serve(w, r)
		if d := time.Since(start); s.log != nil && tooLong(r, d) {
			s.log.Info("slow", slog.String("call", r.Method+" "+r.URL.Path), slog.Int64("ms", d.Milliseconds()))
		}
	}
}

// tooLong leaves out the folder dialog, which waits for the person, a computer
// that may be off, and the calls that stay open.
func tooLong(r *http.Request, d time.Duration) bool {
	return d >= noticeable && r.URL.Path != "/api/app/folder" && r.URL.Path != othersPath && r.URL.Path != "/api/oc/event" && r.Header.Get("Upgrade") == ""
}

type appRoute struct {
	serve   http.HandlerFunc
	methods []string
}

// appRoutes are the app's own calls.
func (s *server) appRoutes() map[string]appRoute {
	get, post := []string{http.MethodGet}, []string{http.MethodPost}
	flow := []string{http.MethodGet, http.MethodPost, http.MethodDelete}
	return map[string]appRoute{
		"/api/app/info":                {s.infoHandler, []string{http.MethodGet, http.MethodHead}},
		"/api/app/prefs":               {s.prefsHandler, []string{http.MethodGet, http.MethodHead, http.MethodPut}},
		"/api/app/gpu":                 {func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, s.gpus.get(r.Context())) }, get},
		"/api/app/gpu/start":           {func(w http.ResponseWriter, r *http.Request) { s.gpuAction(w, r, "start") }, post},
		"/api/app/gpu/stop":            {func(w http.ResponseWriter, r *http.Request) { s.gpuAction(w, r, "stop") }, post},
		"/api/app/gpu/keep":            {func(w http.ResponseWriter, r *http.Request) { s.gpuAction(w, r, "keep") }, post},
		"/api/app/answered":            {s.answeredHandler, get},
		"/api/app/notify":              {s.notifyHandler, post},
		"/api/app/programs":            {s.programsHandler, []string{http.MethodGet, http.MethodPost}},
		"/api/app/update":              {s.updateHandler, []string{http.MethodGet, http.MethodPost}},
		"/api/app/command":             {s.commandHandler, post},
		"/api/app/aws":                 {s.awsHandler, flow},
		"/api/app/aws/page":            {s.awsPageHandler, post},
		"/api/app/aws/role":            {s.awsRoleHandler, post},
		"/api/app/openrouter":          {s.openRouterHandler, post},
		"/api/app/openrouter/models":   {s.openRouterModelsHandler, get},
		"/api/app/plans":               {s.plansHandler, get},
		"/api/app/setup/remove":        {s.removeHandler, post},
		"/api/app/erase":               {s.eraseHandler, post},
		"/api/app/github/connect":      {s.ghConnectHandler, flow},
		"/api/app/accounts":            {s.accountsHandler, get},
		"/api/app/accounts/connect":    {s.accountConnectHandler, flow},
		"/api/app/accounts/disconnect": {s.accountDropHandler, post},
		"/api/app/accounts/page":       {s.accountPageHandler, post},
		"/api/app/local":               {s.localHandler, []string{http.MethodGet, http.MethodPost}},
		"/api/app/setup":               {s.setupHandler, []string{http.MethodGet, http.MethodPut}},
		"/api/app/scores":              {s.scoresHandler, get},
		"/api/app/teams":               {s.teamsHandler, get},
		"/api/app/team":                {s.joinHandler, post},
		"/api/app/usage":               {s.usageHandler, get},
		"/api/app/account":             {s.accountHandler, get},
		"/api/app/git":                 {s.gitHandler, get},
		"/api/app/changes":             {s.changesHandler, get},
		"/api/app/copy":                {s.copyHandler, post},
		"/api/app/rules":               {s.rulesHandler, get},
		"/api/app/show":                {s.showHandler, post},
		"/api/app/copies":              {s.copiesHandler, []string{http.MethodGet, http.MethodPost}},
		"/api/app/task":                {s.taskHandler, []string{http.MethodDelete}},
		"/api/app/branch":              {s.branchHandler, post},
		"/api/app/fetch":               {s.fetchHandler, post},
		"/api/app/github":              {s.githubHandler, get},
		"/api/app/github/pr":           {s.pullHandler, post},
		"/api/app/github/pulls":        {s.pullsHandler, get},
		"/api/app/github/merge":        {s.mergeHandler, post},
		"/api/app/github/ready":        {s.readyHandler, post},
		"/api/app/github/edit":         {s.editHandler, post},
		"/api/app/github/pull":         {s.onePullHandler, get},
		"/api/app/watch":               {s.watchHandler, []string{http.MethodGet, http.MethodPut}},
		"/api/app/folder":              {s.folderHandler, post},
		"/api/app/folders":             {s.foldersHandler, get},
		"/api/app/open":                {s.openHandler, post},
		"/api/app/hosts":               {s.hostsHandler, []string{http.MethodGet, http.MethodDelete}},
		"/api/app/hosts/pair":          {s.pairHandler, post},
		"/api/app/hosts/use":           {s.useHandler, post},
		"/api/app/host":                {s.hostHandler, []string{http.MethodGet, http.MethodPut}},
		"/api/app/skills":              {s.skillsHandler, post},
		overviewPath:                   {s.overviewHandler, get},
		othersPath:                     {s.othersHandler, get},
	}
}

func (s *server) infoHandler(w http.ResponseWriter, r *http.Request) {
	away := remote.GuestOf(r.Context()) != "" // the command is the window's own computer's
	v := map[string]any{"version": s.version, "opencode": "", "home": homeDir(), "copies": s.copiesDir(), "skills": skillsOf(s.prefs.dir), "command": away || s.command == nil || s.command.Installed()}
	if s.opencode != nil {
		v["opencode"] = s.opencode.get().Version
	}
	writeJSON(w, http.StatusOK, v)
}

// commandHandler puts `vramless` on the person's PATH.
func (s *server) commandHandler(w http.ResponseWriter, r *http.Request) {
	if s.command == nil {
		writeError(w, http.StatusConflict, errors.New("the command is installed already"))
		return
	}
	if err := s.command.Install(r.Context()); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// uiTypes are the types of the interface's files.
var uiTypes = map[string]string{
	".css": "text/css; charset=utf-8",
	".js":  "text/javascript; charset=utf-8",
	".svg": "image/svg+xml",
}

// handleKey answers GET /?key=<key>: the right key sets the cookie and
// answers 303 to /, a wrong one 401.
func (s *server) handleKey(w http.ResponseWriter, r *http.Request, key string) {
	if subtle.ConstantTimeCompare([]byte(key), []byte(s.key)) != 1 {
		http.Error(w, "wrong key", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: no Secure, since 127.0.0.1 has no TLS
		Name:     s.cookieName,
		Value:    s.session,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Path:     "/",
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// hasCookie reports whether the request carries the session cookie; the
// value is compared in constant time.
func (s *server) hasCookie(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.session)) == 1
}

// gpuAction starts or stops the GPU. The call gets a context that outlives
// the request: the person may close the window while a start is under way.
// An error is 409 {"error"}.
func (s *server) gpuAction(w http.ResponseWriter, r *http.Request, action string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), gpuActionTimeout)
	defer cancel()
	var err error
	switch action {
	case "start":
		err = s.gpus.start(ctx)
	case "keep":
		err = s.gpus.keep(ctx)
	default:
		err = s.gpus.stop(ctx)
	}
	if err != nil {
		s.log.Debug("gpu action failed", slog.String("action", action), slog.String("error", err.Error()))
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *server) prefsHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		p, err := s.prefs.load()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, p)
	case http.MethodPut:
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
		var p Prefs
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad preferences: " + err.Error()})
			return
		}
		before, _ := s.prefs.load() // a broken file has no projects to keep
		saved, err := validatePrefs(p, before.Projects)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		saved.OpenRouter = before.OpenRouter // the server's own note, never the window's
		if err := s.prefs.set(saved); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if s.useProfile != nil && saved.Profile != before.Profile {
			s.useProfile(saved.Profile)
			s.gpus.invalidate()
		}
		if saved.NoGPU != before.NoGPU {
			s.gpus.invalidate()
		}
		if s.opencode != nil && !sameModels(saved, before) {
			go s.opencode.Refresh(s.life) // with the new models, once no task works
		}
		writeJSON(w, http.StatusOK, saved)
	default:
		methodNotAllowed(w)
	}
}

// serveOc proxies /api/oc/<path> to opencode. The path is checked against
// the allow list first; anything else is 404.
func (s *server) serveOc(w http.ResponseWriter, r *http.Request) {
	path, ok := ocAllowed(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// A prompt can carry a lot of context: 20 MiB, no more.
	if r.ContentLength > ocPromptBodyLimit {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "the prompt is too large"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, ocPromptBodyLimit)
	switch {
	case s.serveAgy(w, r, path):
	case isOwnCommand(r, path):
		s.ownCommand(w, r, path)
	case path == "event":
		s.serveEvents(w, r)
	default:
		s.proxy.serve(w, r)
	}
}

func methodIs(r *http.Request, methods ...string) bool {
	for _, m := range methods {
		if r.Method == m {
			return true
		}
	}
	return false
}

func methodNotAllowed(w http.ResponseWriter) {
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The headers are already out; nothing more to say.
		_ = err
	}
}
