package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
)

const (
	// logSince is how far back the instance's logs are shown.
	logSince = time.Hour
	// gatewayTail is how much of the end of the gateway's log is shown.
	gatewayTail = 64 << 10
)

func newLogsCmd(env cloudEnv) *cobra.Command {
	var stack string
	var follow bool
	var since time.Duration
	cmd := &cobra.Command{
		Use:    "logs",
		Short:  "Show the gateway's and the instance's logs",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runLogs(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr(), env, stack, since, follow)
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "stack to show (default VRAMLESS_STACK, else dev)")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines until Ctrl-C")
	cmd.Flags().DurationVar(&since, "since", logSince, "how far back to show the instance's logs")
	return cmd
}

// tail prints what was appended to path after offset, or only the last
// gatewayTail bytes of it on the first call (offset < 0), and returns the new
// offset.
func tail(out io.Writer, path string, offset int64) (int64, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return offset, nil
	}
	if err != nil {
		return offset, err
	}
	defer f.Close()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return offset, err
	}
	first := offset < 0
	switch {
	case first:
		offset = max(size-gatewayTail, 0)
	case size < offset: // truncated
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return offset, err
	}
	next := offset + int64(len(data))
	if first && offset > 0 { // don't start in the middle of a line
		_, rest, _ := strings.Cut(string(data), "\n")
		data = []byte(rest)
	}
	_, err = out.Write(data)
	return next, err
}

// instanceLogs prints the events of the stack's log group from start on, and
// returns where to go on from. seen holds the events already printed at the
// newest millisecond.
func instanceLogs(ctx context.Context, out io.Writer, c awsx.Logs, group string, start int64, seen map[string]bool) (int64, error) {
	in := &cloudwatchlogs.FilterLogEventsInput{LogGroupName: aws.String(group), StartTime: aws.Int64(start)}
	var events []cwtypes.FilteredLogEvent
	for {
		res, err := c.FilterLogEvents(ctx, in)
		if err != nil {
			return start, fmt.Errorf("read %s: %w", group, err)
		}
		events = append(events, res.Events...)
		if res.NextToken == nil {
			break
		}
		in.NextToken = res.NextToken
	}
	slices.SortStableFunc(events, func(a, b cwtypes.FilteredLogEvent) int {
		return int(aws.ToInt64(a.Timestamp) - aws.ToInt64(b.Timestamp))
	})
	for _, e := range events {
		id, at := aws.ToString(e.EventId), aws.ToInt64(e.Timestamp)
		if seen[id] {
			continue
		}
		if at > start {
			start = at
			clear(seen)
		}
		seen[id] = true
		fmt.Fprintf(out, "%s %s %s\n", time.UnixMilli(at).UTC().Format("15:04:05"),
			aws.ToString(e.LogStreamName), strings.TrimRight(aws.ToString(e.Message), "\n"))
	}
	return start, nil
}

func runLogs(ctx context.Context, out, errOut io.Writer, env cloudEnv, flag string, since time.Duration, follow bool) error {
	env.timing = env.timing.withDefaults()
	r, err := env.loadStack(flag)
	if err != nil {
		return err
	}
	group := awsx.GroupName(r.name)
	fmt.Fprintf(out, "== gateway (%s)\n", gatewayLog(r.dir))
	offset, err := tail(out, gatewayLog(r.dir), -1)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "\n== instance (CloudWatch log group %s, last %s)\n", group, since)
	clients, err := env.aws(ctx, r.stack.Region)
	if err != nil {
		return err
	}
	start := env.now().Add(-since).UnixMilli()
	seen := map[string]bool{}
	if start, err = instanceLogs(ctx, out, clients.Logs, group, start, seen); err != nil {
		if !follow {
			return err
		}
		fmt.Fprintf(errOut, "warning: %v\n", err)
	}
	if !follow {
		return nil
	}
	for {
		if err := sleep(ctx, env.timing.step); err != nil {
			return nil // Ctrl-C
		}
		if offset, err = tail(out, gatewayLog(r.dir), max(offset, 0)); err != nil {
			return err
		}
		if start, err = instanceLogs(ctx, out, clients.Logs, group, start, seen); err != nil && ctx.Err() == nil {
			fmt.Fprintf(errOut, "warning: %v\n", err)
		}
	}
}
