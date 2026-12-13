package backend

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
)

// ContentTypeEventStream is the media type of a streamed answer.
const ContentTypeEventStream = "text/event-stream"

// IsEventStream reports whether contentType is text/event-stream, with or
// without parameters.
func IsEventStream(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == ContentTypeEventStream
}

// MaxEventBytes bounds one server-sent event. OpenAI-compatible servers
// send one small event per token, so a larger one means a broken stream.
const MaxEventBytes = 16 << 20

// ErrEventTooLarge is returned for an event longer than MaxEventBytes.
var ErrEventTooLarge = errors.New("server-sent event too large")

// EventReader splits a text/event-stream body into events without changing
// a byte: the events it returns, concatenated, are the body.
type EventReader struct {
	r       *bufio.Reader
	afterCR bool // the last byte read was a CR, which may be half of a CRLF
}

// NewEventReader returns an EventReader that reads from r.
func NewEventReader(r io.Reader) *EventReader {
	return &EventReader{r: bufio.NewReader(r)}
}

// Next returns the next event, including the empty line that ends it. A
// line ends with CRLF, LF or CR, as in the SSE specification. Next returns
// as soon as an event is complete, without waiting for more input. At the
// end of the body it returns any bytes left over as a last event, then
// io.EOF.
func (er *EventReader) Next() ([]byte, error) {
	var ev []byte
	lineEmpty := true // nothing but the line ending on the current line
	for {
		b, err := er.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) && len(ev) > 0 {
				return ev, nil // io.EOF on the next call
			}
			return nil, err
		}
		if len(ev) == MaxEventBytes {
			return nil, fmt.Errorf("%w: over %d bytes", ErrEventTooLarge, MaxEventBytes)
		}
		ev = append(ev, b)
		switch b {
		case '\n':
			if er.afterCR {
				// The LF of a CRLF: the CR already ended the line.
				er.afterCR = false
				continue
			}
			if lineEmpty {
				return ev, nil
			}
			lineEmpty = true
		case '\r':
			er.afterCR = true
			if lineEmpty {
				// The event ends here. Keep the LF of a CRLF with it if it
				// has already arrived; never wait for it, because a CR
				// alone is also a line ending.
				if er.r.Buffered() > 0 {
					if next, _ := er.r.Peek(1); next[0] == '\n' {
						_, _ = er.r.ReadByte() // buffered: can't fail
						ev = append(ev, '\n')
						er.afterCR = false
					}
				}
				return ev, nil
			}
			lineEmpty = true
		default:
			er.afterCR = false
			lineEmpty = false
		}
	}
}

// EventData returns the value of an event's data field: the values of its
// "data:" lines joined with LF, as an SSE client sees them. ok is false when
// the event has no data line, such as a comment.
func EventData(ev []byte) (data []byte, ok bool) {
	for len(ev) > 0 {
		var line []byte
		line, ev = cutLine(ev)
		value, isData := bytes.CutPrefix(line, []byte("data"))
		if !isData {
			continue
		}
		switch {
		case len(value) == 0:
		case value[0] == ':':
			value = bytes.TrimPrefix(value[1:], []byte(" "))
		default:
			continue // a field such as "dataset:"
		}
		if ok {
			data = append(data, '\n')
		}
		data = append(data, value...)
		ok = true
	}
	return data, ok
}

// IsDone reports whether ev is the "data: [DONE]" event that ends an
// OpenAI-compatible stream.
func IsDone(ev []byte) bool {
	data, ok := EventData(ev)
	return ok && string(data) == "[DONE]"
}

// cutLine returns the first line of b without its line ending, and the rest.
func cutLine(b []byte) (line, rest []byte) {
	i := bytes.IndexAny(b, "\r\n")
	if i < 0 {
		return b, nil
	}
	line, rest = b[:i], b[i+1:]
	if b[i] == '\r' && len(rest) > 0 && rest[0] == '\n' {
		rest = rest[1:]
	}
	return line, rest
}
