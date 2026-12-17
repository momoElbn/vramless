package openrouter

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultConnectTimeout is how long Connect waits for the person to
// authorize: OpenRouter's codes expire after 10 minutes.
const DefaultConnectTimeout = 10 * time.Minute

// ConnectOptions say how to connect an account.
type ConnectOptions struct {
	// Label names the key in OpenRouter, such as vramless-dev.
	Label string
	// Limit prefills the key's spending cap, in USD; 0 leaves it out. The
	// person can change it on the authorize screen.
	Limit float64
	// Open opens the authorize URL in a browser. Nil means there is none:
	// the person opens the URL elsewhere and pastes the code it shows.
	Open func(url string) error
	// Show is called with the authorize URL before the wait starts, so that
	// it can be printed in case the browser doesn't open. May be nil.
	Show func(url string)
	// PasteCode asks for the code OpenRouter shows when there is no
	// callback (Open nil, or a browser that failed to open). Required then.
	PasteCode func(ctx context.Context) (string, error)
	// Listen opens the callback's listener; nil means net.Listen.
	Listen func(network, addr string) (net.Listener, error)
	// Timeout bounds the wait; zero means DefaultConnectTimeout.
	Timeout time.Duration
}

// ErrNoCode is returned when the wait for the authorization ends without a
// code.
var ErrNoCode = errors.New("OpenRouter's authorization didn't come back")

// Connect has the person authorize Vramless in OpenRouter and returns the
// new key (PLAN.md, Phase 10A). With a browser it serves one callback on
// 127.0.0.1 (and ::1) and checks state; without one the person pastes the
// code. Either way the code is exchanged with the PKCE verifier, so a code
// that leaked is useless to anyone else.
func (c Client) Connect(ctx context.Context, o ConnectOptions) (string, error) {
	if o.Timeout <= 0 {
		o.Timeout = DefaultConnectTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	verifier, err := randomString(32)
	if err != nil {
		return "", err
	}
	state, err := randomString(16)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	var code string
	if o.Open != nil {
		code, err = c.callback(ctx, o, challenge, state)
		if errors.Is(err, errBrowser) && o.PasteCode != nil {
			code, err = c.paste(ctx, o, challenge)
		}
	} else {
		code, err = c.paste(ctx, o, challenge)
	}
	if err != nil {
		return "", err
	}
	return c.exchange(ctx, code, verifier)
}

// AuthURL is OpenRouter's authorize page for these values; callback ""
// makes OpenRouter show the code instead of sending it back.
func (c Client) AuthURL(callback, challenge, state, label string, limit float64) string {
	q := url.Values{}
	if callback != "" {
		q.Set("callback_url", callback)
	}
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if state != "" {
		q.Set("state", state)
	}
	if label != "" {
		q.Set("key_label", label)
	}
	if limit > 0 {
		q.Set("limit", strconv.FormatFloat(limit, 'f', -1, 64))
	}
	return c.site() + "/auth?" + q.Encode()
}

var errBrowser = errors.New("the browser didn't open")

func (c Client) callback(ctx context.Context, o ConnectOptions, challenge, state string) (string, error) {
	listen := o.Listen
	if listen == nil {
		listen = net.Listen
	}
	ln, err := listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen for OpenRouter's callback: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	lns := []net.Listener{ln}
	// A browser may resolve localhost to ::1.
	if ln6, err := listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port))); err == nil {
		lns = append(lns, ln6)
	}
	got := make(chan string, 1)
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := q.Get("code")
		// PKCE binds the code to this run's verifier. state, when
		// OpenRouter sends it back, must be this run's too.
		if s := q.Get("state"); code == "" || (s != "" && subtle.ConstantTimeCompare([]byte(s), []byte(state)) != 1) {
			http.Error(w, "This isn't the authorization Vramless is waiting for. Run `vramless init` again.", http.StatusBadRequest)
			return
		}
		once.Do(func() { got <- code })
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(connectedPage)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	for _, l := range lns {
		go func() { _ = srv.Serve(l) }()
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx) // lets the page reach the browser
	}()

	auth := c.AuthURL(fmt.Sprintf("http://localhost:%d/callback", port), challenge, state, o.Label, o.Limit)
	if o.Show != nil {
		o.Show(auth)
	}
	if err := o.Open(auth); err != nil {
		return "", fmt.Errorf("%w: %w", errBrowser, err)
	}
	select {
	case code := <-got:
		return code, nil
	case <-ctx.Done():
		return "", fmt.Errorf("%w: %w", ErrNoCode, ctx.Err())
	}
}

func (c Client) paste(ctx context.Context, o ConnectOptions, challenge string) (string, error) {
	if o.PasteCode == nil {
		return "", errors.New("connect OpenRouter: no browser, and no way to paste the code")
	}
	if o.Show != nil {
		o.Show(c.AuthURL("", challenge, "", o.Label, o.Limit))
	}
	code, err := o.PasteCode(ctx)
	if err != nil {
		return "", err
	}
	if code = strings.TrimSpace(code); code == "" {
		return "", ErrNoCode
	}
	return code, nil
}

// exchange trades the code and verifier for the key.
func (c Client) exchange(ctx context.Context, code, verifier string) (string, error) {
	body, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.site()+"/api/v1/auth/keys", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("openrouter: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Key string `json:"key"`
	}
	if err := c.do(req, &out); err != nil {
		return "", fmt.Errorf("exchange OpenRouter's code for a key: %w", err)
	}
	if out.Key == "" {
		return "", errors.New("OpenRouter's answer had no key")
	}
	return out.Key, nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// connectedPage is what the browser shows once the key is on its way. It is
// in Vramless's look (site/): pale blue, a white card, the blue accent.
var connectedPage = []byte(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Vramless · OpenRouter connected</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;font-family:-apple-system,BlinkMacSystemFont,"SF Pro Display","Inter","Segoe UI",sans-serif;
background:radial-gradient(1200px 700px at 50% 35%,#ffffff 0%,#eef2f8 55%,#e6ecf6 100%);color:#111}
.card{background:#fff;border-radius:24px;padding:40px 48px;box-shadow:0 30px 60px -20px rgba(20,40,90,.18),0 2px 6px rgba(20,40,90,.06);text-align:center;max-width:420px}
h1{font-size:30px;letter-spacing:-.02em;margin:0 0 10px}h1 span{color:#1F6FEB}
p{color:#5b6472;margin:0;font-size:16px;line-height:1.5}
</style></head><body><div class="card"><h1>OpenRouter <span>connected.</span></h1>
<p>Vramless got its key and stores it in your AWS account.<br>You can close this tab and go back to the terminal.</p></div></body></html>`)
