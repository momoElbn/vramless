package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/momoElbn/vramless/internal/backend"
)

// relay sends the backend's answer to the client as it arrives. Each event
// of an event stream is written and flushed on its own, unchanged.
//
// The status line waits for the first part of the answer, so an answer
// that fails before it gets a proper error status. After that, a broken
// event stream ends with an error event and no [DONE], and a broken
// non-streamed answer is cut off, so that the client never takes part of
// an answer for the whole of it.
func relay(w http.ResponseWriter, r *http.Request, st backend.Stream) {
	part, err := st.Next()
	if err != nil {
		if r.Context().Err() != nil {
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if errors.Is(err, io.EOF) {
			err = errors.New("empty answer")
		}
		annotate(w, logError(err))
		writeError(w, http.StatusBadGateway, codeBackend, "the backend failed before answering: "+err.Error())
		return
	}

	sse := backend.IsEventStream(st.ContentType())
	h := w.Header()
	h.Set("Content-Type", st.ContentType())
	if st.ContentType() == "" {
		h.Set("Content-Type", "application/json")
	}
	if sse {
		h.Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	for {
		if _, err := w.Write(part); err != nil {
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if err := rc.Flush(); err != nil {
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if sse && backend.IsDone(part) {
			return
		}

		part, err = st.Next()
		if err == nil {
			continue
		}
		if r.Context().Err() != nil {
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if errors.Is(err, io.EOF) {
			if !sse {
				return
			}
			err = errors.New("the stream ended before [DONE]")
		}
		annotate(w, logError(err))
		if !sse {
			panic(http.ErrAbortHandler) // cuts the connection: no final chunk
		}
		_, _ = w.Write(streamErrorEvent("the backend's answer broke: " + err.Error())) // best effort
		_ = rc.Flush()
		return
	}
}
