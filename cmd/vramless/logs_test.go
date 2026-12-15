package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/smithy-go"
)

// missingGroup is the error CloudWatch Logs gives for a group that doesn't
// exist; each call has its own request ID.
func missingGroup(n int) error {
	return fmt.Errorf("operation error CloudWatch Logs: FilterLogEvents, RequestID: %d, %w", n,
		&cwtypes.ResourceNotFoundException{Message: aws.String("The specified log group does not exist.")})
}

func TestLogWarnerSaysAProblemOnce(t *testing.T) {
	var out bytes.Buffer
	w := logWarner{out: &out, group: "vramless-dev-gpu"}
	for n := range 200 {
		w.print(missingGroup(n))
	}
	w.print(nil) // the group exists now
	w.print(&smithy.GenericAPIError{Code: "ThrottlingException", Message: "slow down, 1"})
	w.print(&smithy.GenericAPIError{Code: "ThrottlingException", Message: "slow down, 2"})
	w.print(missingGroup(201)) // gone again: said again
	got := out.String()
	if n := strings.Count(got, "warning:"); n != 3 {
		t.Errorf("%d warnings, want 3:\n%s", n, got)
	}
	if !strings.Contains(got, "the log group vramless-dev-gpu doesn't exist: the stack isn't set up, or was removed; `vramless up` creates it") {
		t.Errorf("the missing group isn't explained:\n%s", got)
	}
	if strings.Contains(got, "RequestID") {
		t.Errorf("a missing group shows the raw AWS error:\n%s", got)
	}
}

func TestLogsFollowWithoutAStack(t *testing.T) {
	h := newHarness(t)
	h.env.timing.step = time.Millisecond
	h.cloud.Errors["FilterLogEvents"] = missingGroup(1)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	var out, errOut bytes.Buffer
	if err := runLogs(ctx, &out, &errOut, h.env, "", time.Hour, true); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(errOut.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings while following, want 1:\n%s", n, errOut.String())
	}
	if len(h.cloud.Calls()) < 3 {
		t.Errorf("it stopped following: %v", h.cloud.Calls())
	}

	// Without --follow it is the error, explained.
	err := runLogs(t.Context(), &out, &errOut, h.env, "", time.Hour, false)
	if err == nil || !strings.Contains(err.Error(), "`vramless up` creates it") {
		t.Errorf("err = %v", err)
	}
}

func TestLogsShowTheInstanceEvents(t *testing.T) {
	h := newHarness(t)
	h.cloud.Events = []cwtypes.FilteredLogEvent{{
		EventId: aws.String("1"), Timestamp: aws.Int64(time.Now().UnixMilli()),
		LogStreamName: aws.String("i-0abc/agent"), Message: aws.String("agent serving\n"),
	}}
	var out, errOut bytes.Buffer
	if err := runLogs(t.Context(), &out, &errOut, h.env, "", time.Hour, false); err != nil {
		t.Fatal(err)
	}
	contains(t, out.String(), "== gateway", "== instance (CloudWatch log group vramless-dev-gpu, last 1h0m0s)", "i-0abc/agent agent serving")
	if errOut.Len() != 0 {
		t.Errorf("warnings: %s", errOut.String())
	}
}
