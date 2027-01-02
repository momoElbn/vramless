package app

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/momoElbn/vramless/internal/remote"
)

// ocPromptBodyLimit is how large a request body the proxy lets through: a
// prompt can carry a lot of context.
const ocPromptBodyLimit = 20 << 20 // 20 MiB

// ocID matches one {id} of the allow list: an opencode session or
// permission id.
var ocID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// The paths the interface uses. Anything else gets 404: the app proxies
// opencode's API, and opencode's API is more than the interface needs.
type ocRoute []string

var (
	ocGet = []ocRoute{
		{"project"},
		{"model"},
		{"model", "default"},
		{"event"},
		{"permission", "request"},
		{"form"}, // the questions that wait
		{"session"},
		{"session", "active"},
		{"session", "{id}"},
		{"session", "{id}", "message"},
		{"session", "{id}", "inbox"}, // the messages the agent hasn't read yet
		{"vcs"},
		{"vcs", "status"},
		{"location"},
		{"skill"},                   // what / offers
		{"agent"},                   // whether the helper is there
		{"fs", "find"},              // the files that @ offers
		{"pty", "{id}", "connect"},  // a WebSocket: the terminal
		{"shell", "{id}", "output"}, // what the person's own command says, while it runs
	}
	ocPost = []ocRoute{
		{"session"},
		{"session", "{id}", "prompt"},
		{"session", "{id}", "synthetic"}, // a note to the agent
		{"session", "{id}", "shell"},     // the person's own command: "! " and the command
		{"session", "{id}", "interrupt"},
		{"session", "{id}", "compact"},
		{"session", "{id}", "revert", "stage"}, // undo, to a message
		{"session", "{id}", "agent"},
		{"session", "{id}", "model"},
		{"session", "{id}", "permission", "{id}", "reply"},
		{"session", "{id}", "form", "{id}", "reply"},
		{"session", "{id}", "generate"}, // a suggested next message: the conversation stays as it is
		{"pty"},
	}
	ocPut    = []ocRoute{{"pty", "{id}"}}                                           // the terminal's size
	ocPatch  = []ocRoute{{"session", "{id}"}, {"session", "{id}", "inbox", "{id}"}} // the latter: now, or after its work
	ocDelete = []ocRoute{{"session", "{id}"}, {"session", "{id}", "revert"}, {"session", "{id}", "form", "{id}"}, {"session", "{id}", "inbox", "{id}"}, {"pty", "{id}"}, {"shell", "{id}"}}
)

func ocRoutesMatch(routes []ocRoute, segments []string) bool {
	for _, route := range routes {
		if len(route) != len(segments) {
			continue
		}
		match := true
		for i, part := range route {
			if part == "{id}" {
				if !ocID.MatchString(segments[i]) {
					match = false
					break
				}
			} else if part != segments[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// ocAllowed reports whether the request's method and path are on the allow
// list. The match is on the cleaned, decoded path; a path with "..", "//", a
// backslash or an encoded slash is refused before anything else, so no
// encoded sequence can slip a segment past the list.
func ocAllowed(r *http.Request) (string, bool) {
	// The encoded path: an encoded slash or backslash would decode into one
	// after the check below, so it is refused here.
	encoded := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(encoded, "%2f") || strings.Contains(encoded, "%5c") {
		return "", false
	}
	path := r.URL.Path
	if strings.Contains(path, "..") || strings.Contains(path, "//") || strings.Contains(path, `\`) {
		return "", false
	}
	const prefix = "/api/oc/"
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(path, prefix)
	if rest == "" {
		return "", false
	}
	segments := strings.Split(rest, "/")

	var routes []ocRoute
	switch r.Method {
	case http.MethodGet:
		routes = ocGet
	case http.MethodPost:
		routes = ocPost
	case http.MethodPut:
		routes = ocPut
	case http.MethodPatch:
		routes = ocPatch
	case http.MethodDelete:
		routes = ocDelete
	default:
		return "", false
	}
	if !ocRoutesMatch(routes, segments) {
		return "", false
	}
	return rest, true
}

// ocProxy forwards /api/oc/<path> to opencode's /api/<path>, with
// opencode's password added and the window's cookie removed.
type ocProxy struct {
	rp     *httputil.ReverseProxy
	target atomic.Pointer[ocTarget]
}

// ocTarget is the opencode the proxy talks to; another one takes its place
// when opencode restarts with a new environment.
type ocTarget struct {
	base     *url.URL
	password string
}

func (p *ocProxy) use(target, password string) {
	base, err := url.Parse(target)
	if err != nil {
		// target comes from opencode's own URL line, already checked.
		base = &url.URL{Scheme: "http", Host: target}
	}
	p.target.Store(&ocTarget{base: base, password: password})
}

func newOcProxy(target, password string, log *slog.Logger) *ocProxy {
	p := &ocProxy{}
	p.use(target, password)
	p.rp = &httputil.ReverseProxy{
		// The event stream must not wait for a buffer: flush every
		// write as it comes.
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if log != nil {
				log.Debug("opencode didn't answer", slog.String("error", err.Error()))
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "opencode doesn't answer"})
		},
		Rewrite: func(pr *httputil.ProxyRequest) {
			r := pr.In
			// The allow list already checked the path; set the
			// outbound URL directly, for SetURL would join the
			// inbound path onto the target's.
			to := p.target.Load()
			rest := strings.TrimPrefix(r.URL.Path, "/api/oc/")
			pr.Out.URL.Scheme = to.base.Scheme
			pr.Out.URL.Host = to.base.Host
			pr.Out.URL.Path = "/api/" + rest
			pr.Out.URL.RawQuery = r.URL.RawQuery // the query is passed on
			pr.Out.Host = to.base.Host
			// opencode's password goes in; the window's cookie and
			// the browser's own headers do not.
			pr.Out.SetBasicAuth("opencode", to.password)
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Origin")
			pr.Out.Header.Del("Referer")
			if addsAgy(pr.Out) { // it is read here: the transport then unpacks it
				pr.Out.Header.Del("Accept-Encoding")
			}
		},
	}
	return p
}

func (p *ocProxy) serve(w http.ResponseWriter, r *http.Request) {
	remote.PassOn(p.rp, w, r)
}
