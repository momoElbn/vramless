// Command vramless is the Vramless CLI. It also runs the local gateway
// (`vramless serve`).
package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/models"
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "vramless:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "vramless",
		Short:         "Run open coding models on a scale-to-zero GPU in your own AWS account",
		Version:       version.Get().String(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newVersionCmd(), newModelsCmd(models.Load), newServeCmd(models.Load, new(net.ListenConfig).Listen),
		newCostCmd(models.Load, time.Now), newOpencodeCmd(models.Load, realOpencodeEnv()))
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "vramless", version.Get())
			return err
		},
	}
}
