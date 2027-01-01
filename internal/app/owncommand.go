package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// ---- the person's own commands (D98). "! " and a command in the message box runs
// it in the task's folder. opencode keeps what it said for the agent.

// commandWithin is how long the window waits to hear that a command can't run.
const commandWithin = time.Second

// isOwnCommand reports whether the call runs one.
func isOwnCommand(r *http.Request, path string) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(path, "session/") && strings.HasSuffix(path, "/shell")
}

// ownCommand answers POST /api/oc/session/{id}/shell {"command"} with 204 once it
// runs. opencode's own call ends with the command, which can wait for a sign-in
// longer than macOS waits for an answer. What it says comes as events.
func (s *server) ownCommand(w http.ResponseWriter, r *http.Request, path string) {
	var in struct{ Command string }
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Command) == "" {
		writeError(w, http.StatusBadRequest, errors.New("there is no command"))
		return
	}
	ctx, done := context.WithoutCancel(r.Context()), make(chan error, 1) // it goes on without the window
	go func() { done <- s.tellOpencode(ctx, path, map[string]string{"command": in.Command}) }()
	select {
	case err := <-done:
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	case <-time.After(commandWithin):
	}
	w.WriteHeader(http.StatusNoContent)
}
