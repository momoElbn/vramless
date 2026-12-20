package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/notify"
)

// newNotifyTestCmd is `vramless notify-test`: it shows the two notifications
// the gateway sends, so the desktop side can be checked without AWS or a GPU.
func newNotifyTestCmd(env cloudEnv) *cobra.Command {
	return &cobra.Command{
		Use:    "notify-test",
		Short:  "Show the gateway's two desktop notifications",
		Hidden: true,
		Args:   cobra.NoArgs,
		Long: `Shows the notification the gateway sends when the GPU is ready and the one it
sends when AWS reclaims the GPU, the way the gateway shows them. On macOS the
first one makes macOS ask whether Vramless may send notifications: allow it,
or turn it on later in System Settings > Notifications. On Linux it needs
notify-send (libnotify). Nothing is created or changed in AWS.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			n := notify.New(env.goos, env.notifyRun)
			out := cmd.OutOrStdout()
			failed := false
			for _, m := range []struct{ name, title, body string }{
				{"GPU ready", notify.GPUReadyTitle, notify.GPUReadyMessage},
				{"AWS reclaimed the GPU", notify.ReclaimedTitle, notify.ReclaimedBody("Amazon Bedrock")},
			} {
				fmt.Fprintf(out, "Showing %q ... ", m.name)
				err := n.Notify(context.Background(), m.title, m.body)
				switch {
				case err == nil:
					fmt.Fprintln(out, "sent")
				case errors.Is(err, notify.ErrUnavailable):
					fmt.Fprintln(out, "this system can't show desktop notifications (on Linux, install notify-send)")
					failed = true
				default:
					fmt.Fprintln(out, "failed:", err)
					failed = true
				}
			}
			if failed {
				return errors.New("a notification was not shown")
			}
			fmt.Fprintln(out, "Both were handed to the desktop. If you saw no banner, check Do Not Disturb and System Settings > Notifications.")
			return nil
		},
	}
}
