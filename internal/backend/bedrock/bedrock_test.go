package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

// sonnet is Claude Sonnet 5.5 as the catalog had it before D23 removed it:
// the adapter still serves Anthropic's models, which take cache points, and
// the fixtures were recorded from it.
var sonnet = catalog.Fallback{
	Name: "Claude Sonnet 5.5", BedrockModelID: "anthropic.claude-sonnet-5-5", Endpoint: catalog.EndpointConverse,
	Profiles: map[catalog.Geo]string{"ca": "ca.anthropic.claude-sonnet-5-5", "us": "us.anthropic.claude-sonnet-5-5", "global": "global.anthropic.claude-sonnet-5-5"},
	Context:  1000000, MaxOutput: 128000, CachePoints: true,
}

// frontier returns a frontier model from the embedded catalog, or sonnet.
func frontier(t *testing.T, name string) catalog.Fallback {
	t.Helper()
	if name == "sonnet" {
		return sonnet
	}
	c, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	f, ok := c.Fallbacks[name]
	if !ok {
		t.Fatalf("no fallback %s in the catalog", name)
	}
	return f
}

// An opencode-like turn: a system prompt, tools, and a history with a tool
// call and its result.
const agentTurn = `{
  "model": "vramless/qwen4-35b", "stream": true, "stream_options": {"include_usage": true},
  "max_tokens": 32000, "reasoning_effort": "high",
  "messages": [
    {"role": "system", "content": "You are opencode."},
    {"role": "user", "content": [{"type": "text", "text": "What does main.go do?"}]},
    {"role": "assistant", "content": null, "tool_calls": [
      {"id": "call_1", "type": "function", "function": {"name": "glob", "arguments": "{\"pattern\":\"*.go\"}"}}]},
    {"role": "tool", "tool_call_id": "call_1", "content": "main.go"},
    {"role": "user", "content": "Read it."}
  ],
  "tools": [
    {"type": "function", "function": {"name": "read", "description": "Read a file",
      "parameters": {"type": "object", "properties": {"filePath": {"type": "string"}}, "required": ["filePath"]}}},
    {"type": "function", "function": {"name": "glob", "description": "Find files",
      "parameters": {"type": "object", "properties": {"pattern": {"type": "string"}}}}}
  ]
}`

// answer is an OpenAI chat answer put back together from its chunks.
type answer struct {
	reasoning, content string
	calls              []call
	finish             string
	usage              map[string]any
	events             []string
}

type call struct{ ID, Name, Args string }

func readStream(t *testing.T, s backend.Stream) (answer, error) {
	t.Helper()
	defer s.Close()
	if s.ContentType() != backend.ContentTypeEventStream {
		t.Errorf("content type %q", s.ContentType())
	}
	var a answer
	for {
		ev, err := s.Next()
		if errors.Is(err, io.EOF) {
			return a, nil
		}
		if err != nil {
			return a, err
		}
		a.events = append(a.events, string(ev))
		data, ok := strings.CutPrefix(string(ev), "data: ")
		if !ok || !strings.HasSuffix(data, "\n\n") {
			t.Fatalf("not one SSE event: %q", ev)
		}
		if data == "[DONE]\n\n" {
			continue
		}
		var ck struct {
			Object  string `json:"object"`
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ck); err != nil {
			t.Fatalf("event %q: %v", ev, err)
		}
		if ck.Object != "chat.completion.chunk" || ck.Model != "vramless/qwen4-35b" {
			t.Errorf("chunk object %q, model %q", ck.Object, ck.Model)
		}
		if ck.Usage != nil {
			a.usage = ck.Usage
		}
		for _, c := range ck.Choices {
			a.content += c.Delta.Content
			a.reasoning += c.Delta.ReasoningContent
			for _, tc := range c.Delta.ToolCalls {
				for len(a.calls) <= tc.Index {
					a.calls = append(a.calls, call{})
				}
				cl := &a.calls[tc.Index]
				cl.ID += tc.ID
				cl.Name += tc.Function.Name
				cl.Args += tc.Function.Arguments
			}
			if c.FinishReason != nil {
				a.finish = *c.FinishReason
			}
		}
	}
}

func checkSigned(t *testing.T, got sent, path string) {
	t.Helper()
	if got.method != "POST" || got.path != path {
		t.Errorf("sent %s %s, want POST %s", got.method, got.path, path)
	}
	// SigV4 for the bedrock service in the stack's region.
	if !strings.HasPrefix(got.auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") || !strings.Contains(got.auth, "/ca-central-1/bedrock/aws4_request") {
		t.Errorf("Authorization = %q, want a SigV4 signature for bedrock in ca-central-1", got.auth)
	}
}

func TestKimiStreamsAToolCall(t *testing.T) {
	kimi := frontier(t, "kimi-k3.1")
	b, sentReq := replay(t, loadFixture(t, "kimi-stream-tool-call"), Config{Model: kimi, ProfileID: "us.moonshotai.kimi-k3.1"})
	s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(agentTurn)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := readStream(t, s)
	if err != nil {
		t.Fatal(err)
	}
	got := sentReq()
	checkSigned(t, got, "/model/us.moonshotai.kimi-k3.1/converse-stream")

	// What went to Bedrock: the system prompt apart, the roles alternating
	// (the tool result and the next user text in one user message), both
	// tools declared, the effort passed on, and no cache points (Kimi
	// caches by itself).
	body := got.body
	if want := []any{map[string]any{"text": "You are opencode."}}; !reflect.DeepEqual(body["system"], want) {
		t.Errorf("system = %v", body["system"])
	}
	var roles []string
	for _, m := range body["messages"].([]any) {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if !reflect.DeepEqual(roles, []string{"user", "assistant", "user"}) {
		t.Errorf("roles = %v", roles)
	}
	last := body["messages"].([]any)[2].(map[string]any)["content"].([]any)
	if len(last) != 2 || last[0].(map[string]any)["toolResult"] == nil || last[1].(map[string]any)["text"] != "Read it." {
		t.Errorf("the last user message = %v, want the tool result then the text", last)
	}
	toolUse := body["messages"].([]any)[1].(map[string]any)["content"].([]any)[0].(map[string]any)["toolUse"].(map[string]any)
	if toolUse["toolUseId"] != "call_1" || !reflect.DeepEqual(toolUse["input"], map[string]any{"pattern": "*.go"}) {
		t.Errorf("toolUse = %v", toolUse)
	}
	if n := len(body["toolConfig"].(map[string]any)["tools"].([]any)); n != 2 {
		t.Errorf("%d tools declared, want 2", n)
	}
	if !reflect.DeepEqual(body["additionalModelRequestFields"], map[string]any{"reasoning_effort": "high"}) {
		t.Errorf("additionalModelRequestFields = %v", body["additionalModelRequestFields"])
	}
	if strings.Contains(mustJSON(t, body), "cachePoint") {
		t.Error("cache points sent to Kimi, which takes none through Converse")
	}
	if mt := body["inferenceConfig"].(map[string]any)["maxTokens"]; mt != float64(32000) {
		t.Errorf("maxTokens = %v", mt)
	}

	// What came back, recorded from Bedrock (2026-12-16): Kimi thinks, then
	// calls the tool without text, and reports the prompt it cached on its
	// own as written to the cache.
	if !strings.Contains(a.reasoning, "main.go") || a.content != "" {
		t.Errorf("reasoning %q, content %q", a.reasoning, a.content)
	}
	if want := []call{{"call_6026293c4cd85f848d4ce8cf6c4dbb4f", "read", `{"filePath": "main.go"}`}}; !reflect.DeepEqual(a.calls, want) {
		t.Errorf("tool calls = %+v, want %+v", a.calls, want)
	}
	if a.finish != "tool_calls" {
		t.Errorf("finish_reason %q", a.finish)
	}
	wantUsage := map[string]any{"prompt_tokens": float64(308), "completion_tokens": float64(84), "total_tokens": float64(392),
		"prompt_tokens_details": map[string]any{"cached_tokens": float64(0), "cache_write_tokens": float64(301)}}
	if !reflect.DeepEqual(a.usage, wantUsage) {
		t.Errorf("usage = %v, want %v", a.usage, wantUsage)
	}
	if a.events[len(a.events)-1] != "data: [DONE]\n\n" {
		t.Errorf("the stream ends with %q, want [DONE]", a.events[len(a.events)-1])
	}
}

func TestSonnetStreamsParallelToolCallsWithCachePoints(t *testing.T) {
	sonnet := frontier(t, "sonnet")
	b, sentReq := replay(t, loadFixture(t, "sonnet-stream-tool-call"), Config{Model: sonnet, ProfileID: "ca.anthropic.claude-sonnet-5-5"})
	s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(agentTurn)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := readStream(t, s)
	if err != nil {
		t.Fatal(err)
	}
	got := sentReq()
	checkSigned(t, got, "/model/ca.anthropic.claude-sonnet-5-5/converse-stream")
	body := got.body
	// Three cache points: after the system prompt, the tools, and the
	// conversation so far.
	if n := strings.Count(mustJSON(t, body), `"cachePoint"`); n != 3 {
		t.Errorf("%d cache points, want 3", n)
	}
	sys := body["system"].([]any)
	if sys[len(sys)-1].(map[string]any)["cachePoint"] == nil {
		t.Errorf("system = %v, want a cache point last", sys)
	}
	// Anthropic's models take no reasoning_effort field through Converse.
	if body["additionalModelRequestFields"] != nil {
		t.Errorf("additionalModelRequestFields = %v, want none", body["additionalModelRequestFields"])
	}

	if a.reasoning != "Two files to read." || a.content != "" {
		t.Errorf("reasoning %q, content %q (the signature must not show)", a.reasoning, a.content)
	}
	want := []call{{"tooluse_a1", "read", `{"filePath":"a.go"}`}, {"tooluse_b2", "read", `{"filePath":"b.go"}`}}
	if !reflect.DeepEqual(a.calls, want) {
		t.Errorf("tool calls = %+v, want %+v", a.calls, want)
	}
	details := a.usage["prompt_tokens_details"].(map[string]any)
	if a.usage["prompt_tokens"] != float64(6030) || details["cache_write_tokens"] != float64(6000) || details["cached_tokens"] != float64(0) {
		t.Errorf("usage = %v", a.usage)
	}
}

func TestSonnetAnswersWithoutStreaming(t *testing.T) {
	b, sentReq := replay(t, loadFixture(t, "sonnet-converse"), Config{Model: frontier(t, "sonnet"), ProfileID: "ca.anthropic.claude-sonnet-5-5"})
	body := strings.Replace(agentTurn, `"stream": true`, `"stream": false`, 1)
	s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	checkSigned(t, sentReq(), "/model/ca.anthropic.claude-sonnet-5-5/converse")
	if s.ContentType() != "application/json" {
		t.Errorf("content type %q", s.ContentType())
	}
	raw, err := s.Next()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("second Next = %v, want io.EOF", err)
	}
	var c struct {
		Object  string `json:"object"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			Details      struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	m := c.Choices[0].Message
	if c.Object != "chat.completion" || c.Model != "vramless/qwen4-35b" || m.Content != "Running them." || m.ReasoningContent != "Run the tests." {
		t.Errorf("answer = %s", raw)
	}
	var args map[string]any
	if len(m.ToolCalls) != 1 || m.ToolCalls[0].ID != "tooluse_t1" || m.ToolCalls[0].Function.Name != "bash" ||
		json.Unmarshal([]byte(m.ToolCalls[0].Function.Arguments), &args) != nil || args["command"] != "go test ./..." || args["timeout"] != float64(120) {
		t.Errorf("tool calls = %+v", m.ToolCalls)
	}
	if c.Choices[0].FinishReason != "tool_calls" || c.Usage.PromptTokens != 5020 || c.Usage.Details.CachedTokens != 5000 {
		t.Errorf("finish %q, usage %+v", c.Choices[0].FinishReason, c.Usage)
	}
}

func TestErrorsKeepBedrocksStatus(t *testing.T) {
	tests := []struct {
		fixture, profile, fallback string
		stream                     bool
		status                     int
		code                       string
	}{
		{"kimi-throttled", "us.moonshotai.kimi-k3.1", "kimi-k3.1", true, 429, "ThrottlingException"},
		{"sonnet-access-denied", "ca.anthropic.claude-sonnet-5-5", "sonnet", false, 403, "AccessDeniedException"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			b, sentReq := replay(t, loadFixture(t, tt.fixture), Config{Model: frontier(t, tt.fallback), ProfileID: tt.profile})
			body := agentTurn
			if !tt.stream {
				body = strings.Replace(body, `"stream": true`, `"stream": false`, 1)
			}
			s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "m", Stream: tt.stream, Body: []byte(body)})
			var he *backend.HTTPError
			if s != nil || !errors.As(err, &he) || he.StatusCode != tt.status {
				t.Fatalf("Chat = %v, %v; want an HTTPError %d", s, err, tt.status)
			}
			var e struct {
				Error struct{ Message, Type, Code string }
			}
			if err := json.Unmarshal(he.Body, &e); err != nil || e.Error.Code != tt.code || !strings.HasPrefix(e.Error.Message, "Bedrock: ") {
				t.Errorf("body = %s, want an OpenAI error with code %s", he.Body, tt.code)
			}
			if sentReq().auth == "" {
				t.Error("the request wasn't signed")
			}
		})
	}
}

func TestABrokenStreamNeverEndsCleanly(t *testing.T) {
	b, _ := replay(t, loadFixture(t, "kimi-stream-broken"), Config{Model: frontier(t, "kimi-k3.1"), ProfileID: "us.moonshotai.kimi-k3.1"})
	s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(agentTurn)})
	if err != nil {
		t.Fatal(err)
	}
	a, err := readStream(t, s)
	if err == nil || !strings.Contains(err.Error(), "ModelStreamErrorException") {
		t.Errorf("err = %v, want the stream's exception", err)
	}
	if a.content != "Hel" || strings.Contains(strings.Join(a.events, ""), "[DONE]") {
		t.Errorf("content %q, events %q: want the text so far and no [DONE]", a.content, a.events)
	}
}

func TestCompletionsAreRefused(t *testing.T) {
	b, err := New(Config{Client: noClient{}, Model: catalog.Fallback{BedrockModelID: "x.y"}, ProfileID: "us.x.y"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Chat(context.Background(), &backend.Request{Path: backend.PathCompletions, Body: []byte(`{"prompt":"hi"}`)})
	var he *backend.HTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusBadRequest || !strings.Contains(string(he.Body), "unsupported_path") {
		t.Errorf("err = %v, want a 400", err)
	}
	if err := b.Health(context.Background()); err != nil {
		t.Errorf("Health = %v", err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
