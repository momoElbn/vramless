package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// ObjectStore is what the mirror does with the models bucket; *s3.Client
// implements it.
type ObjectStore interface {
	ListObjectsV2(context.Context, *s3.ListObjectsV2Input, ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	CreateMultipartUpload(context.Context, *s3.CreateMultipartUploadInput, ...func(*s3.Options)) (*s3.CreateMultipartUploadOutput, error)
	UploadPart(context.Context, *s3.UploadPartInput, ...func(*s3.Options)) (*s3.UploadPartOutput, error)
	CompleteMultipartUpload(context.Context, *s3.CompleteMultipartUploadInput, ...func(*s3.Options)) (*s3.CompleteMultipartUploadOutput, error)
	AbortMultipartUpload(context.Context, *s3.AbortMultipartUploadInput, ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error)
}

const (
	// completeSuffix names the marker written once every file of a revision
	// is in the bucket. It sits next to the revision's prefix, not in it, so
	// vLLM never sees it.
	completeSuffix = ".complete"

	partSize      = 32 << 20
	maxParts      = 10000 // S3's limit per object
	filesAtOnce   = 3
	partsAtOnce   = 4 // per file
	fileAttempts  = 3
	stallTimeout  = 2 * time.Minute
	maxTreePages  = 100
	maxTreeAnswer = 16 << 20
)

// mirror copies one revision of a Hugging Face model into the bucket, under
// models/<repo>/<revision>/.
type mirror struct {
	store    ObjectStore
	bucket   string
	repo     string
	revision string
	hubURL   string
	client   *http.Client
	logger   *slog.Logger

	partSize   int64
	stall      time.Duration
	retryDelay time.Duration

	progress progress
}

// Progress is how much of the weights the mirror has copied, in bytes. It is
// the "mirror" of GET /healthz while a copy is running.
type Progress struct {
	Copied int64 `json:"copied"`
	Total  int64 `json:"total"`
}

// progress counts the bytes of a copy that is running. Files that are in the
// bucket already count as copied, so that a resumed copy starts where it was.
type progress struct {
	active atomic.Bool
	copied atomic.Int64
	total  atomic.Int64
}

func (p *progress) begin(total, copied int64) {
	p.total.Store(total)
	p.copied.Store(copied)
	p.active.Store(true)
}

func (p *progress) add(n int64) { p.copied.Add(n) }

func (p *progress) end() { p.active.Store(false) }

// snapshot returns nil unless a copy is running.
func (p *progress) snapshot() *Progress {
	if !p.active.Load() {
		return nil
	}
	return &Progress{Copied: min(p.copied.Load(), p.total.Load()), Total: p.total.Load()}
}

func newMirror(cfg Config, store ObjectStore, hubURL string, logger *slog.Logger) *mirror {
	return &mirror{
		store:    store,
		bucket:   cfg.Bucket,
		repo:     cfg.ModelRepo,
		revision: cfg.ModelRevision,
		hubURL:   strings.TrimSuffix(hubURL, "/"),
		// No overall timeout: a weights file takes as long as it takes. A
		// download that stops moving is cancelled (stallReader).
		client:     &http.Client{},
		logger:     logger,
		partSize:   partSize,
		stall:      stallTimeout,
		retryDelay: 5 * time.Second,
	}
}

func (m *mirror) prefix() string { return "models/" + m.repo + "/" + m.revision }

// run mirrors the model, unless an earlier run finished it. Files already in
// the bucket with the right size are kept, so a run cut off by a Spot reclaim
// is resumed: an S3 object only appears once it is whole.
func (m *mirror) run(ctx context.Context) error {
	have, err := m.list(ctx)
	if err != nil {
		return err
	}
	marker := m.prefix() + completeSuffix
	if _, ok := have[marker]; ok {
		m.logger.Info("weights already in S3", slog.String("prefix", m.prefix()+"/"))
		return nil
	}
	files, err := m.hubFiles(ctx)
	if err != nil {
		return err
	}
	m.logger.Info("mirroring the weights", slog.String("repo", m.repo), slog.String("revision", m.revision), slog.Int("files", len(files)))
	var total, kept int64
	for _, f := range files {
		total += f.Size
		if size, ok := have[m.prefix()+"/"+f.Path]; ok && size == f.Size {
			kept += f.Size
		}
	}
	m.progress.begin(total, kept)
	defer m.progress.end()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
		slots = make(chan struct{}, filesAtOnce)
	)
	for _, f := range files {
		if size, ok := have[m.prefix()+"/"+f.Path]; ok && size == f.Size {
			continue
		}
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := m.copyWithRetry(ctx, f); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		}()
	}
	wg.Wait()
	if first != nil {
		return first
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	body, err := json.Marshal(struct {
		Repo     string    `json:"repo"`
		Revision string    `json:"revision"`
		Files    []hubFile `json:"files"`
	}{m.repo, m.revision, files})
	if err != nil {
		return fmt.Errorf("mirror: %w", err)
	}
	if err := m.put(ctx, marker, body); err != nil {
		return err
	}
	m.logger.Info("weights mirrored", slog.String("prefix", m.prefix()+"/"))
	return nil
}

// list returns the size of every object whose key starts with the
// revision's prefix.
func (m *mirror) list(ctx context.Context) (map[string]int64, error) {
	sizes := map[string]int64{}
	in := &s3.ListObjectsV2Input{Bucket: aws.String(m.bucket), Prefix: aws.String(m.prefix())}
	for {
		out, err := m.store.ListObjectsV2(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("list s3://%s/%s: %w", m.bucket, m.prefix(), err)
		}
		for _, o := range out.Contents {
			sizes[aws.ToString(o.Key)] = aws.ToInt64(o.Size)
		}
		if !aws.ToBool(out.IsTruncated) {
			return sizes, nil
		}
		in.ContinuationToken = out.NextContinuationToken
	}
}

// hubFile is one file of the revision. SHA256 is set for the files Git LFS
// holds, which includes the weights.
type hubFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

// hubFiles lists the revision's files through the Hub's tree API, following
// its pages.
func (m *mirror) hubFiles(ctx context.Context) ([]hubFile, error) {
	var files []hubFile
	next := m.hubURL + "/api/models/" + m.repo + "/tree/" + m.revision + "?recursive=true"
	for page := 0; next != ""; page++ {
		if page == maxTreePages {
			return nil, errors.New("hugging face: the file list doesn't end")
		}
		entries, link, err := m.treePage(ctx, next)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Type != "file" {
				continue
			}
			// The path becomes part of an object key and, on the next boot,
			// of a file name.
			if !fs.ValidPath(e.Path) || e.Path == "." || e.Size < 0 {
				return nil, fmt.Errorf("hugging face: refusing the file %q", e.Path)
			}
			f := hubFile{Path: e.Path, Size: e.Size}
			if e.LFS != nil {
				f.SHA256 = e.LFS.OID
			}
			files = append(files, f)
		}
		next = link
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("hugging face: %s@%s has no files", m.repo, m.revision)
	}
	return files, nil
}

type treeEntry struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	LFS  *struct {
		OID string `json:"oid"`
	} `json:"lfs"`
}

func (m *mirror) treePage(ctx context.Context, page string) (entries []treeEntry, next string, err error) {
	ctx, cancel := context.WithTimeout(ctx, stallTimeout)
	defer cancel()
	resp, err := m.get(ctx, page)
	if err != nil {
		return nil, "", fmt.Errorf("hugging face: list the files: %w", err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, maxTreeAnswer)).Decode(&entries); err != nil {
		return nil, "", fmt.Errorf("hugging face: list the files: %w", err)
	}
	next, err = nextPage(resp.Header.Get("Link"), resp.Request.URL)
	if err != nil {
		return nil, "", err
	}
	return entries, next, nil
}

// nextPage returns the rel="next" URL of a Link header, or "". It must stay
// on the host that sent it.
func nextPage(link string, base *url.URL) (string, error) {
	for part := range strings.SplitSeq(link, ",") {
		target, params, ok := strings.Cut(strings.TrimSpace(part), ";")
		if !ok || !strings.Contains(params, `rel="next"`) {
			continue
		}
		u, err := base.Parse(strings.Trim(strings.TrimSpace(target), "<>"))
		if err != nil || u.Host != base.Host || u.Scheme != base.Scheme {
			return "", fmt.Errorf("hugging face: unexpected next page %q", target)
		}
		return u.String(), nil
	}
	return "", nil
}

// get asks the Hub for u and returns a 200 answer. Redirects to its CDN are
// followed.
func (m *mirror) get(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "vramless-agent")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
