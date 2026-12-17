package openrouter

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSite plays OpenRouter: /auth is the authorize page (the test's
// "browser" calls it), /api/v1/auth/keys exchanges a code, /api/v1/key
// reports on a key.
type fakeSite struct {
	mu        sync.Mutex
	challenge string // the code_challenge the authorize page saw
	exchanged []map[string]string
	srv       *httptest.Server
}

const fakeCode = "code-123"

func newFakeSite(t *testing.T) *fakeSite {
	f := &fakeSite{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/keys", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.exchanged = append(f.exchanged, in)
		challenge := f.challenge
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(in["code_verifier"]))
		if in["code"] != fakeCode || in["code_challenge_method"] != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Invalid code or code_verifier"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"key":"sk-or-v1-new","user_id":"u1"}`))
	})
	mux.HandleFunc("GET /api/v1/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-or-v1-new" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":401,"message":"User not found."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"label":"vramless-dev","limit":20,"limit_remaining":17.5,"limit_reset":"monthly","usage":4.25,"usage_monthly":2.5,"is_free_tier":false}}`))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// browser opens the authorize URL as a person would after clicking
// "Authorize": it records the challenge and follows the callback with the
// code and the state it was given.
func (f *fakeSite) browser(t *testing.T, state string) func(string) error {
	return func(auth string) error {
		u, err := url.Parse(auth)
		if err != nil {
			return err
		}
		q := u.Query()
		f.mu.Lock()
		f.challenge = q.Get("code_challenge")
		f.mu.Unlock()
		if q.Get("code_challenge_method") != "S256" || q.Get("key_label") != "vramless-dev" || q.Get("limit") != "5" {
			t.Errorf("authorize URL %s: want S256, the label and the cap", auth)
		}
		cb := q.Get("callback_url")
		if !strings.HasPrefix(cb, "http://localhost:") || !strings.HasSuffix(cb, "/callback") {
			t.Errorf("callback_url %q: want http://localhost:<port>/callback", cb)
		}
		if state == "" {
			state = q.Get("state")
		}
		go func() {
			cbURL := strings.Replace(cb, "localhost", "127.0.0.1", 1) + "?" + url.Values{"code": {fakeCode}, "state": {state}}.Encode()
			resp, err := http.Get(cbURL) //nolint:gosec,noctx // the test's own callback
			if err != nil {
				return
			}
			_ = resp.Body.Close()
		}()
		return nil
	}
}

func TestConnectWithABrowser(t *testing.T) {
	f := newFakeSite(t)
	c := Client{Site: f.srv.URL}
	var shown string
	key, err := c.Connect(context.Background(), ConnectOptions{
		Label: "vramless-dev", Limit: 5, Open: f.browser(t, ""), Show: func(u string) { shown = u }, Timeout: 5 * time.Second,
	})
	if err != nil || key != "sk-or-v1-new" {
		t.Fatalf("Connect = %q, %v; want the new key", key, err)
	}
	if !strings.HasPrefix(shown, f.srv.URL+"/auth?") {
		t.Errorf("shown %q, want the authorize URL", shown)
	}
	if len(f.exchanged) != 1 || len(f.exchanged[0]["code_verifier"]) < 43 {
		t.Errorf("exchanged %v: want one exchange with a PKCE verifier", f.exchanged)
	}
}

func TestConnectRefusesAnotherState(t *testing.T) {
	f := newFakeSite(t)
	c := Client{Site: f.srv.URL}
	_, err := c.Connect(context.Background(), ConnectOptions{
		Label: "vramless-dev", Limit: 5, Open: f.browser(t, "someone-elses-state"), Timeout: 300 * time.Millisecond,
	})
	if !errors.Is(err, ErrNoCode) || len(f.exchanged) != 0 {
		t.Fatalf("Connect = %v, %d exchanges; want ErrNoCode and none", err, len(f.exchanged))
	}
}

func TestConnectByPastingTheCode(t *testing.T) {
	f := newFakeSite(t)
	c := Client{Site: f.srv.URL}
	var shown string
	key, err := c.Connect(context.Background(), ConnectOptions{
		Label: "vramless-dev",
		Show:  func(u string) { shown = u },
		PasteCode: func(context.Context) (string, error) {
			u, _ := url.Parse(shown)
			if u.Query().Get("callback_url") != "" {
				t.Errorf("a pasted code needs no callback: %s", shown)
			}
			f.mu.Lock()
			f.challenge = u.Query().Get("code_challenge")
			f.mu.Unlock()
			return "  " + fakeCode + "\n", nil
		},
	})
	if err != nil || key != "sk-or-v1-new" {
		t.Fatalf("Connect = %q, %v", key, err)
	}
}

func TestConnectFallsBackToPastingWhenTheBrowserFails(t *testing.T) {
	f := newFakeSite(t)
	c := Client{Site: f.srv.URL}
	var shown []string
	key, err := c.Connect(context.Background(), ConnectOptions{
		Open: func(string) error { return errors.New("no display") },
		Show: func(u string) { shown = append(shown, u) },
		PasteCode: func(context.Context) (string, error) {
			u, _ := url.Parse(shown[len(shown)-1])
			f.mu.Lock()
			f.challenge = u.Query().Get("code_challenge")
			f.mu.Unlock()
			return fakeCode, nil
		},
	})
	if err != nil || key != "sk-or-v1-new" || len(shown) != 2 {
		t.Fatalf("Connect = %q, %v, shown %d URL(s); want the key after showing both URLs", key, err, len(shown))
	}
}

func TestKey(t *testing.T) {
	f := newFakeSite(t)
	c := Client{Site: f.srv.URL}
	info, err := c.Key(context.Background(), "sk-or-v1-new")
	if err != nil {
		t.Fatal(err)
	}
	if info.UsageMonthly != 2.5 || info.Limit == nil || *info.Limit != 20 || *info.LimitRemaining != 17.5 || info.IsFreeTier {
		t.Errorf("info = %+v", info)
	}
	if _, err := c.Key(context.Background(), "revoked"); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("a revoked key: %v, want ErrUnauthorized", err)
	}
}

func TestRefusal(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{402, `{"error":{"code":402,"message":"Insufficient credits","metadata":{"limit_source":"openrouter_credits"}}}`, CauseCredits},
		{402, `{"error":{"code":402,"message":"Key limit exceeded","metadata":{"limit_source":"openrouter_key_limit"}}}`, CauseKeyLimit},
		{402, `{"error":{"code":402,"message":"busy","metadata":{"limit_source":"openrouter_in_flight_budget"}}}`, CauseBusy},
		{402, `{"error":{"code":402,"message":"This request requires more credits"}}`, CauseCredits},
		{402, `not json`, CausePayment},
		{429, `{"error":{"code":429,"message":"Rate limit reached: new accounts are limited to 20 requests per minute on this model"}}`, CauseNewAccount},
		{429, `{"error":{"code":429,"message":"Rate limit exceeded","metadata":{"error_type":"rate_limit_exceeded"}}}`, CauseRateLimited},
		{500, `{}`, ""},
	} {
		if got := Refusal(tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("Refusal(%d, %s) = %q, want %q", tc.status, tc.body, got, tc.want)
		}
		if tc.want != "" {
			if what, _ := CauseText(tc.want); what == tc.want {
				t.Errorf("CauseText(%s) has no text", tc.want)
			}
		}
	}
}

func TestTypicalPrices(t *testing.T) {
	data := []byte(`{"data":[
	 {"model_id":"m/k","provider_name":"A","service_tier":null,"status":0,"pricing":{"prompt":"0.000002","completion":"0.00001","input_cache_read":"0.0000002"},"supported_parameters":["tools"]},
	 {"model_id":"m/k","provider_name":"B","service_tier":null,"status":0,"pricing":{"prompt":"0.000001","completion":"0.000005"},"supported_parameters":["tools"]},
	 {"model_id":"m/k","provider_name":"C","service_tier":null,"status":0,"pricing":{"prompt":"0.000004","completion":"0.00002"},"supported_parameters":["tools"]},
	 {"model_id":"m/k","provider_name":"Fast","service_tier":"priority","status":0,"pricing":{"prompt":"0.0001","completion":"0.001"},"supported_parameters":["tools"]},
	 {"model_id":"m/k","provider_name":"NoTools","service_tier":null,"status":0,"pricing":{"prompt":"0.0000001","completion":"0.0000001"},"supported_parameters":[]},
	 {"model_id":"m/k","provider_name":"Down","service_tier":null,"status":-5,"pricing":{"prompt":"0.00009","completion":"0.0009"},"supported_parameters":["tools"]},
	 {"model_id":"m/other","provider_name":"A","service_tier":null,"status":0,"pricing":{"prompt":"0.000009","completion":"0.00009"},"supported_parameters":["tools"]}
	]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/endpoints/zdr" || r.Header.Get("Authorization") != "" {
			t.Errorf("%s with key %q: want the public zero-retention list", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	eps, err := Client{Site: srv.URL}.ZDREndpoints(context.Background())
	if err != nil || len(eps) != 7 {
		t.Fatalf("ZDREndpoints = %d, %v", len(eps), err)
	}
	p, ok := TypicalPrices(eps, "m/k")
	if !ok || p.In != 2 || p.Out != 10 || p.CacheRead != 0.2 || p.Endpoints != 3 {
		t.Errorf("TypicalPrices = %+v, %v; want the median of A, B and C: 2 / 10, cache 0.2", p, ok)
	}
	if _, ok := TypicalPrices(eps, "m/none"); ok {
		t.Error("a model without endpoints has prices")
	}
}
