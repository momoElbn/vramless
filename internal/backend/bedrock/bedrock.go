// Package bedrock is the Backend for the frontier models on Amazon Bedrock
// (PLAN.md, Phase 10; docs/decisions.md, D19): it answers OpenAI-compatible chat
// requests through the Converse API, which every model of the Frontier box
// supports, translating messages, tools and streaming both ways.
//
// How each model family's tool choice and reasoning come through Converse,
// and what the adapter does with them, is in convert.go (toolChoice,
// additionalFields) and stream.go.
package bedrock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/catalog"
)

// Client is the part of the Bedrock runtime client the backend uses;
// *bedrockruntime.Client has it.
type Client interface {
	Converse(context.Context, *bedrockruntime.ConverseInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
	ConverseStream(context.Context, *bedrockruntime.ConverseStreamInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error)
}

// Config is what the backend needs.
type Config struct {
	// Client calls Bedrock in the stack's region. Required.
	Client Client
	// Model is the frontier model, from the catalog. Required.
	Model catalog.Fallback
	// ProfileID is the inference profile the stack's routing picked, such
	// as us.moonshotai.kimi-k3.1, or the model ID of a model called on
	// demand. Required.
	ProfileID string
	// Region, when set, is the Bedrock Region to call instead of the
	// client's: the Region of a model called on demand outside the stack's.
	Region string
	// Credentials, when set, are what Health checks. Nil skips the check.
	Credentials aws.CredentialsProvider
	// Logger gets what the adapter drops or changes. Nil means
	// slog.Default().
	Logger *slog.Logger
}

// Backend answers chat requests from a frontier model on Bedrock.
type Backend struct {
	client  Client
	model   catalog.Fallback
	profile string
	region  string
	creds   aws.CredentialsProvider
	log     *slog.Logger
}

var _ backend.Backend = (*Backend)(nil)

// New returns the backend.
func New(cfg Config) (*Backend, error) {
	switch {
	case cfg.Client == nil:
		return nil, errors.New("bedrock: no client")
	case cfg.ProfileID == "":
		return nil, errors.New("bedrock: no inference profile")
	case cfg.Model.BedrockModelID == "":
		return nil, errors.New("bedrock: no model")
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Backend{client: cfg.Client, model: cfg.Model, profile: cfg.ProfileID, region: cfg.Region, creds: cfg.Credentials, log: log}, nil
}

// opts are the per-call options: one attempt, since the gateway's pool
// moves a refused request on to the next model and retries itself (D22),
// and the Region, when the model is called outside the client's.
func (b *Backend) opts() []func(*bedrockruntime.Options) {
	return []func(*bedrockruntime.Options){func(o *bedrockruntime.Options) {
		o.RetryMaxAttempts = 1
		if b.region != "" {
			o.Region = b.region
		}
	}}
}

// Chat sends a /chat/completions request through Converse, or ConverseStream
// when it streams. /completions isn't served: Converse has no plain-text
// completion, and opencode doesn't use it.
func (b *Backend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	if req.Path != backend.PathChatCompletions {
		return nil, &backend.HTTPError{StatusCode: 400, Body: openAIError(
			"the frontier model on Bedrock serves only /v1/chat/completions", "invalid_request_error", "unsupported_path")}
	}
	in, err := b.convert(req.Body)
	if err != nil {
		return nil, &backend.HTTPError{StatusCode: 400, Body: openAIError(err.Error(), "invalid_request_error", "invalid_request")}
	}
	model := req.Model
	if !req.Stream {
		out, err := b.client.Converse(ctx, in.converse(), b.opts()...)
		if err != nil {
			return nil, apiError(err)
		}
		body, err := completion(out, model)
		if err != nil {
			return nil, fmt.Errorf("bedrock: %w", err)
		}
		return &bodyStream{body: body}, nil
	}
	out, err := b.client.ConverseStream(ctx, in.converseStream(), b.opts()...)
	if err != nil {
		return nil, apiError(err)
	}
	return newEventStream(out.GetStream(), model), nil
}

// Health checks that credentials can be had. It makes no Bedrock call:
// every call is billed.
func (b *Backend) Health(ctx context.Context) error {
	if b.creds == nil {
		return nil
	}
	if _, err := b.creds.Retrieve(ctx); err != nil {
		return fmt.Errorf("bedrock: AWS credentials: %w", err)
	}
	return nil
}

// bodyStream is a non-streamed answer: one JSON body.
type bodyStream struct {
	body []byte
	done bool
}

func (s *bodyStream) ContentType() string { return "application/json" }

func (s *bodyStream) Next() ([]byte, error) {
	if s.done {
		return nil, ioEOF
	}
	s.done = true
	return s.body, nil
}

func (s *bodyStream) Close() error { return nil }
