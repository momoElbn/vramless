package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOwnCommand(t *testing.T) {
	ends := make(chan struct{})
	asked := make(chan string, 4)
	oc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		user, password, _ := r.BasicAuth()
		asked <- r.Method + " " + r.URL.Path + " " + string(body) + " " + user + ":" + password
		switch {
		case strings.Contains(r.URL.Path, "ses_gone"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(string(body), "sso login"):
			select { // opencode answers when the command has ended
			case <-ends:
			case <-r.Context().Done():
				asked <- "cut off"
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer oc.Close()
	defer close(ends)
	s := testServer(t, serverConfig{OcURL: oc.URL, OcPassword: "ocpass"})
	send := func(id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+testHostPort+"/api/oc/session/"+id+"/shell", strings.NewReader(body))
		r.Host = testHostPort
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", cookieFor("8080"))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}

	if w := send("ses_1", `{"command":"git status"}`); w.Code != http.StatusNoContent {
		t.Errorf("a command answered %d %s", w.Code, w.Body)
	}
	if got, want := <-asked, `POST /api/session/ses_1/shell {"command":"git status"} opencode:ocpass`; got != want {
		t.Errorf("opencode got %q, want %q", got, want)
	}

	// One that waits for a sign-in doesn't keep the window waiting, and isn't cut off.
	began := time.Now()
	if w := send("ses_1", `{"command":"aws sso login"}`); w.Code != http.StatusNoContent {
		t.Errorf("a long command answered %d %s", w.Code, w.Body)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("the window waited %s", took)
	}
	<-asked
	select {
	case got := <-asked:
		t.Errorf("opencode heard %q", got)
	case <-time.After(50 * time.Millisecond):
	}

	if w := send("ses_gone", `{"command":"ls"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "404") {
		t.Errorf("a task that isn't there answered %d %s", w.Code, w.Body)
	}
	<-asked
	if w := send("ses_1", `{"command":"  "}`); w.Code != http.StatusBadRequest {
		t.Errorf("no command answered %d", w.Code)
	}
	if len(asked) > 0 {
		t.Errorf("opencode was asked to run nothing: %q", <-asked)
	}
}

func TestAgentsKnowOfOwnCommands(t *testing.T) {
	dir := t.TempDir()
	if err := writeShowing(dir); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(showingFile(dir))
	if err != nil || !strings.Contains(string(text), "`! aws sso login`") {
		t.Errorf("the text for agents: %v\n%s", err, text)
	}
	if strings.Contains(showing(dir), "sso login") {
		t.Error("Antigravity's agents are told of something their tasks don't have")
	}
}
