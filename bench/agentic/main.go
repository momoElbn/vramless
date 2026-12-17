// Command agentic replays coding-agent sessions against a frontier model on
// Bedrock, through Vramless's own Bedrock adapter, to see whether an account's
// limits let the model serve as the fallback (PLAN.md, Phase 10A).
//
// Each session is the same small task: a test fails in a made-up Go project
// and the model must find the bug with tools (list, read, grep, edit, bash),
// fix it and run the tests. Tool calls are answered from memory. Every turn
// sends the whole conversation again, as opencode does, so the context grows.
// Requests stream, with the tool definitions, a system prompt padded to
// -pad tokens and -max-tokens as the output limit.
//
// The SDK's own retries are off. A throttled request (429) is retried here
// after a backoff (2, 4, 8, 16, 30, 30 … s, or the Retry-After the answer
// gives) until -max-wait has passed, which is about how long the gateway
// lets a refused fallback rest. Every attempt is recorded.
//
// With -pool, a throttled request goes straight to the next inference
// profile of the pool (another geography or another model), and backs off
// only once every profile has refused it since the last answer. A session
// stays on the profile that last answered. -parallel runs that many
// sessions at once, as a team sharing one account would.
//
// Each call is billed by Bedrock: a session is a few dozen thousand input
// tokens. The result goes to -out as JSON; nothing is written to
// bench/results/ by the command itself.
//
//	go run ./bench/agentic -model kimi-k3.1 -profile us.moonshotai.kimi-k3.1 -sessions 2 -out /tmp/k.json
//	go run ./bench/agentic -bedrock-id anthropic.claude-sonnet-4-6 -name "Claude Sonnet 4.6" \
//	    -profile global.anthropic.claude-sonnet-4-6 -cache-points -out /tmp/s.json
//	go run ./bench/agentic -pool kimi-k3.1@us.moonshotai.kimi-k3.1,kimi-k3.1@global.moonshotai.kimi-k3.1 \
//	    -parallel 3 -out /tmp/p.json
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/bedrock"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

// Result is one run: the settings, then each session.
type Result struct {
	Model     string    `json:"model,omitempty"`
	ModelID   string    `json:"bedrock_model_id,omitempty"`
	Profile   string    `json:"profile,omitempty"`
	Pool      []string  `json:"pool,omitempty"` // model@profile, in order
	Parallel  int       `json:"parallel"`
	Region    string    `json:"region"`
	MaxTokens int       `json:"max_tokens"`
	Pad       int       `json:"system_prompt_pad_tokens"`
	MaxWait   string    `json:"max_wait"`
	Pace      string    `json:"pace"`
	Sessions  []Session `json:"sessions"`
}

// Session is one agent session.
type Session struct {
	Start  string `json:"start"` // UTC
	Turns  int    `json:"turns"`
	Solved bool   `json:"solved"` // the fix is in and the model stopped calling tools
	// Ended says why the session stopped: done, turn_limit, gave_up (a
	// request was still throttled after max_wait) or error.
	Ended  string  `json:"ended"`
	WallS  float64 `json:"wall_s"`
	Calls  []Call  `json:"calls"`
	InTok  int     `json:"input_tokens"`
	OutTok int     `json:"output_tokens"`
}

// Call is one turn's request, with all its attempts.
type Call struct {
	At        string   `json:"at"` // UTC, first attempt
	Attempts  int      `json:"attempts"`
	Throttled int      `json:"throttled"`         // attempts answered 429, before or during the stream
	WaitS     float64  `json:"wait_s"`            // time spent backing off
	Status    string   `json:"status"`            // ok, throttled (gave up) or error
	Profile   string   `json:"profile,omitempty"` // with -pool: model@profile that answered
	Refused   []string `json:"refused,omitempty"` // with -pool: model@profile that throttled it, in order
	Error     string   `json:"error,omitempty"`
	TTFBS     float64  `json:"ttfb_s,omitempty"`  // last attempt, to the first event
	TotalS    float64  `json:"total_s,omitempty"` // last attempt, to the end
	InTok     int      `json:"input_tokens,omitempty"`
	OutTok    int      `json:"output_tokens,omitempty"`
	Finish    string   `json:"finish_reason,omitempty"`
	Tools     []string `json:"tools,omitempty"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "agentic:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		name       = flag.String("model", "", "a fallback of the catalog, such as kimi-k3.1")
		bedrockID  = flag.String("bedrock-id", "", "a Bedrock model ID, for a model the catalog doesn't have")
		title      = flag.String("name", "", "the model's name, with -bedrock-id")
		cachePts   = flag.Bool("cache-points", false, "send Converse cache points, with -bedrock-id")
		profile    = flag.String("profile", "", "the inference profile to call (required without -pool)")
		poolSpec   = flag.String("pool", "", "comma-separated model@profile[@region], where model is a catalog fallback or a Bedrock model ID, profile an inference profile or a model ID called on demand, and region the Bedrock Region to call (default -region)")
		parallel   = flag.Int("parallel", 1, "sessions at once")
		region     = flag.String("region", "ca-central-1", "the stack's region")
		sessions   = flag.Int("sessions", 1, "sessions one after the other, for each of -parallel")
		turns      = flag.Int("turns", 12, "the most turns in a session")
		maxTokens  = flag.Int("max-tokens", 4096, "max_tokens of each request")
		pad        = flag.Int("pad", 8000, "pad the system prompt to about this many tokens")
		maxWait    = flag.Duration("max-wait", 2*time.Minute, "give a throttled request up after backing off this long")
		pace       = flag.Duration("pace", time.Second, "pause between turns, for the agent's own work")
		gap        = flag.Duration("gap", 30*time.Second, "pause between sessions")
		out        = flag.String("out", "", "write the result here (required)")
		maxRetries = flag.Int("max-attempts", 50, "the most attempts for one request")
	)
	flag.Parse()
	if (*profile == "" && *poolSpec == "") || *out == "" {
		return errors.New("-profile or -pool, and -out, are required")
	}
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(*region), config.WithRetryMaxAttempts(1))
	if err != nil {
		return fmt.Errorf("AWS configuration: %w", err)
	}
	client := bedrockruntime.NewFromConfig(cfg)
	res := Result{Region: *region, MaxTokens: *maxTokens, Pad: *pad, MaxWait: maxWait.String(), Pace: pace.String(), Parallel: *parallel}
	var pool []route
	if *poolSpec == "" {
		model, err := pickModel(*name, *bedrockID, *title, *cachePts)
		if err != nil {
			return err
		}
		r, err := newRoute(client, model, *profile)
		if err != nil {
			return err
		}
		pool = []route{r}
		res.Model, res.ModelID, res.Profile = model.Name, model.BedrockModelID, *profile
	} else {
		for _, spec := range strings.Split(*poolSpec, ",") {
			parts := strings.Split(strings.TrimSpace(spec), "@")
			if len(parts) < 2 || len(parts) > 3 {
				return fmt.Errorf("-pool %q: want model@profile[@region]", spec)
			}
			m, prof := parts[0], parts[1]
			c := client
			if len(parts) == 3 && parts[2] != *region {
				rc, err := config.LoadDefaultConfig(ctx, config.WithRegion(parts[2]), config.WithRetryMaxAttempts(1))
				if err != nil {
					return fmt.Errorf("AWS configuration: %w", err)
				}
				c = bedrockruntime.NewFromConfig(rc)
			}
			var model catalog.Fallback
			if strings.Contains(m, ".") {
				model, err = pickModel("", m, m, strings.HasPrefix(m, "anthropic."))
			} else {
				model, err = pickModel(m, "", "", false)
			}
			if err != nil {
				return err
			}
			r, err := newRoute(c, model, prof)
			if err != nil {
				return err
			}
			r.name = strings.Join(parts, "@")
			pool = append(pool, r)
			res.Pool = append(res.Pool, r.name)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	for w := range max(*parallel, 1) {
		wg.Go(func() {
			p := player{pool: pool, sleep: time.Sleep, now: time.Now, maxWait: *maxWait, maxAttempts: *maxRetries}
			for i := range *sessions {
				if i > 0 {
					time.Sleep(*gap)
				}
				s := p.session(ctx, *turns, *maxTokens, *pad, *pace)
				mu.Lock()
				fmt.Fprintf(os.Stderr, "worker %d session %d: %s after %d turns, solved %v, %.0f s\n", w+1, i+1, s.Ended, s.Turns, s.Solved, s.WallS)
				res.Sessions = append(res.Sessions, s)
				if err := write(*out, res); err != nil && firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return firstErr
}

// route is one inference profile of the pool.
type route struct {
	name string
	chat func(context.Context, *backend.Request) (backend.Stream, error)
}

func newRoute(client bedrock.Client, model catalog.Fallback, profile string) (route, error) {
	b, err := bedrock.New(bedrock.Config{Client: client, Model: model, ProfileID: profile, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return route{}, err
	}
	return route{name: cmp.Or(model.BedrockModelID, model.Name) + "@" + profile, chat: b.Chat}, nil
}

func pickModel(name, bedrockID, title string, cachePoints bool) (catalog.Fallback, error) {
	if bedrockID != "" {
		if title == "" {
			title = bedrockID
		}
		return catalog.Fallback{Name: title, BedrockModelID: bedrockID, CachePoints: cachePoints}, nil
	}
	cat, err := models.Load()
	if err != nil {
		return catalog.Fallback{}, err
	}
	f, ok := cat.Fallbacks[name]
	if !ok || !f.OnBedrock() {
		return catalog.Fallback{}, fmt.Errorf("-model %q: not a Bedrock fallback of the catalog", name)
	}
	return f, nil
}

func write(path string, res Result) error {
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return fmt.Errorf("result: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("result: %w", err)
	}
	return nil
}

// player runs sessions.
type player struct {
	pool        []route
	cur         int // the route that last answered
	sleep       func(time.Duration)
	now         func() time.Time
	maxWait     time.Duration
	maxAttempts int
}

type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (p *player) session(ctx context.Context, turns, maxTokens, pad int, pace time.Duration) Session {
	start := p.now()
	s := Session{Start: start.UTC().Format(time.RFC3339), Ended: "turn_limit"}
	r := newRepo()
	msgs := []message{{Role: "system", Content: systemPrompt(pad)}, {Role: "user", Content: task}}
	for range turns {
		if s.Turns > 0 {
			p.sleep(pace)
		}
		s.Turns++
		call, reply := p.call(ctx, msgs, maxTokens)
		s.Calls = append(s.Calls, call)
		s.InTok += call.InTok
		s.OutTok += call.OutTok
		if call.Status != "ok" {
			s.Ended = map[string]string{"throttled": "gave_up"}[call.Status]
			if s.Ended == "" {
				s.Ended = "error"
			}
			break
		}
		msgs = append(msgs, reply)
		if len(reply.ToolCalls) == 0 {
			s.Ended, s.Solved = "done", r.fixed()
			break
		}
		for _, tc := range reply.ToolCalls {
			msgs = append(msgs, message{Role: "tool", ToolCallID: tc.ID, Content: r.run(tc.Function.Name, tc.Function.Arguments)})
		}
	}
	s.WallS = round(p.now().Sub(start).Seconds())
	return s
}

// call sends one turn, backing off while it is throttled.
func (p *player) call(ctx context.Context, msgs []message, maxTokens int) (Call, message) {
	body, err := json.Marshal(map[string]any{
		"model": "frontier", "messages": msgs, "tools": tools, "tool_choice": "auto",
		"max_tokens": maxTokens, "stream": true, "stream_options": map[string]bool{"include_usage": true},
	})
	c := Call{At: p.now().UTC().Format("15:04:05")}
	if err != nil {
		c.Status, c.Error = "error", err.Error()
		return c, message{}
	}
	var waited time.Duration
	refusedSince := 0 // routes that refused since the last backoff
	for {
		c.Attempts++
		t0 := p.now()
		r := p.pool[p.cur]
		reply, ttfb, err := p.attempt(ctx, r.chat, body, &c)
		if err == nil {
			c.Status, c.TTFBS, c.TotalS = "ok", round(ttfb.Seconds()), round(p.now().Sub(t0).Seconds())
			c.WaitS = round(waited.Seconds())
			if len(p.pool) > 1 {
				c.Profile = r.name
			}
			return c, reply
		}
		after, throttled := retryable(err)
		if !throttled {
			c.Status, c.Error, c.WaitS = "error", redact(err.Error()), round(waited.Seconds())
			return c, message{}
		}
		c.Throttled++
		if len(p.pool) > 1 {
			c.Refused = append(c.Refused, r.name)
			p.cur = (p.cur + 1) % len(p.pool)
			if refusedSince++; refusedSince < len(p.pool) {
				continue
			}
		}
		refusedSince = 0
		if after <= 0 {
			after = backoff(c.Throttled / len(p.pool))
		}
		if waited+after > p.maxWait || c.Attempts >= p.maxAttempts {
			c.Status, c.Error, c.WaitS = "throttled", redact(err.Error()), round(waited.Seconds())
			return c, message{}
		}
		p.sleep(after)
		waited += after
	}
}

// attempt sends the request once and reads the whole stream.
func (p *player) attempt(ctx context.Context, chat func(context.Context, *backend.Request) (backend.Stream, error), body []byte, c *Call) (message, time.Duration, error) {
	t0 := p.now()
	st, err := chat(ctx, &backend.Request{Path: backend.PathChatCompletions, Model: "frontier", Stream: true, Body: body})
	if err != nil {
		return message{}, 0, err
	}
	defer st.Close()
	var (
		ttfb  time.Duration
		reply = message{Role: "assistant"}
		calls = map[int]*toolCall{}
		order []int
		text  strings.Builder
		done  bool
	)
	for {
		ev, err := st.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return message{}, 0, err
		}
		if ttfb == 0 {
			ttfb = p.now().Sub(t0)
		}
		data, ok := strings.CutPrefix(strings.TrimSpace(string(ev)), "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				Finish *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				Prompt     int `json:"prompt_tokens"`
				Completion int `json:"completion_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return message{}, 0, fmt.Errorf("a chunk isn't JSON: %w", err)
		}
		if chunk.Error != nil {
			return message{}, 0, fmt.Errorf("stream error %s: %s", chunk.Error.Code, chunk.Error.Message)
		}
		if chunk.Usage != nil {
			c.InTok, c.OutTok = chunk.Usage.Prompt, chunk.Usage.Completion
		}
		for _, ch := range chunk.Choices {
			text.WriteString(ch.Delta.Content)
			for _, d := range ch.Delta.ToolCalls {
				tc, ok := calls[d.Index]
				if !ok {
					tc = &toolCall{Type: "function"}
					calls[d.Index] = tc
					order = append(order, d.Index)
				}
				if d.ID != "" {
					tc.ID = d.ID
				}
				tc.Function.Name += d.Function.Name
				tc.Function.Arguments += d.Function.Arguments
			}
			if ch.Finish != nil {
				c.Finish = *ch.Finish
			}
		}
	}
	if !done {
		return message{}, 0, errors.New("the stream ended before [DONE]")
	}
	reply.Content = text.String()
	c.Tools = c.Tools[:0]
	for _, i := range order {
		reply.ToolCalls = append(reply.ToolCalls, *calls[i])
		c.Tools = append(c.Tools, calls[i].Function.Name)
	}
	return reply, ttfb, nil
}

// retryable says whether err is a throttle, and how long the answer asked to
// wait.
func retryable(err error) (time.Duration, bool) {
	var he *backend.HTTPError
	if errors.As(err, &he) {
		if he.StatusCode != http.StatusTooManyRequests {
			return 0, false
		}
		if s, err := strconv.Atoi(strings.TrimSpace(he.RetryAfter)); err == nil && s > 0 {
			return time.Duration(s) * time.Second, true
		}
		return 0, true
	}
	msg := strings.ToLower(err.Error())
	return 0, strings.Contains(msg, "throttl") || strings.Contains(msg, "too many")
}

// backoff is the wait before the nth retry: 2, 4, 8, 16, then 30 s.
func backoff(n int) time.Duration {
	if n >= 5 {
		return 30 * time.Second
	}
	return time.Duration(1<<n) * time.Second
}

var accountID = regexp.MustCompile(`\b\d{12}\b`)

// redact keeps an error short and without the account's ID.
func redact(s string) string {
	s = accountID.ReplaceAllString(s, "<account>")
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func round(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
