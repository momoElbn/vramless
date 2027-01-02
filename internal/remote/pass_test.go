package remote

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
	"time"
)

// The model's server answers while the request is still on its way.
func TestPassOnAnswersBeforeTheRequestEnds(t *testing.T) {
	t.Parallel()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := http.NewResponseController(w)
		_ = c.EnableFullDuplex()
		first := make([]byte, 5)
		_, _ = io.ReadFull(r.Body, first)
		fmt.Fprintf(w, "%s\n", first)
		_ = c.Flush()
		rest, err := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %v\n", rest, err)
	}))
	t.Cleanup(model.Close)
	to, err := url.Parse(model.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{FlushInterval: -1, Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(to) }}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { PassOn(proxy, w, r) }))
	t.Cleanup(front.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	body, more := io.Pipe()
	context.AfterFunc(ctx, func() { _ = more.Close() }) // the client waits for its end, also after ctx
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, front.URL, body)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.WriteString(more, "hello") }()
	resp, err := front.Client().Do(req)
	if err != nil {
		t.Fatal("no answer before the end of the request:", err)
	}
	defer resp.Body.Close()
	lines := bufio.NewReader(resp.Body)
	if line, err := lines.ReadString('\n'); line != "hello\n" {
		t.Fatalf("the first words: %q, %v", line, err)
	}
	_, _ = io.WriteString(more, "again")
	_ = more.Close()
	if line, err := lines.ReadString('\n'); line != "again <nil>\n" {
		t.Errorf("the last words: %q, %v", line, err)
	}
}
