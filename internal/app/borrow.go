package app

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// ---- the model of a paired computer (D84): it answers the tasks of this one,
// whose projects, agents and terminal stay here. opencode calls this server, which
// passes the call on over internal/remote's line, and the other computer's Vramless
// gives it to the model server that runs there.

const (
	computerKeyVar = "VRAMLESS_COMPUTER_KEY" // what opencode shows this server
	modelPath      = "/api/model/v1"         // opencode's address of a model on another computer
	completions    = "/chat/completions"
	sharedServers  = "/api/app/models"      // on the host: its model servers
	sharedChat     = "/api/app/models/chat" // on the host: one request to ?url
	lookThere      = 4 * time.Second        // for another computer to say what runs there
)

// door is where opencode reaches a model on another computer.
type door struct{ url, key string }

// modelHandler takes opencode's request for the model of another computer. The
// preferences say which one, never the request.
func (s *server) modelHandler(w http.ResponseWriter, r *http.Request) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || s.modelKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(s.modelKey)) != 1 {
		sayToAgent(w, http.StatusUnauthorized, "not signed in")
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != modelPath+completions {
		sayToAgent(w, http.StatusNotFound, "Vramless passes on "+completions+" only")
		return
	}
	p, err := s.prefs.load()
	if err != nil || p.Local == nil || p.Local.Computer == "" || s.guest == nil {
		sayToAgent(w, http.StatusConflict, "no model of another computer is chosen in Vramless")
		return
	}
	name := p.Local.ComputerName
	query := url.Values{"url": {p.Local.URL}}
	s.passModel(s.guest.Borrow(p.Local.Computer), &url.URL{Scheme: "https", Host: "vramless", Path: sharedChat, RawQuery: query.Encode()}, func(err error) string {
		if errors.Is(err, remote.ErrNotPaired) {
			return name + " isn't paired with this computer any more"
		}
		return name + " doesn't answer. It has to be on, with Vramless letting this computer in"
	}, func(resp *http.Response) string {
		switch resp.StatusCode {
		case http.StatusNotFound:
			if resp.Header.Get("Content-Type") != "application/json" { // not the model server's own
				return "Vramless on " + name + " is older than this one: update it there"
			}
		case http.StatusForbidden:
			return name + " doesn't let this computer in any more"
		}
		return ""
	}).ServeHTTP(w, r)
}

// sharedHandler answers a paired computer that wants this one's models: which run
// here, and a request to one of them.
func (s *server) sharedHandler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == sharedServers && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, s.ownServers(r.Context()))
	case r.URL.Path == sharedChat && r.Method == http.MethodPost:
		at := r.URL.Query().Get("url")
		if !s.isOwnServer(at) {
			sayToAgent(w, http.StatusConflict, "that isn't a model server of "+remote.ThisName())
			return
		}
		to, err := url.Parse(at + completions)
		if err != nil {
			sayToAgent(w, http.StatusBadRequest, "that isn't an address")
			return
		}
		s.passModel(http.DefaultTransport, to, func(error) string {
			return "The model server on " + remote.ThisName() + " doesn't answer. Start it there"
		}, nil).ServeHTTP(w, r)
	default:
		methodNotAllowed(w)
	}
}

// ownServers are the model servers this computer uses or runs itself, never one
// that it borrows: two computers would else ask each other forever.
func (s *server) ownServers(ctx context.Context) []Local {
	found := localServers(ctx)
	p, err := s.prefs.load()
	if err != nil || p.Local == nil || p.Local.Computer != "" {
		return found
	}
	if i := slices.IndexFunc(found, func(l Local) bool { return l.URL == p.Local.URL }); i >= 0 {
		found[i].Models = keepSaid(found[i].Models, p.Local.Models)
		return found
	}
	if models, err := localModels(ctx, p.Local.URL, 2*time.Second); err == nil { // one in its network
		found = append(found, Local{URL: p.Local.URL, Models: keepSaid(models, p.Local.Models)})
	}
	return found
}

func (s *server) isOwnServer(address string) bool {
	clean, err := localURL(address)
	if err != nil || clean != address {
		return false
	}
	if u, err := url.Parse(address); err == nil && isHere(u.Hostname()) {
		return true
	}
	p, err := s.prefs.load()
	return err == nil && p.Local != nil && p.Local.Computer == "" && p.Local.URL == address
}

func isHere(host string) bool {
	return slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, host)
}

// passModel sends a request on to a model server. away says for the person that
// nothing answers, and refused what an answer means that isn't the model's.
func (s *server) passModel(over http.RoundTripper, to *url.URL, away func(error) string, refused func(*http.Response) string) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport:     over,
		FlushInterval: -1, // the words come as they are written
		ErrorLog:      slog.NewLogLogger(s.log.Handler(), slog.LevelDebug),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL, r.Out.Host = to, to.Host
			kept := http.Header{"User-Agent": {"vramless"}} // no key, cookie or address goes along
			for _, name := range []string{"Content-Type", "Accept"} {
				if v := r.In.Header.Get(name); v != "" {
					kept.Set(name, v)
				}
			}
			r.Out.Header = kept
		},
		ModifyResponse: func(resp *http.Response) error {
			if refused != nil {
				if why := refused(resp); why != "" {
					return saidError(why)
				}
			}
			kept := http.Header{}
			for _, name := range []string{"Content-Type", "Retry-After"} {
				if v := resp.Header.Get(name); v != "" {
					kept.Set(name, v)
				}
			}
			resp.Header = kept
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return // the person stopped the task
			}
			if why := saidError(""); errors.As(err, &why) {
				sayToAgent(w, http.StatusConflict, string(why))
				return
			}
			s.log.Debug("the model of another computer", slog.String("error", err.Error()))
			sayToAgent(w, http.StatusBadGateway, away(err))
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { remote.PassOn(proxy, w, r) })
}

// saidError is a refusal in words for the person.
type saidError string

func (e saidError) Error() string { return string(e) }

// sayToAgent is an error as the OpenAI API words it: opencode shows its message.
func sayToAgent(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"message": message, "type": "vramless"}})
}

// serversOn asks a paired computer which model servers it has.
func (s *server) serversOn(ctx context.Context, c remote.Computer) ([]Local, error) {
	ctx, cancel := context.WithTimeout(ctx, lookThere)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://vramless"+sharedServers, nil)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	resp, err := s.guest.Borrow(c.ID()).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("ask %s for its models: %w", c.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { // an older Vramless, or one that doesn't know this computer
		return nil, fmt.Errorf("ask %s for its models: %s", c.Name, resp.Status)
	}
	var found []Local
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&found); err != nil {
		return nil, fmt.Errorf("ask %s for its models: %w", c.Name, err)
	}
	out := []Local{}
	for _, l := range found {
		if l.Computer == "" && l.check() == nil {
			l.Computer, l.ComputerName = c.ID(), c.Name
			out = append(out, l)
		}
	}
	return out, nil
}

// allServers are the model servers of this computer, then those of the ones it is
// paired with. One that is off adds nothing.
func (s *server) allServers(ctx context.Context) []Local {
	var paired []remote.Computer
	if s.guest != nil {
		paired = s.guest.Paireds()
	}
	theirs := make([][]Local, len(paired))
	var wg sync.WaitGroup
	for i, c := range paired {
		wg.Go(func() {
			var err error
			if theirs[i], err = s.serversOn(ctx, c); err != nil {
				s.log.Debug("the models of another computer", slog.String("error", err.Error()))
			}
		})
	}
	out := localServers(ctx)
	wg.Wait()
	return slices.Concat(append([][]Local{out}, theirs...)...)
}

// borrowedNow is the chosen server of another computer as it is now: at the same
// address, or at another one with the same model.
func (s *server) borrowedNow(ctx context.Context, was Local) (Local, bool) {
	if s.guest == nil {
		return was, false
	}
	c, ok := s.guest.Paired(was.Computer)
	if !ok {
		return was, false
	}
	found, err := s.serversOn(ctx, c)
	if err != nil {
		return was, false
	}
	at := slices.IndexFunc(found, func(l Local) bool { return l.URL == was.URL })
	if at < 0 {
		at = slices.IndexFunc(found, func(l Local) bool { return sharesModel(l, was) })
	}
	if at < 0 {
		return was, false
	}
	now := found[at]
	now.Models = keepSaid(now.Models, was.Models)
	return now, true
}

// giveUpModel ends the use of a computer's model once the two aren't paired.
func (s *server) giveUpModel(id string) {
	changed := false
	_, err := s.prefs.change(func(p *Prefs) bool {
		if p.Local == nil || p.Local.Computer != id {
			return false
		}
		p.Local, changed = nil, true
		for _, m := range []**ModelRef{&p.Model, &p.Plan, &p.Helper} {
			if *m != nil && (*m).ProviderID == localProvider {
				*m = nil
			}
		}
		return true
	})
	if err != nil {
		s.log.Warn("the other computer's model is still chosen", slog.String("error", err.Error()))
	}
	if changed && s.opencode != nil {
		go s.opencode.Refresh(s.life)
	}
}
