package agent

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

type fakeLogs struct {
	streams []string
	batches [][]types.InputLogEvent
	fail    bool
}

func (f *fakeLogs) CreateLogStream(_ context.Context, in *cloudwatchlogs.CreateLogStreamInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.CreateLogStreamOutput, error) {
	name := aws.ToString(in.LogGroupName) + "/" + aws.ToString(in.LogStreamName)
	for _, s := range f.streams {
		if s == name {
			return nil, &types.ResourceAlreadyExistsException{}
		}
	}
	f.streams = append(f.streams, name)
	return &cloudwatchlogs.CreateLogStreamOutput{}, nil
}

func (f *fakeLogs) PutLogEvents(_ context.Context, in *cloudwatchlogs.PutLogEventsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.PutLogEventsOutput, error) {
	if f.fail {
		return nil, errors.New("unreachable")
	}
	f.batches = append(f.batches, in.LogEvents)
	return &cloudwatchlogs.PutLogEventsOutput{}, nil
}

func TestLogShipper(t *testing.T) {
	logs := &fakeLogs{fail: true}
	s := NewLogShipper(logs, testGroup, "agent/i-1", io.Discard)
	write := func(line string) {
		t.Helper()
		if n, err := s.Write([]byte(line)); n != len(line) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	write("first\n")
	write("\n") // nothing to send
	if err := s.Flush(t.Context()); err == nil {
		t.Fatal("Flush succeeded although CloudWatch refused")
	}
	write("second\n")
	logs.fail = false
	if err := s.Flush(t.Context()); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if len(logs.streams) != 1 || logs.streams[0] != testGroup+"/agent/i-1" {
		t.Errorf("streams = %v", logs.streams)
	}
	// The line that failed to go is sent first.
	if len(logs.batches) != 1 || len(logs.batches[0]) != 2 ||
		aws.ToString(logs.batches[0][0].Message) != "first" || aws.ToString(logs.batches[0][1].Message) != "second" {
		t.Errorf("batches = %+v", logs.batches)
	}

	// A second shipper finds the stream there and uses it.
	again := NewLogShipper(logs, testGroup, "agent/i-1", io.Discard)
	_, _ = again.Write([]byte("after a restart\n"))
	if err := again.Flush(t.Context()); err != nil {
		t.Errorf("Flush to an existing stream: %v", err)
	}
}

func TestLogShipperLimits(t *testing.T) {
	logs := &fakeLogs{}
	s := NewLogShipper(logs, testGroup, "agent/i-1", io.Discard)
	for i := range logBuffered + 10 {
		_, _ = s.Write([]byte(strconv.Itoa(i) + " " + strings.Repeat("x", 1000) + "\n"))
	}
	if err := s.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, b := range logs.batches {
		size := 0
		for _, e := range b {
			size += len(aws.ToString(e.Message)) + logEventExtra
		}
		if size > logBatchBytes || len(b) > logBatchEvents {
			t.Errorf("a batch of %d events and %d bytes is over the limits", len(b), size)
		}
		total += len(b)
	}
	if total != logBuffered || !strings.HasPrefix(aws.ToString(logs.batches[0][0].Message), "10 ") {
		t.Errorf("sent %d lines, want the newest %d", total, logBuffered)
	}
}

func TestLogShipperRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewLogShipper(&fakeLogs{}, testGroup, "agent/i-1", io.Discard).Run(ctx)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't stop")
	}
}
