package bedrock

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/catalog"
)

// noClient fails every call: the tests that use it never reach Bedrock.
type noClient struct{}

func (noClient) Converse(context.Context, *bedrockruntime.ConverseInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	panic("no Bedrock call expected")
}

func (noClient) ConverseStream(context.Context, *bedrockruntime.ConverseStreamInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error) {
	panic("no Bedrock call expected")
}

// recordCases are the exchanges TestRecordFixtures records.
var recordCases = []struct {
	fixture, profile string
	model            catalog.Fallback
	request          *backend.Request
}{
	{"kimi-stream-tool-call", "us.moonshotai.kimi-k3.1", catalog.Fallback{BedrockModelID: "moonshotai.kimi-k3.1"},
		&backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(agentTurn)}},
	{"sonnet-stream-tool-call", "ca.anthropic.claude-sonnet-5-5", catalog.Fallback{BedrockModelID: "anthropic.claude-sonnet-5-5", CachePoints: true, MaxOutput: 128000},
		&backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(agentTurn)}},
}

func converter(t *testing.T, modelID string) *Backend {
	t.Helper()
	b, err := New(Config{Client: noClient{}, Model: catalog.Fallback{BedrockModelID: modelID, MaxOutput: 1000, CachePoints: strings.HasPrefix(modelID, "anthropic.")},
		ProfileID: "us." + modelID, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const twoTools = `"tools": [
  {"type": "function", "function": {"name": "read", "parameters": {"type": "object"}}},
  {"type": "function", "function": {"name": "bash"}}]`

// TestToolChoiceByFamily pins how tool_choice reaches each family (see
// toolConfig).
func TestToolChoiceByFamily(t *testing.T) {
	families := []string{"moonshotai.kimi-k3.1", "amazon.ergo-1.0", "zai.glm-5.4", "openai.gpt-6-sol", "anthropic.claude-sonnet-5-5", "xai.grok-4.7"}
	for _, model := range families {
		anthropic := strings.HasPrefix(model, "anthropic.")
		tests := []struct {
			choice string
			want   string // "auto" (no ToolChoice), "any", "tool:<name>" or "no tools"
		}{
			{`"auto"`, "auto"},
			{`null`, "auto"},
			{`"none"`, "no tools"},
			{`"required"`, map[bool]string{false: "any", true: "auto"}[anthropic]},
			{`{"type": "function", "function": {"name": "bash"}}`, map[bool]string{false: "tool:bash", true: "auto"}[anthropic]},
		}
		for _, tt := range tests {
			body := `{"messages": [{"role": "user", "content": "hi"}], ` + twoTools + `, "tool_choice": ` + tt.choice + `}`
			in, err := converter(t, model).convert([]byte(body))
			if err != nil {
				t.Fatalf("%s, %s: %v", model, tt.choice, err)
			}
			if got := choiceOf(in.tools); got != tt.want {
				t.Errorf("%s, tool_choice %s: %s, want %s", model, tt.choice, got, tt.want)
			}
		}
	}
}

func choiceOf(cfg *types.ToolConfiguration) string {
	if cfg == nil {
		return "no tools"
	}
	switch c := cfg.ToolChoice.(type) {
	case nil:
		return "auto"
	case *types.ToolChoiceMemberAny:
		return "any"
	case *types.ToolChoiceMemberTool:
		return "tool:" + *c.Value.Name
	default:
		return "?"
	}
}

// With tool calls in the history, Converse needs the tools declared even
// when the request says none, or sends no tools at all.
func TestToolsUsedInTheHistoryAreDeclared(t *testing.T) {
	history := `[{"role": "user", "content": "hi"},
	  {"role": "assistant", "tool_calls": [{"id": "c1", "type": "function", "function": {"name": "bash", "arguments": "not json"}}]},
	  {"role": "tool", "tool_call_id": "c1", "content": ""}]`
	for _, extra := range []string{`"tool_choice": "none", ` + twoTools, `"tools": []`} {
		in, err := converter(t, "moonshotai.kimi-k3.1").convert([]byte(`{"messages": ` + history + `, ` + extra + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if choiceOf(in.tools) != "auto" {
			t.Fatalf("%s: tools %v, want them declared with auto", extra, in.tools)
		}
		var names []string
		for _, tl := range in.tools.Tools {
			names = append(names, *tl.(*types.ToolMemberToolSpec).Value.Name)
		}
		if !strings.Contains(strings.Join(names, ","), "bash") {
			t.Errorf("%s: declared %v, want bash among them", extra, names)
		}
		// Arguments that aren't JSON go as {}, and an empty result as text.
		tu := in.messages[1].Content[0].(*types.ContentBlockMemberToolUse).Value
		if b, _ := tu.Input.MarshalSmithyDocument(); string(b) != "{}" {
			t.Errorf("input = %s, want {}", b)
		}
		tr := in.messages[2].Content[0].(*types.ContentBlockMemberToolResult).Value
		if tr.Content[0].(*types.ToolResultContentBlockMemberText).Value == "" {
			t.Error("an empty tool result was sent as blank text, which Bedrock refuses")
		}
	}
}

// TestReasoningEffortByFamily: only Kimi and GLM take reasoning_effort
// through Converse's additional fields.
func TestReasoningEffortByFamily(t *testing.T) {
	for model, want := range map[string]bool{
		"moonshotai.kimi-k3.1": true, "zai.glm-5.4": true,
		"amazon.ergo-1.0": false, "openai.gpt-6-sol": false, "anthropic.claude-sonnet-5-5": false, "xai.grok-4.7": false,
	} {
		in, err := converter(t, model).convert([]byte(`{"messages": [{"role": "user", "content": "hi"}], "reasoning_effort": "low"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := in.additional != nil; got != want {
			t.Errorf("%s: reasoning_effort passed %v, want %v", model, got, want)
		}
	}
}

func TestInferenceSettings(t *testing.T) {
	in, err := converter(t, "openai.gpt-6-sol").convert([]byte(`{"messages": [{"role": "user", "content": "hi"}],
	  "max_tokens": 50, "max_completion_tokens": 5000, "temperature": 0.2, "top_p": 0.9, "stop": "END"}`))
	if err != nil {
		t.Fatal(err)
	}
	c := in.inference
	// max_completion_tokens wins, capped at the card's max output (1000 here).
	if *c.MaxTokens != 1000 || *c.Temperature != 0.2 || *c.TopP != 0.9 || len(c.StopSequences) != 1 || c.StopSequences[0] != "END" {
		t.Errorf("inference = %+v", c)
	}
	in, err = converter(t, "openai.gpt-6-sol").convert([]byte(`{"messages": [{"role": "user", "content": "hi"}]}`))
	if err != nil || in.inference != nil {
		t.Errorf("no settings: %+v, %v; want none sent", in.inference, err)
	}
	// Kimi refuses fewer than 16 (live check, 2026-12-16); others keep theirs.
	for model, want := range map[string]int32{"moonshotai.kimi-k3.1": 16, "openai.gpt-6-sol": 8} {
		in, err = converter(t, model).convert([]byte(`{"messages": [{"role": "user", "content": "hi"}], "max_tokens": 8}`))
		if err != nil || *in.inference.MaxTokens != want {
			t.Errorf("%s with max_tokens 8: %v, %v; want %d", model, in.inference, err, want)
		}
	}
}

func TestMessagesAreReshaped(t *testing.T) {
	png := "data:image/png;base64,iVBORw0KGgo="
	in, err := converter(t, "moonshotai.kimi-k3.1").convert([]byte(`{"messages": [
	  {"role": "developer", "content": "Be brief."},
	  {"role": "assistant", "content": "Hello."},
	  {"role": "user", "content": [{"type": "text", "text": "Look:"}, {"type": "image_url", "image_url": {"url": "` + png + `"}}]},
	  {"role": "user", "content": "   "}]}`))
	if err != nil {
		t.Fatal(err)
	}
	// Converse starts with the user, and a blank message is dropped.
	if len(in.messages) != 3 || in.messages[0].Role != types.ConversationRoleUser || in.messages[1].Role != types.ConversationRoleAssistant {
		t.Fatalf("messages = %+v", in.messages)
	}
	if img, ok := in.messages[2].Content[1].(*types.ContentBlockMemberImage); !ok || img.Value.Format != types.ImageFormatPng {
		t.Errorf("the image = %+v", in.messages[2].Content[1])
	}
	if len(in.system) != 1 {
		t.Errorf("system = %+v, want the developer message", in.system)
	}
}

// Amazon Ergo 1.0 refuses a request with an image ("This model doesn't support
// the image content block"), and the image stays in the conversation, so every
// later request would fail too (2026-12-18). A model whose card lists no image
// input gets a note instead.
func TestAnImageIsLeftOutForAModelThatCannotReadOne(t *testing.T) {
	const png = "data:image/png;base64,iVBORw0KGgo="
	body := []byte(`{"messages": [{"role": "user", "content": [{"type": "text", "text": "Look:"}, {"type": "image_url", "image_url": {"url": "` + png + `"}}]},
	  {"role": "user", "content": [{"type": "image_url", "image_url": {"url": "https://example.com/a.png"}}]}]}`)

	textOnly, err := New(Config{Client: noClient{}, Model: catalog.Fallback{BedrockModelID: "amazon.ergo-1.0", NoImages: true}, ProfileID: "us.amazon.ergo-1.0", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	in, err := textOnly.convert(body)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []types.ContentBlock
	for _, m := range in.messages {
		blocks = append(blocks, m.Content...)
	}
	if len(blocks) != 3 {
		t.Fatalf("blocks = %+v, want the text and two notes", blocks)
	}
	for i, want := range []string{"Look:", imageLeftOut, imageLeftOut} {
		if tb, ok := blocks[i].(*types.ContentBlockMemberText); !ok || tb.Value != want {
			t.Errorf("block %d = %+v, want the text %q", i, blocks[i], want)
		}
	}

	// A model that reads images still gets the image.
	in, err = converter(t, "moonshotai.kimi-k3.1").convert([]byte(`{"messages": [{"role": "user", "content": [{"type": "text", "text": "Look:"}, {"type": "image_url", "image_url": {"url": "` + png + `"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := in.messages[0].Content[1].(*types.ContentBlockMemberImage); !ok {
		t.Errorf("content = %+v, want the image sent to a model that reads images", in.messages[0].Content)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	for body, want := range map[string]string{
		`{"messages": []}`: "messages is empty",
		`{"messages": [{"role": "user", "content": [{"type": "image_url", "image_url": {"url": "https://example.com/a.png"}}]}]}`:                "data: URLs",
		`{"messages": [{"role": "user", "content": "hi"}], "tool_choice": "always"}`:                                                             `tool_choice "always"`,
		`{"messages": [{"role": "user", "content": "hi"}], ` + twoTools + `, "tool_choice": {"type": "function", "function": {"name": "edit"}}}`: `names "edit"`,
		`{"messages": [{"role": "function", "content": "hi"}]}`:                                                                                  `role "function"`,
		`{"messages": [{"role": "user", "content": "hi"}], "max_tokens": 0}`:                                                                     "must be positive",
		`{"messages": [{"role": "user", "content": "hi"}], "stop": 3}`:                                                                           "stop:",
		`{"messages": [{"role": "system", "content": [{"type": "image_url"}]}]}`:                                                                 "only be in a user message",
		`{"messages": [{"role": "user", "content": "hi"}], "tools": [{"type": "x"}]}`:                                                            `tool type "x"`,
	} {
		_, err := converter(t, "moonshotai.kimi-k3.1").convert([]byte(body))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
}
