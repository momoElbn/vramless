package backend

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func readEvents(t *testing.T, r io.Reader) []string {
	t.Helper()
	er := NewEventReader(r)
	var events []string
	for {
		ev, err := er.Next()
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("Next after %d events: %v", len(events), err)
		}
		events = append(events, string(ev))
	}
}

func TestEventReaderSplitsEvents(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "LF",
			body: "data: a\n\ndata: b\n\n",
			want: []string{"data: a\n\n", "data: b\n\n"},
		},
		{
			name: "CRLF",
			body: "data: a\r\n\r\ndata: b\r\n\r\n",
			want: []string{"data: a\r\n\r\n", "data: b\r\n\r\n"},
		},
		{
			name: "CR",
			body: "data: a\r\rdata: b\r\r",
			want: []string{"data: a\r\r", "data: b\r\r"},
		},
		{
			name: "mixed endings and fields",
			body: ": comment\n\nid: 7\r\nevent: x\ndata: 1\rdata: 2\n\r\n",
			want: []string{": comment\n\n", "id: 7\r\nevent: x\ndata: 1\rdata: 2\n\r\n"},
		},
		{
			name: "extra blank line",
			body: "data: a\n\n\ndata: b\n\n",
			want: []string{"data: a\n\n", "\n", "data: b\n\n"},
		},
		{
			name: "unterminated last event",
			body: "data: a\n\ndata: [DONE]\n",
			want: []string{"data: a\n\n", "data: [DONE]\n"},
		},
		{
			name: "empty body",
			body: "",
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := readEvents(t, strings.NewReader(tt.body))
			if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(tt.want) {
				t.Errorf("events = %q, want %q", got, tt.want)
			}
		})
	}
}

// Events come out whole and byte-for-byte however the body is cut into
// reads.
func TestEventReaderOneByteReads(t *testing.T) {
	body := "data: {\"a\":1}\r\n\r\n: c\n\ndata: x\rdata: y\r\rdata: [DONE]\n\n"
	got := readEvents(t, iotest.OneByteReader(strings.NewReader(body)))
	if strings.Join(got, "") != body {
		t.Errorf("concatenated events = %q, want %q", strings.Join(got, ""), body)
	}
	if len(got) < 4 {
		t.Errorf("got %d events, want at least 4: %q", len(got), got)
	}
}

// A CRLF split across reads must not hold an event back.
func TestEventReaderDoesNotWaitAfterCR(t *testing.T) {
	pr, pw := io.Pipe()
	er := NewEventReader(pr)
	go func() {
		_, _ = pw.Write([]byte("data: a\r\n\r"))
		// The final LF never comes; the reader must still return the event.
	}()
	ev, err := er.Next()
	if err != nil || string(ev) != "data: a\r\n\r" {
		t.Fatalf("Next = %q, %v; want the event without waiting for the LF", ev, err)
	}
	go func() {
		_, _ = pw.Write([]byte("\ndata: b\n\n"))
		_ = pw.Close()
	}()
	ev, err = er.Next()
	if err != nil || string(ev) != "\ndata: b\n\n" {
		t.Fatalf("second Next = %q, %v", ev, err)
	}
	if data, _ := EventData(ev); string(data) != "b" {
		t.Errorf("EventData = %q, want b", data)
	}
}

func TestEventReaderTooLarge(t *testing.T) {
	big := bytes.Repeat([]byte("x"), MaxEventBytes+1)
	_, err := NewEventReader(bytes.NewReader(big)).Next()
	if !errors.Is(err, ErrEventTooLarge) {
		t.Errorf("Next = %v, want ErrEventTooLarge", err)
	}
}

func TestEventReaderReadError(t *testing.T) {
	boom := errors.New("connection reset")
	_, err := NewEventReader(iotest.ErrReader(boom)).Next()
	if !errors.Is(err, boom) {
		t.Errorf("Next = %v, want %v", err, boom)
	}
}

func TestEventData(t *testing.T) {
	tests := []struct {
		ev     string
		want   string
		wantOK bool
	}{
		{"data: {\"a\":1}\n\n", `{"a":1}`, true},
		{"data:{\"a\":1}\n\n", `{"a":1}`, true},
		{"data:  two spaces\n\n", " two spaces", true},
		{"data: a\ndata: b\r\n\r\n", "a\nb", true},
		{"data\n\n", "", true},
		{"event: x\nid: 1\ndata: y\n\n", "y", true},
		{": comment\n\n", "", false},
		{"dataset: no\n\n", "", false},
		{"\ndata: [DONE]\n\n", "[DONE]", true},
	}
	for _, tt := range tests {
		got, ok := EventData([]byte(tt.ev))
		if string(got) != tt.want || ok != tt.wantOK {
			t.Errorf("EventData(%q) = %q, %v; want %q, %v", tt.ev, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestIsDone(t *testing.T) {
	for ev, want := range map[string]bool{
		"data: [DONE]\n\n":      true,
		"data:[DONE]\r\n\r\n":   true,
		"data: [DONE]":          true,
		"data: [DONE] \n\n":     false,
		"data: {\"x\":1}\n\n":   false,
		": [DONE]\n\n":          false,
		"data: [DONE]\ndata:\n": false,
	} {
		if got := IsDone([]byte(ev)); got != want {
			t.Errorf("IsDone(%q) = %v, want %v", ev, got, want)
		}
	}
}

func TestIsEventStream(t *testing.T) {
	for ct, want := range map[string]bool{
		"text/event-stream":                true,
		"text/event-stream; charset=utf-8": true,
		"Text/Event-Stream":                true,
		"application/json":                 false,
		"":                                 false,
	} {
		if got := IsEventStream(ct); got != want {
			t.Errorf("IsEventStream(%q) = %v, want %v", ct, got, want)
		}
	}
}
