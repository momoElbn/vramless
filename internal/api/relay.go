package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/momoElbn/vramless/internal/backend"
)

// relay sends the backend's answer to the client as it arrives, starting
// with its first part, which the router has already read. Each event of an
// event stream is written and flushed on its own, unchanged.
//
// The status line waits for the first part of the answer, so an answer
// that fails before it gets a proper error status; committed means the
// status line already went out with a keepalive comment. After that, a
// broken event stream ends with an error event and no [DONE], and a broken
// non-streamed answer is cut off, so that the client never takes part of
// an answer for the whole of it.
//
// c collects what passes by: the first token's time and the token counts.
// How the request ended, when the status line doesn't say, goes in
// c.status.
func relay(w http.ResponseWriter, r *http.Request, part []byte, st backend.Stream, committed bool, c *call) {
	sse := backend.IsEventStream(st.ContentType())
	if !committed {
		h := w.Header()
		h.Set("Content-Type", st.ContentType())
		if st.ContentType() == "" {
			h.Set("Content-Type", "application/json")
		}
		if sse {
			h.Set("Cache-Control", "no-cache")
		}
		w.WriteHeader(http.StatusOK)
	}

	rc := http.NewResponseController(w)
	for {
		c.observe(part, sse)
		if _, err := w.Write(part); err != nil {
			c.status = statusClientGone
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if err := rc.Flush(); err != nil {
			c.status = statusClientGone
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if sse && backend.IsDone(part) {
			return
		}

		var err error
		part, err = st.Next()
		if err == nil {
			continue
		}
		if r.Context().Err() != nil {
			c.status = statusClientGone
			annotate(w, slog.String("outcome", "client went away"))
			return
		}
		if errors.Is(err, io.EOF) {
			if !sse {
				c.finishBody()
				return
			}
			err = errors.New("the stream ended before [DONE]")
		}
		c.status = http.StatusBadGateway
		annotate(w, logError(err))
		if !sse {
			panic(http.ErrAbortHandler) // cuts the connection: no final chunk
		}
		_, _ = w.Write(streamErrorEvent(http.StatusBadGateway, codeStreamBroken, "the backend's answer broke: "+err.Error())) // best effort
		_ = rc.Flush()
		return
	}
}
