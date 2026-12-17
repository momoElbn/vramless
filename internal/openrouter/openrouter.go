// Package openrouter talks to OpenRouter's account API (PLAN.md, Phase 10A):
// connecting a person's account with OAuth and PKCE, reading the key's
// spending, reading the zero-retention endpoints' prices, and naming why a
// request was refused. Requests themselves go through internal/backend/openai.
package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultSite is OpenRouter's site; the API is under /api/v1.
const DefaultSite = "https://openrouter.ai"

// BaseURL is OpenRouter's OpenAI-compatible base URL.
const BaseURL = DefaultSite + "/api/v1"

// Links the CLI shows.
const (
	CreditsURL = DefaultSite + "/settings/credits"
	PrivacyURL = DefaultSite + "/settings/privacy"
	KeysURL    = DefaultSite + "/settings/keys"
)

// maxBody bounds what is read of an answer.
const maxBody = 8 << 20

// Client reaches OpenRouter. The zero Client uses DefaultSite and
// http.DefaultClient.
type Client struct {
	// Site is OpenRouter's site, without a trailing slash; tests point it at
	// a fake.
	Site string
	HTTP *http.Client
}

func (c Client) site() string {
	if c.Site == "" {
		return DefaultSite
	}
	return strings.TrimSuffix(c.Site, "/")
}

func (c Client) http() *http.Client {
	if c.HTTP == nil {
		return &http.Client{Timeout: 30 * time.Second}
	}
	return c.HTTP
}

// get reads an API path into v; key is sent when not empty.
func (c Client) get(ctx context.Context, path, key string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.site()+"/api/v1"+path, nil)
	if err != nil {
		return fmt.Errorf("openrouter: %w", err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return c.do(req, v)
}

func (c Client) do(req *http.Request, v any) error {
	resp, err := c.http().Do(req) //nolint:gosec // G704: the URL is OpenRouter's, or a test's fake
	if err != nil {
		return fmt.Errorf("openrouter: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("openrouter: read %s: %w", req.URL.Path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return &Error{Status: resp.StatusCode, Message: errorMessage(body)}
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("openrouter: %s: %w", req.URL.Path, err)
	}
	return nil
}

// Error is an answer with an error status.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("openrouter answered HTTP %d", e.Status)
	}
	return fmt.Sprintf("openrouter answered HTTP %d: %s", e.Status, e.Message)
}

// ErrUnauthorized is a key OpenRouter doesn't accept (revoked, or wrong).
var ErrUnauthorized = errors.New("OpenRouter doesn't accept the key")

func (e *Error) Is(target error) bool {
	return target == ErrUnauthorized && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden)
}

// errorBody is OpenRouter's error JSON.
type errorBody struct {
	Error struct {
		Code     int    `json:"code"`
		Message  string `json:"message"`
		Metadata struct {
			LimitSource string `json:"limit_source"`
			Reason      string `json:"reason"`
		} `json:"metadata"`
	} `json:"error"`
}

func errorMessage(body []byte) string {
	var e errorBody
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	s := strings.Join(strings.Fields(string(body)), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// KeyInfo is what GET /api/v1/key says about a key. Amounts are USD.
type KeyInfo struct {
	Label string `json:"label"`
	// Limit is the key's spending cap; nil when it has none.
	Limit *float64 `json:"limit"`
	// LimitRemaining is what is left of the cap; nil without one.
	LimitRemaining *float64 `json:"limit_remaining"`
	// LimitReset is daily, weekly or monthly; nil when the cap never resets.
	LimitReset *string `json:"limit_reset"`
	// Usage is all the key has spent; UsageMonthly this calendar month (UTC).
	Usage        float64 `json:"usage"`
	UsageMonthly float64 `json:"usage_monthly"`
	// IsFreeTier means the account has never bought credits.
	IsFreeTier bool `json:"is_free_tier"`
}

// Key reads the key's info. It is free.
func (c Client) Key(ctx context.Context, key string) (KeyInfo, error) {
	var out struct {
		Data KeyInfo `json:"data"`
	}
	if err := c.get(ctx, "/key", key, &out); err != nil {
		return KeyInfo{}, err
	}
	return out.Data, nil
}

// Causes of a refusal: why the provider wouldn't take a request. They go in
// the usage rows' fallback_refused column.
const (
	CauseCredits     = "credits"      // the account's credits are used up (OpenRouter 402)
	CauseKeyLimit    = "key_limit"    // the key's spending cap is reached (OpenRouter 402)
	CauseBusy        = "busy"         // too many requests in flight for the balance (OpenRouter 402 with Retry-After)
	CauseNewAccount  = "new_account"  // a new account's per-model limit (OpenRouter 429)
	CauseRateLimited = "rate_limited" // any other 429: the provider throttles
	CausePayment     = "payment"      // a 402 from another provider
)

// Refusal names why a 402 or 429 answer refused a request; "" for any other
// status. body is the provider's error body.
func Refusal(status int, body []byte) string {
	var e errorBody
	_ = json.Unmarshal(body, &e) // not JSON: the status alone decides
	switch status {
	case http.StatusPaymentRequired:
		switch e.Error.Metadata.LimitSource {
		case "openrouter_key_limit":
			return CauseKeyLimit
		case "openrouter_in_flight_budget":
			return CauseBusy
		case "openrouter_credits":
			return CauseCredits
		}
		if strings.Contains(strings.ToLower(e.Error.Message), "credit") {
			return CauseCredits
		}
		return CausePayment
	case http.StatusTooManyRequests:
		if strings.HasPrefix(e.Error.Message, "Rate limit reached: new accounts") {
			return CauseNewAccount
		}
		return CauseRateLimited
	}
	return ""
}

// CauseText says what a cause means, and what fixes it.
func CauseText(cause string) (what, fix string) {
	switch cause {
	case CauseCredits:
		return "OpenRouter's credits are used up", "add credits at " + CreditsURL
	case CauseKeyLimit:
		return "the Vramless key reached its spending cap", "raise the cap at " + KeysURL + ", or run `vramless init` to connect again"
	case CauseBusy:
		return "OpenRouter held requests back: too many in flight for the balance", "it passes on its own; adding credits raises the limit"
	case CauseNewAccount:
		return "OpenRouter limits a new account for its first days", "it passes on its own a few days after the first credits"
	case CauseRateLimited:
		return "the provider throttled requests", "it passes on its own"
	case CausePayment:
		return "the provider asked for payment", "check the account's balance with the provider"
	}
	return cause, ""
}
