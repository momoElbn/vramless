package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Stack is the stack's settings and what it cost; it is implemented in
// cmd/vramless.
type Stack interface {
	Setup(ctx context.Context) (Setup, error)               // reads files only
	Scores(ctx context.Context, fresh bool) (Scores, error) // asks AWS, or a recent copy
	Save(ctx context.Context, c SetupChange) error          // returns once saved; a start goes on by itself
	Teams(ctx context.Context) ([]Team, error)              // asks AWS in every region
	Join(ctx context.Context, c TeamChange) error           // as Save; also changes a member's place
	Usage(ctx context.Context, days int) (Usage, error)
	// Answered lists the gateway's requests of one opencode session: which
	// model really answered, the oldest first.
	Answered(ctx context.Context, session string) ([]Answered, error)
	Account(ctx context.Context) (Account, error)
	// Remove deletes the stack from AWS, and with weights the model's files
	// too. It returns once it is under way; the GPU's status says the rest.
	Remove(ctx context.Context, weights, forget bool) error
	// Erase deletes every stack from AWS, with the models' files, and then the
	// settings and the usage. It returns when that is done, which takes minutes.
	// A team that others have joined stays for them.
	Erase(ctx context.Context) error
	// ConnectOpenRouter has the person authorize Vramless in the browser, and
	// keeps the key in SSM.
	ConnectOpenRouter(ctx context.Context) error
}

// Setup is the stack as it is, and what it can be changed to.
type Setup struct {
	Stack      string          `json:"stack"`
	Configured bool            `json:"configured"` // the person has set it up
	Deployed   bool            `json:"deployed"`   // it is in AWS, so its region can't change
	Team       bool            `json:"team"`       // a team's, which the person is on
	Own        *SetupOwn       `json:"own"`        // on a team, the GPU of their own that waits; null: none
	GPU        bool            `json:"gpu"`        // false: a frontier model answers everything
	Region     string          `json:"region"`
	Model      string          `json:"model"`
	Fallback   string          `json:"fallback"` // a name of Frontier, or off
	Hybrid     string          `json:"hybrid"`
	Provider   string          `json:"provider"` // bedrock, openrouter, or the name of an API of the person's
	Canada     bool            `json:"canada"`   // only Montreal, and no model outside Canada
	Idle       int             `json:"idle"`     // minutes
	Regions    []SetupRegion   `json:"regions"`
	Tiers      []SetupTier     `json:"tiers"`
	Models     []SetupModel    `json:"models"`
	Frontier   []SetupFrontier `json:"frontier"`
	Providers  []SetupProvider `json:"providers"`
	Bedrock    []SetupBedrock  `json:"bedrock"` // the catalog's models on Bedrock, whoever Provider is
	Default    string          `json:"default_frontier"`
	Bench      string          `json:"bench"` // the benchmark of the models' scores
}

// SetupRegion, SetupTier, SetupModel, SetupFrontier and SetupProvider are the
// choices of a Setup.
type SetupRegion struct {
	ID   string `json:"id"`
	City string `json:"city"`
}

type SetupTier struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	GPU  string `json:"gpu"`
	VRAM string `json:"vram"`
}

type SetupModel struct {
	ID      string   `json:"id"`
	Served  string   `json:"served"` // opencode's name for it
	Tier    string   `json:"tier"`
	Family  string   `json:"family"`
	Brand   string   `json:"brand"`
	Context string   `json:"context"`
	Score   *float64 `json:"score"`
	Types   []string `json:"types"`
	Notice  string   `json:"notice,omitempty"`
}

type SetupFrontier struct {
	ID     string  `json:"id"`
	Served string  `json:"served"`
	Name   string  `json:"name"`
	In     float64 `json:"in"` // USD per 1M tokens on Bedrock; 0 when unknown
	Out    float64 `json:"out"`
	Where  string  `json:"where"` // "the US", "Canada", "any region"
	Canada bool    `json:"canada"`
	Ready  bool    `json:"ready"`  // a new AWS account can call it
	Images bool    `json:"images"` // it reads pictures
	// Efforts are the reasoning efforts it takes: empty when it is fixed, null when not known.
	Efforts []string `json:"efforts"`
}

// SetupBedrock is a model of the catalog as opencode's own Bedrock provider
// names it: opencode lists all of Bedrock, and the app shows only these.
type SetupBedrock struct {
	ID    string   `json:"id"` // the catalog's name
	Name  string   `json:"name"`
	IDs   []string `json:"ids"`   // Bedrock's, the one of the stack's routing first
	Ready bool     `json:"ready"` // a new AWS account can call it
}

type SetupProvider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Line string `json:"line"`
}

// Scores are AWS's Spot placement scores and prices by GPU type and region.
type Scores struct {
	At     time.Time                   `json:"at"`
	Types  map[string]map[string]Score `json:"types"`
	Quotas map[string]Quota            `json:"quotas"` // by region
	VCPUs  map[string]int32            `json:"vcpus"`  // what a GPU type counts for in the quota; one that isn't known is left out
}

// Score is 1 (unlikely) to 10, 0 when AWS gave none; Price the highest Spot
// price an hour, 0 when unknown.
type Score struct {
	Score int     `json:"score"`
	Price float64 `json:"price"`
}

// Quota is the account's Spot quota for these GPUs in a region.
type Quota struct {
	VCPUs *int32 `json:"vcpus"` // null when it couldn't be read
	Asked int32  `json:"asked"`
	URL   string `json:"url"`
}

// SetupChange is what the person chose. Start also starts the GPU with it; on
// a GPU that runs, it restarts.
type SetupChange struct {
	Region   string `json:"region"`
	Model    string `json:"model"`
	GPU      bool   `json:"gpu"`
	Fallback string `json:"fallback"`
	Hybrid   string `json:"hybrid"`
	Provider string `json:"provider"`
	Canada   bool   `json:"canada"`
	Idle     int    `json:"idle"`
	Start    bool   `json:"start"`
	// Whose answers the need "whose": "mine", from another computer, or
	// "other", a colleague's.
	Whose string `json:"whose,omitempty"`
}

// SetupOwn is the person's own GPU while the app is on a team's.
type SetupOwn struct {
	SetupChange
	Deployed bool `json:"deployed"`
}

// Team is a team's GPU in the person's AWS account.
type Team struct {
	Stack     string   `json:"stack"`
	Region    string   `json:"region"`
	City      string   `json:"city"`
	Model     string   `json:"model"`
	Name      string   `json:"name"` // the model's, as people know it
	Brand     string   `json:"brand"`
	GPU       string   `json:"gpu"`
	VRAM      string   `json:"vram"`
	On        bool     `json:"on"`        // it runs now
	Connected []string `json:"connected"` // the others who are on it now
	Others    []string `json:"others"`    // the others who have joined it, connected or not
	Fits      []string `json:"fits"`      // the contexts the person can reserve now: 1M, 512K
	Member    bool     `json:"member"`    // this computer has joined it
	Current   bool     `json:"current"`   // the app is on it
	Context   string   `json:"context"`   // the one a member reserves
	Username  string   `json:"username"`  // a member's, or a suggestion
	Problem   string   `json:"problem,omitempty"`
}

// TeamChange joins a team, or changes a member's place on it.
type TeamChange struct {
	Stack    string `json:"stack"`
	Region   string `json:"region"`
	Context  string `json:"context"`  // 1M or 512K
	Username string `json:"username"` // for a new member
	Fallback string `json:"fallback"`
	Hybrid   string `json:"hybrid"`
	Canada   bool   `json:"canada"`
	Start    bool   `json:"start"`
}

// Usage is what the stack cost, by UTC day and by opencode session. A cost is
// null when a price isn't known, never 0.
type Usage struct {
	Days  []UsageDay           `json:"days"` // the oldest first, none left out
	Tasks map[string]UsageTask `json:"tasks"`
	NoGPU bool                 `json:"no_gpu"`
}

type UsageDay struct {
	Day      string   `json:"day"` // 2006-01-02
	Hours    float64  `json:"hours"`
	GPU      *float64 `json:"gpu"`
	Frontier *float64 `json:"frontier"`
	Requests int      `json:"requests"`
}

type UsageTask struct {
	Minutes  float64  `json:"minutes"`
	Frontier *float64 `json:"frontier"`
	Cost     *float64 `json:"cost"`
}

// Answered is one request the gateway served.
type Answered struct {
	At      int64  `json:"at"` // unix milliseconds, from its start to its end
	Until   int64  `json:"until"`
	Backend string `json:"backend"`          // gpu, or the frontier model's: bedrock, openrouter, api
	Model   string `json:"model"`            // the catalog's name of the frontier model; empty for the GPU's
	Reason  string `json:"reason,omitempty"` // why it answered in the GPU's place: cold, warming, draining, overload, gpu_failed
}

// Account is the AWS account and the profile that reaches it.
type Account struct {
	Account  string   `json:"account"` // the last 4 digits; empty when AWS didn't answer
	Profile  string   `json:"profile"`
	Profiles []string `json:"profiles"`
	Problem  string   `json:"problem,omitempty"`
	Style    string   `json:"style"` // how the profile signs in: console, company, other, or empty: not at all
}

type noStack struct{}

var errNoStack = errors.New("the app runs without a stack")

func (noStack) Setup(context.Context) (Setup, error)                 { return Setup{}, errNoStack }
func (noStack) Scores(context.Context, bool) (Scores, error)         { return Scores{}, errNoStack }
func (noStack) Save(context.Context, SetupChange) error              { return errNoStack }
func (noStack) Teams(context.Context) ([]Team, error)                { return nil, errNoStack }
func (noStack) Join(context.Context, TeamChange) error               { return errNoStack }
func (noStack) Usage(context.Context, int) (Usage, error)            { return Usage{}, errNoStack }
func (noStack) Answered(context.Context, string) ([]Answered, error) { return nil, errNoStack }
func (noStack) Account(context.Context) (Account, error)             { return Account{}, errNoStack }

func (noStack) Remove(context.Context, bool, bool) error { return errNoStack }
func (noStack) ConnectOpenRouter(context.Context) error  { return errNoStack }
func (noStack) Erase(context.Context) error              { return errNoStack }

// answer writes v, or the error as 409 {"error"}.
func answer(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// Needs is an error that the person can fix in the window: by signing in to AWS
// ("aws"), connecting OpenRouter ("openrouter"), choosing a GPU that the AWS
// quota allows ("quota"), or saying whether the account's GPU is theirs ("whose").
type Needs struct{ What, Text string }

func (n Needs) Error() string { return n.Text }

func writeError(w http.ResponseWriter, code int, err error) {
	v := map[string]string{"error": err.Error()}
	var needs Needs
	if errors.As(err, &needs) {
		v["needs"] = needs.What
	}
	writeJSON(w, code, v)
}

// readJSON decodes a request's body into v, or answers 400.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request: "+err.Error()))
		return false
	}
	return true
}

func (s *server) setupHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		v, err := s.stack.Setup(r.Context())
		answer(w, v, err)
		return
	}
	var c SetupChange
	if !readJSON(w, r, &c) {
		return
	}
	s.change(w, r, func(ctx context.Context) error { return s.stack.Save(ctx, c) })
}

func (s *server) teamsHandler(w http.ResponseWriter, r *http.Request) {
	v, err := s.stack.Teams(r.Context())
	answer(w, v, err)
}

func (s *server) joinHandler(w http.ResponseWriter, r *http.Request) {
	var c TeamChange
	if !readJSON(w, r, &c) {
		return
	}
	s.change(w, r, func(ctx context.Context) error { return s.stack.Join(ctx, c) })
}

// change saves something about the stack and answers with the setup as it is
// then. It goes on when the window closes, like a start.
func (s *server) change(w http.ResponseWriter, r *http.Request, save func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	err := save(ctx)
	s.gpus.invalidate()
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	v, err := s.stack.Setup(ctx)
	answer(w, v, err)
}

func (s *server) removeHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ Weights, Forget bool }
	if !readJSON(w, r, &in) {
		return
	}
	err := s.stack.Remove(r.Context(), in.Weights, in.Forget)
	s.gpus.invalidate()
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// eraseHandler deletes what Vramless made in AWS, and then the settings, the
// projects' list, the usage and the pairings on this computer (D79). The tasks,
// their copies and the accounts stay.
func (s *server) eraseHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Hour)
	defer cancel()
	err := s.stack.Erase(ctx)
	s.gpus.invalidate()
	if err == nil {
		s.stopWatching()
		err = s.unpairAll(ctx)
	}
	if err == nil {
		err = s.prefs.forget()
	}
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if s.useProfile != nil {
		s.useProfile("")
	}
	if s.opencode != nil {
		go s.opencode.Refresh(s.life)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) openRouterHandler(w http.ResponseWriter, r *http.Request) {
	if atTheHost(w, r, "Sign in to OpenRouter") { // its page comes back to the computer that asked
		return
	}
	ctx, cancel := context.WithTimeout(s.life, 15*time.Minute) // the person is in the browser
	defer cancel()
	if err := s.stack.ConnectOpenRouter(ctx); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) scoresHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	v, err := s.stack.Scores(ctx, r.URL.Query().Has("fresh"))
	answer(w, v, err)
}

func (s *server) usageHandler(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 90 {
		writeError(w, http.StatusBadRequest, errors.New("days: 1 to 90"))
		return
	}
	v, err := s.stack.Usage(r.Context(), days)
	answer(w, v, err)
}

func (s *server) answeredHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("task")
	if !ocID.MatchString(id) {
		writeError(w, http.StatusBadRequest, errors.New("task: a session's id"))
		return
	}
	v, err := s.stack.Answered(r.Context(), id)
	if v == nil {
		v = []Answered{}
	}
	answer(w, v, err)
}

// maxNotice is how many characters of a notification's line are shown.
const maxNotice = 200

// notifyHandler shows a desktop notification: {"title", "body"}. The page
// asks for one when the person is elsewhere.
func (s *server) notifyHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ Title, Body string }
	if !readJSON(w, r, &in) {
		return
	}
	short := func(t string) string {
		if c := []rune(t); len(c) > maxNotice {
			return string(c[:maxNotice]) + "…"
		}
		return t
	}
	if s.notify == nil {
		writeError(w, http.StatusNotImplemented, errors.New("no notifications on this system"))
		return
	}
	if in.Title == "" {
		writeError(w, http.StatusBadRequest, errors.New("a notification needs a title"))
		return
	}
	if err := s.notify(r.Context(), short(in.Title), short(in.Body)); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) accountHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	v, err := s.stack.Account(ctx)
	answer(w, v, err)
}

// folderHandler opens the system's folder dialog: {"folder"}, empty when the
// person cancelled, 501 where there is no dialog.
func (s *server) folderHandler(w http.ResponseWriter, r *http.Request) {
	// Without a window of this process the dialog has nothing to open over: the page
	// lists the folders itself. So it does for another computer's.
	if s.pickFolder == nil || s.windowless.Load() || s.guest != nil && s.guest.Active() != nil {
		writeError(w, http.StatusNotImplemented, errors.New("no folder dialog on this system"))
		return
	}
	folder, err := s.pickFolder(r.Context())
	answer(w, map[string]string{"folder": folder}, err)
}

// openHandler opens a web page in the browser: GitHub, the AWS console, or a
// link the person clicked in an answer. A page only: never a file or a program.
func (s *server) openHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ URL string }
	if !readJSON(w, r, &in) {
		return
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" {
		writeError(w, http.StatusBadRequest, errors.New("only web pages open from here"))
		return
	}
	if s.openURL == nil {
		writeError(w, http.StatusNotImplemented, errors.New("no browser on this system"))
		return
	}
	if err := s.openURL(u.String()); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
