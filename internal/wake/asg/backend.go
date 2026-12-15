package asg

import (
	"context"
	"errors"
	"sync"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/vllm"
)

// errNoInstance is what a request gets when no instance was ever ready.
var errNoInstance = errors.New("the GPU has no address yet")

// Backend returns a backend that sends each request to the instance that is
// ready now, with key as the bearer key. A request that fails makes the source
// look again.
func (s *Source) Backend(key string) backend.Backend { return &follower{source: s, key: key} }

type follower struct {
	source *Source
	key    string

	mu        sync.Mutex
	url, cert string
	current   *vllm.Backend
}

// target returns the vllm backend of the current endpoint.
func (f *follower) target() (*vllm.Backend, error) {
	url, cert, ok := f.source.Endpoint()
	if !ok {
		return nil, errNoInstance
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.current != nil && url == f.url && cert == f.cert {
		return f.current, nil
	}
	b, err := vllm.New(vllm.Config{BaseURL: url, APIKey: f.key, CertSHA256: cert})
	if err != nil {
		return nil, err
	}
	f.url, f.cert, f.current = url, cert, b
	return b, nil
}

// Chat implements backend.Backend.
func (f *follower) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	b, err := f.target()
	if err != nil {
		f.source.Kick()
		return nil, err
	}
	st, err := b.Chat(ctx, req)
	if err != nil && ctx.Err() == nil {
		f.source.Kick() // the instance may be gone, or draining
	}
	return st, err
}

// Health implements backend.Backend.
func (f *follower) Health(ctx context.Context) error {
	b, err := f.target()
	if err != nil {
		return err
	}
	return b.Health(ctx)
}
