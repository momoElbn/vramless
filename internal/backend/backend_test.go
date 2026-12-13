package backend

import (
	"strings"
	"testing"
)

func TestHTTPErrorMessage(t *testing.T) {
	e := &HTTPError{StatusCode: 400, Body: []byte("{\"error\":\n  {\"message\": \"bad\"}}")}
	if got, want := e.Error(), `backend answered HTTP 400: {"error": {"message": "bad"}}`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := (&HTTPError{StatusCode: 502}).Error(), "backend answered HTTP 502"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestSnippet(t *testing.T) {
	if got := Snippet([]byte("  a\n b\t"), 10); got != "a b" {
		t.Errorf("Snippet = %q, want %q", got, "a b")
	}
	if got := Snippet([]byte(strings.Repeat("x", 20)), 5); got != "xxxxx…" {
		t.Errorf("Snippet = %q, want %q", got, "xxxxx…")
	}
	// Never cut a multi-byte character in half.
	if got := Snippet([]byte("ab€cd"), 3); got != "ab…" {
		t.Errorf("Snippet = %q, want %q", got, "ab…")
	}
	if got := Snippet([]byte{'a', 0xff, 'b'}, 10); got != "a�b" {
		t.Errorf("Snippet = %q, want invalid UTF-8 replaced", got)
	}
}
