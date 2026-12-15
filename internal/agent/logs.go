package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
)

// Logs is what the agent does with CloudWatch Logs; *cloudwatchlogs.Client
// implements it.
type Logs interface {
	CreateLogStream(context.Context, *cloudwatchlogs.CreateLogStreamInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.CreateLogStreamOutput, error)
	PutLogEvents(context.Context, *cloudwatchlogs.PutLogEventsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.PutLogEventsOutput, error)
}

const (
	logInterval = 2 * time.Second
	logBuffered = 5000 // lines kept while CloudWatch can't be reached
	// PutLogEvents' limits: events per call, and bytes per call counting 26
	// per event.
	logBatchEvents = 10000
	logBatchBytes  = 1 << 20
	logEventExtra  = 26
	logLineMax     = 64 << 10
)

// LogShipper sends the agent's log lines to a stream of the stack's log
// group, next to vLLM's. Writing never blocks on the network.
type LogShipper struct {
	client        Logs
	group, stream string
	local         io.Writer // where shipping failures are told

	mu      sync.Mutex
	events  []types.InputLogEvent
	created bool
}

// NewLogShipper returns a shipper for group and stream. Its own failures go
// to local, never back into itself.
func NewLogShipper(client Logs, group, stream string, local io.Writer) *LogShipper {
	return &LogShipper{client: client, group: group, stream: stream, local: local}
}

// Write queues p, one log line as slog writes it. When the queue is full the
// oldest line is dropped.
func (s *LogShipper) Write(p []byte) (int, error) {
	line := strings.ToValidUTF8(strings.TrimSuffix(string(p[:min(len(p), logLineMax)]), "\n"), "")
	if line == "" {
		return len(p), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == logBuffered {
		s.events = s.events[1:]
	}
	s.events = append(s.events, types.InputLogEvent{Message: aws.String(line), Timestamp: aws.Int64(time.Now().UnixMilli())})
	return len(p), nil
}

// Run sends what is queued every few seconds until ctx ends. Call Flush
// after it for the last lines.
func (s *LogShipper) Run(ctx context.Context) {
	t := time.NewTicker(logInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Flush(ctx); err != nil && ctx.Err() == nil {
				_, _ = fmt.Fprintln(s.local, "vramless-agent: ship logs:", err)
			}
		}
	}
}

// Flush sends everything queued. Lines that couldn't be sent stay queued.
// It must not run twice at once.
func (s *LogShipper) Flush(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, awsTimeout)
	defer cancel()
	if !s.created {
		_, err := s.client.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
			LogGroupName: aws.String(s.group), LogStreamName: aws.String(s.stream),
		})
		var exists *types.ResourceAlreadyExistsException
		if err != nil && !errors.As(err, &exists) {
			return fmt.Errorf("create the log stream %s: %w", s.stream, err)
		}
		s.created = true
	}
	for {
		batch := s.take()
		if len(batch) == 0 {
			return nil
		}
		_, err := s.client.PutLogEvents(ctx, &cloudwatchlogs.PutLogEventsInput{
			LogGroupName: aws.String(s.group), LogStreamName: aws.String(s.stream), LogEvents: batch,
		})
		if err != nil {
			s.putBack(batch)
			return fmt.Errorf("write to the log stream %s: %w", s.stream, err)
		}
	}
}

// take removes and returns the oldest lines that fit in one call.
func (s *LogShipper) take() []types.InputLogEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, bytes := 0, 0
	for n < len(s.events) && n < logBatchEvents {
		bytes += len(*s.events[n].Message) + logEventExtra
		if bytes > logBatchBytes {
			break
		}
		n++
	}
	batch := s.events[:n:n]
	s.events = s.events[n:]
	return batch
}

func (s *LogShipper) putBack(batch []types.InputLogEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(batch, s.events...)
	if over := len(s.events) - logBuffered; over > 0 {
		s.events = s.events[over:]
	}
}
