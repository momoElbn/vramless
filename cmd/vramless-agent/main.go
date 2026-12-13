// Command vramless-agent runs on the GPU instance next to vLLM. For now it
// only prints its version; the agent itself is built in Phase 7.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/momoElbn/vramless/internal/version"
)

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "vramless-agent:", err)
		os.Exit(1)
	}
}

func run(w io.Writer) error {
	_, err := fmt.Fprintln(w, "vramless-agent", version.Get())
	return err
}
