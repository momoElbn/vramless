package bedrock

import (
	"context"
	"errors"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
)

func TestNotImplemented(t *testing.T) {
	b := New()
	s, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Body: []byte(`{}`)})
	if s != nil || !errors.Is(err, backend.ErrNotImplemented) {
		t.Errorf("Chat = %v, %v; want nil, ErrNotImplemented", s, err)
	}
	if err := b.Health(context.Background()); !errors.Is(err, backend.ErrNotImplemented) {
		t.Errorf("Health = %v, want ErrNotImplemented", err)
	}
}
