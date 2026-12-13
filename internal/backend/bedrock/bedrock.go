// Package bedrock will be the Backend for the Amazon Bedrock fallback:
// Claude Sonnet 5.5 through the Converse API (PLAN.md, Phase 10). Until then
// every call fails with backend.ErrNotImplemented.
package bedrock

import (
	"context"
	"fmt"

	"github.com/momoElbn/vramless/internal/backend"
)

// Backend is the Bedrock fallback.
type Backend struct{}

var _ backend.Backend = (*Backend)(nil)

// New returns the Bedrock backend.
func New() *Backend { return &Backend{} }

// Chat fails with backend.ErrNotImplemented.
func (*Backend) Chat(context.Context, *backend.Request) (backend.Stream, error) {
	return nil, fmt.Errorf("bedrock fallback: %w", backend.ErrNotImplemented)
}

// Health fails with backend.ErrNotImplemented.
func (*Backend) Health(context.Context) error {
	return fmt.Errorf("bedrock fallback: %w", backend.ErrNotImplemented)
}
