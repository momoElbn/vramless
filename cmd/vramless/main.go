// Command vramless is the Vramless CLI. It also runs the local gateway
// (`vramless serve`).
package main

import (
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/models"
)

func main() {
	err := newRootCmd().Execute()
	ui.RestoreConsole() // on Windows: the console as it was
	if err != nil {
		fmt.Fprintln(os.Stderr, "vramless:", err)
		os.Exit(1)
	}
}

const rootLong = `Run open coding models on a scale-to-zero GPU in your own AWS account.

These are the four commands for every day. "vramless help --all" lists the
others, which are for scripts and for looking under the hood.`

func newRootCmd() *cobra.Command { return buildRoot(models.Load, realCloudEnv()) }

// buildRoot is newRootCmd with the catalog and the environment given, which
// the tests change.
func buildRoot(load catalogLoader, env cloudEnv) *cobra.Command {
	// The commands are listed in the order a person uses them.
	cobra.EnableCommandSorting = false
	root := &cobra.Command{
		Use:           "vramless",
		Short:         "Run open coding models on a scale-to-zero GPU in your own AWS account",
		Long:          rootLong,
		Version:       version.Get().String(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runBare(cmd.Root(), cmd.OutOrStdout(), env)
		},
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.SetHelpCommand(newHelpCmd(root))
	// Cobra lists a command named help even when it is hidden: only the four
	// everyday commands belong in --help.
	root.SetUsageTemplate(strings.ReplaceAll(root.UsageTemplate(), `(or .IsAvailableCommand (eq .Name "help"))`, `.IsAvailableCommand`))

	everyday := []*cobra.Command{newInitCmd(load, env), newUpCmd(load, env), newDownCmd(env), newStatusCmd(load, env)}
	others := []*cobra.Command{
		newLogsCmd(env), newServeCmd(load, new(net.ListenConfig).Listen, env), newModelsCmd(load, scoreLoaders{capability: results.NewestCapability, aa: results.NewestFrontier, coding: results.NewestCoding}, env),
		newCostCmd(load, time.Now, env.frontier.openRouter, env), newOpencodeCmd(load, env.opencodeEnv), newVersionCmd(), newNotifyTestCmd(env), newTeamCmd(env),
	}
	for _, c := range others {
		c.Hidden = true
	}
	root.AddCommand(everyday...)
	root.AddCommand(others...)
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
