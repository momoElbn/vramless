package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/router"
)

// retryAfter is the Retry-After sent with a 503 when the backend gave none.
const retryAfter = "5"

// Error codes the gateway sets in the "code" field of its own errors.
const (
	codeInvalidRequest = "invalid_request"
	codeNotFound       = "not_found"
	codeMethod         = "method_not_allowed"
	codeTooLarge       = "request_too_large"
	codeBackend        = "backend_error"
	codeBackendAuth    = "backend_auth"
	codeNotImplemented = "not_implemented"
	codeStreamBroken   = "stream_broken"
	codeInvalidKey     = "invalid_api_key"
	codeModelNotFound  = "model_not_found"
	codeGPUUnavailable = "gpu_unavailable"
)

// apiError is the OpenAI error object.
type apiError struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    *string `json:"code"`
}

type errorBody struct {
	Error apiError `json:"error"`
}

// errorType returns the OpenAI error type for an HTTP status.
func errorType(status int) string {
	switch {
	case status == http.StatusUnauthorized:
		return "authentication_error"
	case status == http.StatusForbidden:
		return "permission_error"
	case status == http.StatusNotFound:
		return "not_found_error"
	case status == http.StatusTooManyRequests:
		return "rate_limit_error"
	case status >= 500:
		return "server_error"
	default:
		return "invalid_request_error"
	}
}

func errorJSON(status int, code, msg string) []byte {
	b, err := json.Marshal(errorBody{Error: apiError{Message: msg, Type: errorType(status), Code: &code}})
	if err != nil {
		panic(fmt.Sprintf("api: marshal error: %v", err)) // only strings are marshalled
	}
	return b
}

// writeError sends an OpenAI error JSON. A 503 always carries Retry-After.
func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeErrorBody(w, status, "", append(errorJSON(status, code, msg), '\n'))
}

// writeErrorBody sends an error status with body, which is already an
// OpenAI error JSON. A 503 always carries Retry-After.
func writeErrorBody(w http.ResponseWriter, status int, retry string, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	if status == http.StatusServiceUnavailable || retry != "" {
		if retry == "" {
			retry = retryAfter
		}
		h.Set("Retry-After", retry)
	}
	w.WriteHeader(status)
	// The body may come from the backend. It is served as JSON with
	// nosniff, so a browser never renders it as a page.
	_, _ = w.Write(body) //nolint:gosec // G705: see above; the client may have gone, nothing else to do
}

// writeRouterError answers a request the router couldn't open an answer
// for.
func writeRouterError(w http.ResponseWriter, err error) {
	var unavailable *router.UnavailableError
	if errors.As(err, &unavailable) {
		secs := int((unavailable.RetryAfter + time.Second - 1) / time.Second)
		writeErrorBody(w, http.StatusServiceUnavailable, strconv.Itoa(max(secs, 1)),
			append(errorJSON(http.StatusServiceUnavailable, codeGPUUnavailable, err.Error()), '\n'))
		return
	}
	var refused *router.RefusedError
	if errors.As(err, &refused) {
		// The provider's status and Retry-After, with the cause in the
		// message: opencode shows the message.
		retry := ""
		if n, perr := strconv.Atoi(refused.HTTP.RetryAfter); perr == nil && n >= 0 {
			retry = refused.HTTP.RetryAfter
		}
		status := refused.HTTP.StatusCode
		writeErrorBody(w, status, retry, append(errorJSON(status, refused.Cause, refused.Msg), '\n'))
		return
	}
	switch status, code := routerErrorStatus(err); code {
	case codeModelNotFound, codeBackend:
		writeError(w, status, code, err.Error())
	default:
		writeBackendError(w, err)
	}
}

// routerErrorStatus returns the status and code for a router error; for a
// backend's own error it returns 502 and "" (writeBackendError maps those).
func routerErrorStatus(err error) (int, string) {
	var unavailable *router.UnavailableError
	var broken *router.BrokenError
	var refused *router.RefusedError
	switch {
	case errors.As(err, &refused):
		return refused.HTTP.StatusCode, refused.Cause
	case errors.As(err, &unavailable):
		return http.StatusServiceUnavailable, codeGPUUnavailable
	case errors.Is(err, router.ErrUnknownModel):
		return http.StatusNotFound, codeModelNotFound
	case errors.As(err, &broken):
		return http.StatusBadGateway, codeBackend
	default:
		return http.StatusBadGateway, ""
	}
}

// writeBackendError answers a request whose backend failed before sending
// any of the answer.
func writeBackendError(w http.ResponseWriter, err error) {
	var he *backend.HTTPError
	switch {
	case errors.As(err, &he):
		writeHTTPError(w, he)
	case errors.Is(err, backend.ErrNotImplemented):
		writeError(w, http.StatusNotImplemented, codeNotImplemented, err.Error())
	default:
		writeError(w, http.StatusBadGateway, codeBackend, "the backend failed: "+err.Error())
	}
}

// writeHTTPError passes the backend's error status on. Its body is passed
// on unchanged when it is already an OpenAI error JSON, and wrapped in one
// otherwise.
func writeHTTPError(w http.ResponseWriter, he *backend.HTTPError) {
	status := he.StatusCode
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		// The gateway's own key was refused, not the client's: don't make
		// the client think its key is wrong.
		writeError(w, http.StatusBadGateway, codeBackendAuth,
			fmt.Sprintf("the backend refused the gateway's API key (HTTP %d); check VRAMLESS_API_KEY", status))
		return
	case status < 400 || status > 599:
		writeError(w, http.StatusBadGateway, codeBackend, he.Error())
		return
	}
	retry := ""
	if n, err := strconv.Atoi(he.RetryAfter); err == nil && n >= 0 {
		retry = he.RetryAfter
	}
	if isOpenAIError(he.Body) {
		writeErrorBody(w, status, retry, he.Body)
		return
	}
	writeErrorBody(w, status, retry, append(errorJSON(status, codeBackend, he.Error()), '\n'))
}

// logError describes err for the log. A backend's error body is left out:
// it can quote the request, and prompts never go in the log.
func logError(err error) slog.Attr {
	var he *backend.HTTPError
	if errors.As(err, &he) {
		return slog.String("error", fmt.Sprintf("backend answered HTTP %d", he.StatusCode))
	}
	return slog.String("error", err.Error())
}

// isOpenAIError reports whether body is a JSON object with an "error"
// object, as OpenAI-compatible servers send.
func isOpenAIError(body []byte) bool {
	var v struct {
		Error map[string]json.RawMessage `json:"error"`
	}
	return json.Unmarshal(body, &v) == nil && v.Error != nil
}

// streamErrorEvent is the SSE event that ends a broken stream. [DONE] never
// follows it.
func streamErrorEvent(status int, code, msg string) []byte {
	if code == "" {
		code = codeBackend
	}
	ev := append([]byte("data: "), errorJSON(status, code, msg)...)
	return append(ev, "\n\n"...)
}
