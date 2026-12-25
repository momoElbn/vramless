package live

import (
	"strings"
	"testing"
	"time"
)

func TestReadTurn(t *testing.T) {
	start := time.Unix(0, 0)
	clock := start
	now := func() time.Time { clock = clock.Add(time.Second); return clock }
	sse := `data: {"choices":[{"delta":{"role":"assistant"}}]}
data: {"choices":[{"delta":{"content":"a"}}]}
data: {"choices":[{"delta":{"reasoning":"b"}}]}
data: {"choices":[{"delta":{"content":"c"}}]}
data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":21}}
data: [DONE]
`
	got, err := ReadTurn(strings.NewReader(sse), start, now)
	if err != nil {
		t.Fatal(err)
	}
	want := Turn{PromptTokens: 10, OutputTokens: 21, TTFTS: 2, DecodeTokensPerS: 20.0 / 3, WallS: 5, Text: "ac"}
	if got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	// With the engine's count in every piece: the first holds 6 tokens, and
	// the parser shows nothing of the last 90.
	clock = start
	sse = `data: {"choices":[{"delta":{"role":"assistant"}}],"usage":{"prompt_tokens":10,"completion_tokens":0}}
data: {"choices":[{"delta":{"content":"a"}}],"usage":{"prompt_tokens":10,"completion_tokens":6}}
data: {"choices":[{"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":10,"completion_tokens":96}}
data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":96}}
data: [DONE]
`
	got, err = ReadTurn(strings.NewReader(sse), start, now)
	want = Turn{PromptTokens: 10, OutputTokens: 96, TTFTS: 2, DecodeTokensPerS: 45, WallS: 4, Text: "a"}
	if err != nil || got != want {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
	for name, bad := range map[string]string{
		"empty":    "data: [DONE]\n",
		"no usage": `data: {"choices":[{"delta":{"content":"a"}}]}` + "\n",
		"error":    `data: {"error":{"message":"x"}}` + "\n",
	} {
		if _, err := ReadTurn(strings.NewReader(bad), start, now); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestMetric(t *testing.T) {
	text := "# HELP vllm:x y\nvllm:x{a=\"1\"} 2\nvllm:x{a=\"2\"} 3.5\nvllm:x_total 9\nplain 4\n"
	if v, ok := Metric(text, "vllm:x"); !ok || v != 5.5 {
		t.Errorf("vllm:x = %v %v", v, ok)
	}
	if v, ok := Metric(text, "plain"); !ok || v != 4 {
		t.Errorf("plain = %v %v", v, ok)
	}
	if _, ok := Metric(text, "none"); ok {
		t.Error("none was found")
	}
}
