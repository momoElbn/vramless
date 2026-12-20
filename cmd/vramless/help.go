package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/version"
)

// newHelpCmd is `vramless help [command]`, which also takes --all: every
// command, the hidden ones too.
func newHelpCmd(root *cobra.Command) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use: "help [command]",
		// Four commands only in --help: this one is found by name and by the
		// bare screen's "More" line.
		Hidden: true,
		Short:  "Help about a command; --all lists every command",
		RunE: func(cmd *cobra.Command, args []string) error {
			if all {
				return writeAllCommands(cmd.OutOrStdout(), root)
			}
			target, rest, err := root.Find(args)
			if target == nil || err != nil || len(rest) > 0 {
				return fmt.Errorf("unknown help topic %q: run `vramless help --all` to list the commands", strings.Join(args, " "))
			}
			return target.Help()
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "list every command, the hidden ones too")
	return cmd
}

// writeAllCommands lists the everyday commands and then the others.
func writeAllCommands(out io.Writer, root *cobra.Command) error {
	var everyday, others []*cobra.Command
	for _, c := range root.Commands() {
		switch {
		case c.Name() == "help" || c.Name() == "completion":
		case c.Hidden:
			others = append(others, c)
		default:
			everyday = append(everyday, c)
		}
	}
	slices.SortFunc(others, func(a, b *cobra.Command) int { return strings.Compare(a.Name(), b.Name()) })
	// One column for both lists, as wide as the longest name.
	width := 0
	for _, c := range slices.Concat(everyday, others) {
		width = max(width, len(c.Name()))
	}
	write := func(title string, cmds []*cobra.Command) {
		fmt.Fprintln(out, title)
		for _, c := range cmds {
			fmt.Fprintf(out, "  %-*s %s\n", width, c.Name(), c.Short)
		}
	}
	write("Every day:", everyday)
	fmt.Fprintln(out)
	write("The rest, for scripts and for looking under the hood:", others)
	fmt.Fprintln(out, "\nRun `vramless help <command>` for what a command takes.")
	return nil
}

// runBare is `vramless` alone: the headline, the everyday commands and the
// next step to take.
func runBare(root *cobra.Command, out io.Writer, env cloudEnv) error {
	u := env.output(out)
	u.Headline(version.Get().Short())
	fmt.Fprintln(out, "Everyday commands:")
	for _, c := range root.Commands() {
		if !c.Hidden && c.Name() != "help" && c.Name() != "completion" {
			fmt.Fprintf(out, "  vramless %-7s %s\n", c.Name(), c.Short)
		}
	}
	step, why := nextStep(env)
	fmt.Fprintf(out, "\nNext: %s   (%s)\n", u.Accent(step), why)
	fmt.Fprintln(out, "More: vramless help --all")
	return nil
}

// nextStep says what to do now, from what is on this machine: no config yet,
// a config but no stack, or a stack.
func nextStep(env cloudEnv) (command, why string) {
	path, err := config.DefaultPath()
	if err == nil {
		_, err = os.Stat(path)
	}
	if err != nil {
		return "vramless init", "check your AWS account and choose your settings, once"
	}
	home, err := env.home()
	if err != nil {
		return "vramless up", "start a coding session"
	}
	if _, deployed, err := tf.Deployed(tf.StackDir(home, env.stackName(""))); err == nil && deployed {
		return "vramless up", "start a coding session; `vramless status` shows what is running"
	}
	return "vramless up", "create the stack in your AWS account and start a coding session"
}
