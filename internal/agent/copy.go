package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	copyPartSize    = 64 << 20
	copyPartsAtOnce = 16
	copyAttempts    = 3
)

// localCopy copies a model's files from the bucket to the instance's disk,
// for an engine that reads local files (llama.cpp). A file is read in ranges
// at once and written under a temporary name, then renamed: a file with its
// final name is whole. One already there with the right size is kept, as
// after a restart of the agent.
type localCopy struct {
	store  ObjectStore
	bucket string
	prefix string // models/<repo>/<revision>
	dir    string
	logger *slog.Logger

	partSize    int64
	partsAtOnce int
	retryDelay  time.Duration

	progress progress
}

func newLocalCopy(cfg Config, store ObjectStore, logger *slog.Logger) *localCopy {
	return &localCopy{
		store:       store,
		bucket:      cfg.Bucket,
		prefix:      "models/" + cfg.ModelRepo + "/" + cfg.ModelRevision,
		dir:         cfg.ModelDir,
		logger:      logger,
		partSize:    copyPartSize,
		partsAtOnce: copyPartsAtOnce,
		retryDelay:  2 * time.Second,
	}
}

// run copies the files, one after the other, each in parallel ranges.
func (c *localCopy) run(ctx context.Context, files []hubFile) error {
	if len(files) == 0 {
		return errors.New("copy the model: no files to copy")
	}
	var total, kept int64
	var todo []hubFile
	for _, f := range files {
		total += f.Size
		if info, err := os.Stat(c.path(f)); err == nil && info.Size() == f.Size {
			kept += f.Size
			continue
		}
		todo = append(todo, f)
	}
	if len(todo) == 0 {
		c.logger.Info("model already on this instance's disk", slog.String("dir", c.dir))
		return nil
	}
	c.progress.begin(total, kept)
	defer c.progress.end()
	c.logger.Info("copying the model to this instance's disk", slog.String("dir", c.dir), slog.Int("files", len(todo)))
	for _, f := range todo {
		if err := c.file(ctx, f); err != nil {
			return err
		}
	}
	c.logger.Info("model copied to this instance's disk", slog.String("dir", c.dir))
	return nil
}

func (c *localCopy) path(f hubFile) string { return filepath.Join(c.dir, filepath.FromSlash(f.Path)) }

// file copies one file through a temporary file next to it.
func (c *localCopy) file(ctx context.Context, f hubFile) (err error) {
	dst := c.path(f)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: the engine's container reads it
		return fmt.Errorf("copy the model: %w", err)
	}
	tmp := dst + ".partial"
	out, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("copy the model: %w", err)
	}
	defer func() {
		if cerr := out.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("copy the model: %w", cerr)
		}
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if err := out.Truncate(f.Size); err != nil {
		return fmt.Errorf("copy the model: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
		slots = make(chan struct{}, c.partsAtOnce)
	)
	for start := int64(0); start < f.Size; start += c.partSize {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		end := min(start+c.partSize, f.Size) // exclusive
		wg.Go(func() {
			defer func() { <-slots }()
			if err := c.partWithRetry(ctx, f, out, start, end); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		})
	}
	wg.Wait()
	if first != nil {
		return first
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return fmt.Errorf("copy the model: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("copy the model: %w", err)
	}
	return nil
}

func (c *localCopy) partWithRetry(ctx context.Context, f hubFile, out *os.File, start, end int64) error {
	var err error
	for attempt := 1; attempt <= copyAttempts; attempt++ {
		var n int64
		if n, err = c.part(ctx, f, out, start, end); err == nil {
			return nil
		}
		c.progress.add(-n) // the bytes are written again
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.logger.Warn("copy part failed", slog.String("file", f.Path), slog.Int64("offset", start), slog.Int("attempt", attempt), slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.retryDelay):
		}
	}
	return fmt.Errorf("copy %s to this instance: %w", f.Path, err)
}

// part copies bytes [start, end) of the file and returns how many it wrote.
func (c *localCopy) part(ctx context.Context, f hubFile, out *os.File, start, end int64) (int64, error) {
	resp, err := c.store.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(c.prefix + "/" + f.Path),
		Range:  aws.String(fmt.Sprintf("bytes=%d-%d", start, end-1)),
	})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	w := &countingWriter{w: io.NewOffsetWriter(out, start), add: c.progress.add}
	n, err := io.Copy(w, io.LimitReader(resp.Body, end-start+1))
	switch {
	case err != nil:
		return n, err
	case n != end-start:
		return n, fmt.Errorf("got %d bytes of the range %d-%d", n, start, end-1)
	}
	return n, nil
}

// countingWriter reports each write's size.
type countingWriter struct {
	w   io.Writer
	add func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.add(int64(n))
	return n, err
}
