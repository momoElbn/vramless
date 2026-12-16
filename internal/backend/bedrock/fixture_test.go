package bedrock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
)

// A fixture is one HTTP exchange with Bedrock's runtime API: what the
// client sent, as far as the tests check it, and what Bedrock answered. A
// streamed answer is kept as its event-stream messages, each with its
// headers and JSON payload; any other answer as its body.
//
// The fixtures in testdata are written in Bedrock's wire format as its API
// reference gives it. `go test ./internal/backend/bedrock -run
// TestRecordFixtures -record` replaces them with real answers: it calls
// Bedrock in ca-central-1 with the AWS credentials of the environment, and
// each call is billed.
type fixture struct {
	Source  string            `json:"source"` // how the fixture was made
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
	Events  []fixtureEvent    `json:"events,omitempty"`
}

type fixtureEvent struct {
	Headers map[string]string `json:"headers"`
	Payload json.RawMessage   `json:"payload"`
}

var record = flag.Bool("record", false, "call Bedrock (billed) and rewrite the fixtures in testdata")

func loadFixture(t *testing.T, name string) fixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f
}

// sent is a request the fake Bedrock received.
type sent struct {
	method, path, auth string
	body               map[string]any
}

// replay serves f to a client like the one the gateway builds, and returns
// the backend and what it sent.
func replay(t *testing.T, f fixture, cfg Config) (*Backend, func() sent) {
	t.Helper()
	var (
		mu  sync.Mutex
		got sent
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = sent{method: r.Method, path: r.URL.EscapedPath(), auth: r.Header.Get("Authorization")}
		_ = json.Unmarshal(body, &got.body)
		mu.Unlock()
		for k, v := range f.Headers {
			w.Header().Set(k, v)
		}
		if f.Events == nil {
			w.WriteHeader(f.Status)
			_, _ = w.Write(f.Body)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		w.WriteHeader(f.Status)
		enc := eventstream.NewEncoder()
		for _, ev := range f.Events {
			var msg eventstream.Message
			for k, v := range ev.Headers {
				msg.Headers.Set(k, eventstream.StringValue(v))
			}
			msg.Payload = ev.Payload
			if err := enc.Encode(w, msg); err != nil {
				t.Errorf("encode an event: %v", err)
				return
			}
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	client := bedrockruntime.New(bedrockruntime.Options{
		Region:       "ca-central-1",
		BaseEndpoint: aws.String(srv.URL),
		Credentials:  credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "secret", ""),
		HTTPClient:   srv.Client(),
	})
	cfg.Client = client
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b, func() sent {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

// TestRecordFixtures rewrites the streamed fixtures from real Bedrock
// answers. It runs only with -record.
func TestRecordFixtures(t *testing.T) {
	if !*record {
		t.Skip("pass -record to call Bedrock (billed) and rewrite the fixtures")
	}
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(), awsconfig.WithRegion("ca-central-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range recordCases {
		t.Run(c.fixture, func(t *testing.T) {
			rec := &recorder{base: http.DefaultTransport}
			client := bedrockruntime.NewFromConfig(cfg, func(o *bedrockruntime.Options) {
				o.HTTPClient = &http.Client{Transport: rec}
				o.Retryer = aws.NopRetryer{}
			})
			b, err := New(Config{Client: client, Model: c.model, ProfileID: c.profile})
			if err != nil {
				t.Fatal(err)
			}
			s, err := b.Chat(context.Background(), c.request)
			if err == nil {
				for {
					if _, err := s.Next(); err != nil {
						break
					}
				}
				_ = s.Close()
			}
			f, err := rec.fixture()
			if err != nil {
				t.Fatal(err)
			}
			// An error (a quota of 0, access not granted) is not the
			// exchange this fixture is for: the old one is kept.
			if f.Status != http.StatusOK {
				t.Fatalf("Bedrock answered %d (%s); %s.json is kept", f.Status, f.Body, c.fixture)
			}
			data, err := json.MarshalIndent(f, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join("testdata", c.fixture+".json"), append(data, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// recorder keeps the one exchange made through it.
type recorder struct {
	base http.RoundTripper
	req  *http.Request
	resp *http.Response
	body bytes.Buffer
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	r.req, r.resp = req, resp
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, &r.body), resp.Body}
	return resp, nil
}

func (r *recorder) fixture() (fixture, error) {
	if r.resp == nil {
		return fixture{}, errors.New("no request was made")
	}
	f := fixture{
		Source: "recorded from Bedrock in ca-central-1 by TestRecordFixtures",
		Method: r.req.Method, Path: r.req.URL.EscapedPath(), Status: r.resp.StatusCode,
		Headers: map[string]string{},
	}
	for _, h := range []string{"Content-Type", "X-Amzn-Errortype", "Retry-After"} {
		if v := r.resp.Header.Get(h); v != "" {
			f.Headers[h] = v
		}
	}
	if !strings.HasPrefix(r.resp.Header.Get("Content-Type"), "application/vnd.amazon.eventstream") {
		f.Body = json.RawMessage(r.body.Bytes())
		return f, nil
	}
	dec := eventstream.NewDecoder()
	for {
		msg, err := dec.Decode(&r.body, nil)
		if errors.Is(err, io.EOF) {
			return f, nil
		}
		if err != nil {
			return f, err
		}
		ev := fixtureEvent{Headers: map[string]string{}, Payload: json.RawMessage(msg.Payload)}
		for _, h := range msg.Headers {
			ev.Headers[h.Name] = h.Value.String()
		}
		f.Events = append(f.Events, ev)
	}
}
