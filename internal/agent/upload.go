package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// copyWithRetry streams one file from the Hub into the bucket. Nothing is
// written to disk: the root volume is smaller than some models.
func (m *mirror) copyWithRetry(ctx context.Context, f hubFile) error {
	var err error
	for attempt := 1; ; attempt++ {
		if err = m.copyFile(ctx, f); err == nil {
			m.logger.Info("mirrored", slog.String("file", f.Path), slog.Int64("bytes", f.Size))
			return nil
		}
		if attempt == fileAttempts || ctx.Err() != nil {
			return fmt.Errorf("mirror %s: %w", f.Path, err)
		}
		m.logger.Warn("mirror, trying again", slog.String("file", f.Path), slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(m.retryDelay):
		}
	}
}

func (m *mirror) copyFile(ctx context.Context, f hubFile) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	segments := strings.Split(f.Path, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	stall := time.AfterFunc(m.stall, cancel)
	defer stall.Stop()
	resp, err := m.get(ctx, m.hubURL+"/"+m.repo+"/resolve/"+m.revision+"/"+strings.Join(segments, "/"))
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()

	body := &checkedReader{r: resp.Body, want: f, sum: sha256.New(), stall: stall, timeout: m.stall, progress: &m.progress}
	// A file that is tried again is read again from its start.
	defer func() {
		if err != nil {
			m.progress.add(-body.n)
		}
	}()
	key := m.prefix() + "/" + f.Path
	size := max(m.partSize, (f.Size+maxParts-1)/maxParts)
	if f.Size <= size {
		data, err := io.ReadAll(body) // checkedReader fails past f.Size
		if err != nil {
			return fmt.Errorf("download: %w", err)
		}
		return m.put(ctx, key, data)
	}
	// A finished part is progress too: reading waits while uploads run.
	return m.putParts(ctx, key, body, size, func() { stall.Reset(m.stall) })
}

func (m *mirror) put(ctx context.Context, key string, data []byte) error {
	_, err := m.store.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(m.bucket),
		Key:    aws.String(key),
		Body:   bytes.NewReader(data),
	})
	if err != nil {
		return fmt.Errorf("upload s3://%s/%s: %w", m.bucket, key, err)
	}
	return nil
}

// putParts uploads body as a multipart upload, a few parts at a time. The
// object appears only if the whole of body checks out.
func (m *mirror) putParts(ctx context.Context, key string, body io.Reader, size int64, uploaded func()) (err error) {
	bucket := aws.String(m.bucket)
	// The SDK checksums every part, so the upload says which checksum it
	// will be, and completing it repeats each one.
	created, err := m.store.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: bucket, Key: aws.String(key), ChecksumAlgorithm: types.ChecksumAlgorithmCrc32,
	})
	if err != nil {
		return fmt.Errorf("upload s3://%s/%s: %w", m.bucket, key, err)
	}
	defer func() {
		if err == nil {
			return
		}
		// Parts of an upload that is never completed are billed until
		// removed. The bucket's lifecycle rule catches what this misses.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), awsTimeout)
		defer cancel()
		if _, abortErr := m.store.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
			Bucket: bucket, Key: aws.String(key), UploadId: created.UploadId,
		}); abortErr != nil {
			m.logger.Warn("abort an upload", slog.String("key", key), slog.String("error", abortErr.Error()))
		}
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		parts  []types.CompletedPart
		failed error
		slots  = make(chan struct{}, partsAtOnce)
	)
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if failed == nil {
			failed = err
			cancel()
		}
	}
	for number := int32(1); ; number++ {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		buf := make([]byte, size)
		// Not io.ReadFull: it answers a short last part with
		// io.ErrUnexpectedEOF, which is also how a cut download ends.
		n, readErr := 0, error(nil)
		for n < len(buf) && readErr == nil {
			var k int
			k, readErr = body.Read(buf[n:])
			n += k
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			fail(fmt.Errorf("download: %w", readErr))
			break
		}
		if n == 0 {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			out, err := m.store.UploadPart(ctx, &s3.UploadPartInput{
				Bucket: bucket, Key: aws.String(key), UploadId: created.UploadId,
				PartNumber: aws.Int32(number), Body: bytes.NewReader(buf[:n]),
				ChecksumAlgorithm: types.ChecksumAlgorithmCrc32,
			})
			if err != nil {
				fail(fmt.Errorf("upload part %d of s3://%s/%s: %w", number, m.bucket, key, err))
				return
			}
			uploaded()
			mu.Lock()
			defer mu.Unlock()
			parts = append(parts, types.CompletedPart{ETag: out.ETag, ChecksumCRC32: out.ChecksumCRC32, PartNumber: aws.Int32(number)})
		}()
		if readErr != nil {
			break // the last, short part
		}
	}
	wg.Wait()
	if failed != nil {
		return failed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	slices.SortFunc(parts, func(a, b types.CompletedPart) int { return int(*a.PartNumber - *b.PartNumber) })
	if _, err := m.store.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: bucket, Key: aws.String(key), UploadId: created.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	}); err != nil {
		return fmt.Errorf("complete s3://%s/%s: %w", m.bucket, key, err)
	}
	return nil
}

// checkedReader reads a download and fails it, in place of io.EOF, when its
// length or SHA-256 isn't what the Hub listed. Each read that brings data
// puts the stall timer back.
type checkedReader struct {
	r       io.Reader
	want    hubFile
	sum     hash.Hash
	n       int64
	stall   *time.Timer
	timeout time.Duration
	// progress, when set, counts the bytes read.
	progress *progress
}

func (c *checkedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.stall.Reset(c.timeout)
		c.n += int64(n)
		c.sum.Write(p[:n])
		if c.progress != nil {
			c.progress.add(int64(n))
		}
	}
	switch {
	case c.n > c.want.Size:
		return n, fmt.Errorf("more than the %d bytes listed", c.want.Size)
	case !errors.Is(err, io.EOF):
		return n, err
	case c.n != c.want.Size:
		return n, fmt.Errorf("%d of the %d bytes listed", c.n, c.want.Size)
	case c.want.SHA256 != "" && hex.EncodeToString(c.sum.Sum(nil)) != c.want.SHA256:
		return n, errors.New("its SHA-256 isn't the one listed")
	}
	return n, io.EOF
}
