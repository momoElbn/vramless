package live

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Turn is one streamed answer as this machine saw it: the upload of the
// conversation and the network are in its times, as they are for a person.
type Turn struct {
	PromptTokens int     `json:"prompt_tokens"`
	OutputTokens int     `json:"output_tokens"`
	TTFTS        float64 `json:"ttft_s"`
	// DecodeTokensPerS is the output after the first token over the time from
	// the first token to the last.
	DecodeTokensPerS float64 `json:"decode_tokens_per_s"`
	WallS            float64 `json:"wall_s"`
	// Text is the answer without its reasoning, for the conversation's next
	// request. It isn't kept in the results.
	Text string `json:"-"`
}

// Message is one message of a conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Stream sends one streamed chat request to the agent and times it.
func (s *Stack) Stream(ctx context.Context, messages []Message, maxTokens int) (Turn, error) {
	client, base, err := s.Agent()
	if err != nil {
		return Turn{}, err
	}
	defer client.CloseIdleConnections()
	body, err := json.Marshal(map[string]any{
		"model": s.Model.ID, "messages": messages, "max_tokens": maxTokens,
		"stream": true, "stream_options": map[string]any{"include_usage": true},
	})
	if err != nil {
		return Turn{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Turn{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return Turn{}, fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return Turn{}, fmt.Errorf("request: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return ReadTurn(resp.Body, start, time.Now)
}

// ReadTurn reads an SSE answer sent at start and times it with now.
func ReadTurn(r io.Reader, start time.Time, now func() time.Time) (Turn, error) {
	var t Turn
	var first, last time.Time
	var text strings.Builder
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Text()
		if HasToken(line) {
			last = now()
			if first.IsZero() {
				first = last
			}
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Usage *struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
			} `json:"usage"`
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return t, fmt.Errorf("request: the stream ended in an error: %.300s", chunk.Error)
		}
		for _, c := range chunk.Choices {
			text.WriteString(c.Delta.Content)
		}
		if chunk.Usage != nil {
			t.PromptTokens, t.OutputTokens = chunk.Usage.Prompt, chunk.Usage.Completion
		}
	}
	if err := sc.Err(); err != nil {
		return t, fmt.Errorf("request: %w", err)
	}
	if first.IsZero() {
		return t, errors.New("request: the stream ended without a token")
	}
	if t.OutputTokens == 0 {
		return t, errors.New("request: the stream ended without its usage")
	}
	t.Text = text.String()
	t.TTFTS = first.Sub(start).Seconds()
	t.WallS = last.Sub(start).Seconds()
	if d := last.Sub(first).Seconds(); d > 0 {
		t.DecodeTokensPerS = float64(t.OutputTokens-1) / d
	}
	return t, nil
}

// Metrics reads the agent's metrics, the engine's among them.
func (s *Stack) Metrics(ctx context.Context) (string, error) {
	client, base, err := s.Agent()
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/v1")+"/agent/metrics", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("metrics: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", fmt.Errorf("metrics: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("metrics: %s", resp.Status)
	}
	return string(data), nil
}

// Metric sums a series over its labels in Prometheus text; ok is false when
// the text has none.
func Metric(text, name string) (sum float64, ok bool) {
	for line := range strings.Lines(text) {
		rest, found := strings.CutPrefix(strings.TrimSpace(line), name)
		if !found || rest == "" || (rest[0] != '{' && rest[0] != ' ') {
			continue
		}
		fields := strings.Fields(rest[strings.LastIndex(rest, "}")+1:])
		if len(fields) == 0 {
			continue
		}
		if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
			sum, ok = sum+v, true
		}
	}
	return sum, ok
}
