// Package models embeds the model catalog, catalog.yaml, in the binaries.
package models

import (
	_ "embed"
	"fmt"

	"github.com/momoElbn/vramless/internal/catalog"
)

//go:embed catalog.yaml
var catalogYAML []byte

// Load parses and validates the embedded catalog. It skips the check that a
// stable model has a passing eval result, because installed binaries don't
// carry evals/; this package's tests run it against the repository instead.
func Load() (*catalog.Catalog, error) {
	c, err := catalog.Parse(catalogYAML)
	if err != nil {
		return nil, fmt.Errorf("embedded catalog: %w", err)
	}
	if err := c.Validate(nil, ""); err != nil {
		return nil, fmt.Errorf("embedded catalog: %w", err)
	}
	return c, nil
}
