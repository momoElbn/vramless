package bedrock

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// Model families, as the Bedrock model ID names them (catalog.Fallback.Family).
const (
	familyAnthropic = "anthropic"
	familyMoonshot  = "moonshotai"
	familyZAI       = "zai"
	familyOpenAI    = "openai"
	familyXAI       = "xai"
	familyAmazon    = "amazon"
)

// chatRequest is the part of an OpenAI chat request the adapter reads.
// response_format, n, logprobs, seed and the penalties have no Converse
// equivalent and are dropped.
type chatRequest struct {
	Messages            []chatMessage   `json:"messages"`
	Tools               []chatTool      `json:"tools"`
	ToolChoice          json.RawMessage `json:"tool_choice"`
	MaxTokens           *int            `json:"max_tokens"`
	MaxCompletionTokens *int            `json:"max_completion_tokens"`
	Temperature         *float32        `json:"temperature"`
	TopP                *float32        `json:"top_p"`
	Stop                json.RawMessage `json:"stop"`
	ReasoningEffort     string          `json:"reasoning_effort"`
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCalls  []toolCall      `json:"tool_calls"`
	ToolCallID string          `json:"tool_call_id"`
}

type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// input is a converted request, ready for Converse or ConverseStream.
type input struct {
	modelID    string
	system     []types.SystemContentBlock
	messages   []types.Message
	tools      *types.ToolConfiguration
	inference  *types.InferenceConfiguration
	additional document.Interface
}

func (in *input) converse() *bedrockruntime.ConverseInput {
	return &bedrockruntime.ConverseInput{
		ModelId: aws.String(in.modelID), System: in.system, Messages: in.messages,
		ToolConfig: in.tools, InferenceConfig: in.inference, AdditionalModelRequestFields: in.additional,
	}
}

func (in *input) converseStream() *bedrockruntime.ConverseStreamInput {
	return &bedrockruntime.ConverseStreamInput{
		ModelId: aws.String(in.modelID), System: in.system, Messages: in.messages,
		ToolConfig: in.tools, InferenceConfig: in.inference, AdditionalModelRequestFields: in.additional,
	}
}

// convert turns an OpenAI chat request body into a Converse request.
func (b *Backend) convert(body []byte) (*input, error) {
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("the body isn't a chat request: %w", err)
	}
	if len(req.Messages) == 0 {
		return nil, errors.New("messages is empty")
	}
	in := &input{modelID: b.profile}
	var usedTools []string // tool names in the history: Converse needs them declared
	for i, m := range req.Messages {
		switch m.Role {
		case "system", "developer":
			text, err := textOf(m.Content)
			if err != nil {
				return nil, fmt.Errorf("messages[%d]: %w", i, err)
			}
			if strings.TrimSpace(text) != "" {
				in.system = append(in.system, &types.SystemContentBlockMemberText{Value: text})
			}
		case "user":
			blocks, err := b.userBlocks(m.Content)
			if err != nil {
				return nil, fmt.Errorf("messages[%d]: %w", i, err)
			}
			in.messages = appendMessage(in.messages, types.ConversationRoleUser, blocks)
		case "assistant":
			// Earlier reasoning isn't sent back: OpenAI messages don't carry
			// it, and Kimi's Converse fails when it is (its model card).
			text, err := textOf(m.Content)
			if err != nil {
				return nil, fmt.Errorf("messages[%d]: %w", i, err)
			}
			var blocks []types.ContentBlock
			if strings.TrimSpace(text) != "" {
				blocks = append(blocks, &types.ContentBlockMemberText{Value: text})
			}
			for _, tc := range m.ToolCalls {
				blocks = append(blocks, &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
					ToolUseId: aws.String(tc.ID), Name: aws.String(tc.Function.Name), Input: b.arguments(tc),
				}})
				usedTools = append(usedTools, tc.Function.Name)
			}
			in.messages = appendMessage(in.messages, types.ConversationRoleAssistant, blocks)
		case "tool":
			text, err := textOf(m.Content)
			if err != nil {
				return nil, fmt.Errorf("messages[%d]: %w", i, err)
			}
			if text == "" {
				text = "(no output)" // Bedrock refuses blank text
			}
			in.messages = appendMessage(in.messages, types.ConversationRoleUser, []types.ContentBlock{
				&types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
					ToolUseId: aws.String(m.ToolCallID),
					Content:   []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: text}},
				}},
			})
		default:
			return nil, fmt.Errorf("messages[%d]: role %q isn't supported", i, m.Role)
		}
	}
	if len(in.messages) == 0 {
		return nil, errors.New("no user or assistant message has content")
	}
	if in.messages[0].Role != types.ConversationRoleUser {
		// Converse starts with the user.
		in.messages = append([]types.Message{{Role: types.ConversationRoleUser,
			Content: []types.ContentBlock{&types.ContentBlockMemberText{Value: "(continue)"}}}}, in.messages...)
	}

	tools, err := b.toolConfig(req, usedTools)
	if err != nil {
		return nil, err
	}
	in.tools = tools
	if in.inference, err = b.inferenceConfig(req); err != nil {
		return nil, err
	}
	in.additional = b.additionalFields(req)
	if b.model.CachePoints {
		b.addCachePoints(in)
	}
	return in, nil
}

// appendMessage adds blocks as a message of role, merged into the last
// message when it has the same role: Converse needs the roles to alternate,
// and OpenAI sends each tool result as its own message.
func appendMessage(ms []types.Message, role types.ConversationRole, blocks []types.ContentBlock) []types.Message {
	if len(blocks) == 0 {
		return ms
	}
	if n := len(ms); n > 0 && ms[n-1].Role == role {
		ms[n-1].Content = append(ms[n-1].Content, blocks...)
		return ms
	}
	return append(ms, types.Message{Role: role, Content: blocks})
}

// textOf reads a content that must be text: a string, an array of text
// parts, or null.
func textOf(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	if raw[0] == '"' {
		var s string
		err := json.Unmarshal(raw, &s)
		return s, err
	}
	var parts []contentPart
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", errors.New("content is neither a string nor an array of parts")
	}
	var sb strings.Builder
	for _, p := range parts {
		if p.Type != "text" {
			return "", fmt.Errorf("a %q part can only be in a user message", p.Type)
		}
		sb.WriteString(p.Text)
	}
	return sb.String(), nil
}

// imageLeftOut stands in for an image sent to a model that can't read one, so
// that the model can say so, and the conversation, which keeps the image in its
// history, doesn't fail on every later request.
const imageLeftOut = "[An image was attached here, but this model can't read images, so it was left out.]"

// userBlocks reads a user message's content: text, and images given as
// data: URLs. Bedrock can't fetch an image from a web address. For a model that
// can't read images (catalog no_images), an image becomes imageLeftOut.
func (b *Backend) userBlocks(raw json.RawMessage) ([]types.ContentBlock, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var parts []contentPart
		if err := json.Unmarshal(raw, &parts); err != nil {
			return nil, err
		}
		var blocks []types.ContentBlock
		leftOut := 0
		for _, p := range parts {
			switch p.Type {
			case "text":
				if strings.TrimSpace(p.Text) != "" {
					blocks = append(blocks, &types.ContentBlockMemberText{Value: p.Text})
				}
			case "image_url":
				if p.ImageURL == nil {
					return nil, errors.New("an image_url part has no url")
				}
				if b.model.NoImages {
					leftOut++
					blocks = append(blocks, &types.ContentBlockMemberText{Value: imageLeftOut})
					continue
				}
				img, err := imageBlock(p.ImageURL.URL)
				if err != nil {
					return nil, err
				}
				blocks = append(blocks, img)
			default:
				return nil, fmt.Errorf("a %q part isn't supported", p.Type)
			}
		}
		if leftOut > 0 {
			b.log.Warn("bedrock: the model can't read images; each was replaced by a note", slog.String("model", b.model.BedrockModelID), slog.Int("images", leftOut))
		}
		return blocks, nil
	}
	text, err := textOf(raw)
	if err != nil || strings.TrimSpace(text) == "" {
		return nil, err
	}
	return []types.ContentBlock{&types.ContentBlockMemberText{Value: text}}, nil
}

func imageBlock(url string) (types.ContentBlock, error) {
	meta, data, ok := strings.Cut(strings.TrimPrefix(url, "data:"), ",")
	if !ok || !strings.HasPrefix(url, "data:") || !strings.HasSuffix(meta, ";base64") {
		return nil, errors.New("images must be base64 data: URLs: Bedrock can't fetch one from a web address")
	}
	formats := map[string]types.ImageFormat{
		"image/png": types.ImageFormatPng, "image/jpeg": types.ImageFormatJpeg,
		"image/gif": types.ImageFormatGif, "image/webp": types.ImageFormatWebp,
	}
	format, ok := formats[strings.TrimSuffix(meta, ";base64")]
	if !ok {
		return nil, fmt.Errorf("image type %q: use png, jpeg, gif or webp", strings.TrimSuffix(meta, ";base64"))
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("image: %w", err)
	}
	return &types.ContentBlockMemberImage{Value: types.ImageBlock{Format: format, Source: &types.ImageSourceMemberBytes{Value: b}}}, nil
}

// arguments turns a tool call's JSON arguments into the tool use's input.
// Arguments that aren't a JSON object (a model's mistake, sent back) go as
// an empty object: Converse takes only objects.
func (b *Backend) arguments(tc toolCall) document.Interface {
	var v map[string]any
	if s := strings.TrimSpace(tc.Function.Arguments); s != "" {
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			b.log.Warn("bedrock: a tool call's arguments aren't a JSON object; sending {}",
				slog.String("tool", tc.Function.Name))
		}
	}
	if v == nil {
		v = map[string]any{}
	}
	return document.NewLazyDocument(v)
}

// toolConfig declares the request's tools, and any tool the history used
// that the request no longer declares (Converse refuses tool blocks without
// a tool configuration).
//
// tool_choice, by family, as the model cards state it:
//   - auto (or none given): Converse's auto, the default.
//   - none: Converse has no "none". Without tool calls in the history the
//     tools are left out, so none can be called; with them, the tools have
//     to be declared and the choice is auto.
//   - required, or a named function: Converse's any and tool. Anthropic's
//     cards (Sonnet and Opus 5.5) allow only auto and none, so for them
//     both become auto. The other cards don't say; Bedrock answers 400 if a
//     model refuses them.
func (b *Backend) toolConfig(req chatRequest, used []string) (*types.ToolConfiguration, error) {
	choice, named, err := parseToolChoice(req.ToolChoice)
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	var tools []types.Tool
	if choice != "none" || len(used) > 0 {
		for _, t := range req.Tools {
			if t.Type != "" && t.Type != "function" {
				return nil, fmt.Errorf("tool type %q isn't supported: only functions", t.Type)
			}
			if declared[t.Function.Name] {
				continue
			}
			declared[t.Function.Name] = true
			tools = append(tools, toolSpec(t.Function.Name, t.Function.Description, t.Function.Parameters))
		}
	}
	for _, name := range used {
		if !declared[name] {
			declared[name] = true
			tools = append(tools, toolSpec(name, "", nil))
		}
	}
	if len(tools) == 0 {
		return nil, nil
	}
	cfg := &types.ToolConfiguration{Tools: tools}
	if b.model.Family() == familyAnthropic && (choice == "required" || named != "") {
		b.log.Debug("bedrock: tool_choice sent as auto: Anthropic's models take only auto and none", slog.String("tool_choice", choice+named))
		return cfg, nil
	}
	switch {
	case named != "":
		if !declared[named] {
			return nil, fmt.Errorf("tool_choice names %q, which isn't in tools", named)
		}
		cfg.ToolChoice = &types.ToolChoiceMemberTool{Value: types.SpecificToolChoice{Name: aws.String(named)}}
	case choice == "required":
		cfg.ToolChoice = &types.ToolChoiceMemberAny{}
	}
	return cfg, nil
}

func parseToolChoice(raw json.RawMessage) (choice, named string, err error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "auto", "", nil
	}
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &choice); err != nil {
			return "", "", err
		}
		if choice != "auto" && choice != "none" && choice != "required" {
			return "", "", fmt.Errorf("tool_choice %q: want auto, none, required or a function", choice)
		}
		return choice, "", nil
	}
	var obj struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil || obj.Type != "function" || obj.Function.Name == "" {
		return "", "", errors.New(`tool_choice: want "auto", "none", "required" or {"type": "function", "function": {"name": ...}}`)
	}
	return "", obj.Function.Name, nil
}

func toolSpec(name, description string, params json.RawMessage) types.Tool {
	var schema any = map[string]any{"type": "object", "properties": map[string]any{}}
	if len(bytes.TrimSpace(params)) > 0 && !bytes.Equal(bytes.TrimSpace(params), []byte("null")) {
		var v any
		if json.Unmarshal(params, &v) == nil {
			schema = v
		}
	}
	spec := types.ToolSpecification{Name: aws.String(name), InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(schema)}}
	if description != "" {
		spec.Description = aws.String(description)
	}
	return &types.ToolMemberToolSpec{Value: spec}
}

// minOutput is the least max_tokens a family takes: Bedrock answers 400 to
// Kimi below 16 ("Expected a value >= 16"; live check, 2026-12-16). A
// smaller limit is raised to it.
var minOutput = map[string]int{"moonshotai": 16}

// inferenceConfig maps the sampling settings. max_completion_tokens wins
// over max_tokens, and both are capped at the model card's max output and
// raised to the family's minimum.
func (b *Backend) inferenceConfig(req chatRequest) (*types.InferenceConfiguration, error) {
	cfg := &types.InferenceConfiguration{Temperature: req.Temperature, TopP: req.TopP}
	limit := req.MaxTokens
	if req.MaxCompletionTokens != nil {
		limit = req.MaxCompletionTokens
	}
	if limit != nil {
		n := *limit
		if n <= 0 {
			return nil, fmt.Errorf("max_tokens %d: must be positive", n)
		}
		if mo := b.model.MaxOutput; mo > 0 && n > mo {
			n = mo
		}
		n = max(n, minOutput[b.model.Family()])
		cfg.MaxTokens = aws.Int32(int32(min(n, math.MaxInt32)))
	}
	stop := bytes.TrimSpace(req.Stop)
	switch {
	case len(stop) == 0 || bytes.Equal(stop, []byte("null")):
	case stop[0] == '"':
		var s string
		if err := json.Unmarshal(stop, &s); err != nil {
			return nil, fmt.Errorf("stop: %w", err)
		}
		cfg.StopSequences = []string{s}
	default:
		if err := json.Unmarshal(stop, &cfg.StopSequences); err != nil {
			return nil, errors.New("stop: want a string or an array of strings")
		}
	}
	if cfg.MaxTokens == nil && cfg.Temperature == nil && cfg.TopP == nil && cfg.StopSequences == nil {
		return nil, nil
	}
	return cfg, nil
}

// additionalFields passes reasoning_effort on to the families whose model
// cards take it through Converse's additional fields: Kimi and GLM. The
// others' cards give no Converse field for it, so it is dropped; they
// reason at their default effort.
func (b *Backend) additionalFields(req chatRequest) document.Interface {
	if req.ReasoningEffort == "" {
		return nil
	}
	switch b.model.Family() {
	case familyMoonshot, familyZAI:
		return document.NewLazyDocument(map[string]any{"reasoning_effort": req.ReasoningEffort})
	}
	return nil
}

// addCachePoints marks the long prefix that repeats from one request to the
// next for models that take Converse cache points (Anthropic's): the end of
// the system prompt, of the tools, and of the conversation so far. That is
// three of the four a request may have.
func (b *Backend) addCachePoints(in *input) {
	point := types.CachePointBlock{Type: types.CachePointTypeDefault}
	if len(in.system) > 0 {
		in.system = append(in.system, &types.SystemContentBlockMemberCachePoint{Value: point})
	}
	if in.tools != nil && len(in.tools.Tools) > 0 {
		in.tools.Tools = append(in.tools.Tools, &types.ToolMemberCachePoint{Value: point})
	}
	last := &in.messages[len(in.messages)-1]
	last.Content = append(last.Content, &types.ContentBlockMemberCachePoint{Value: point})
}
