package awsx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Every call names the account that must own the bucket: bucket names are
// global, and the agent binary put there runs as root on the instance.

// Bucket is the models bucket of one account and region.
type Bucket struct {
	S3      S3
	Name    string
	Account string
}

// Exists reports whether the bucket is there and belongs to the account.
func (b Bucket) Exists(ctx context.Context) (bool, error) {
	_, err := b.S3.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(b.Name), ExpectedBucketOwner: aws.String(b.Account)})
	if isMissing(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("the bucket %s: %w", b.Name, err)
	}
	return true, nil
}

func isMissing(err error) bool { return hasCode(err, "NotFound", "NoSuchKey", "NoSuchBucket") }

// Has reports whether the object exists.
func (b Bucket) Has(ctx context.Context, key string) (bool, error) {
	_, err := b.head(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Get returns a small object's content (at most 1 MiB), or ErrNotFound.
func (b Bucket) Get(ctx context.Context, key string) ([]byte, error) {
	out, err := b.S3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.Name), Key: aws.String(key), ExpectedBucketOwner: aws.String(b.Account),
	})
	if isMissing(err) {
		return nil, fmt.Errorf("s3://%s/%s: %w", b.Name, key, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("s3://%s/%s: %w", b.Name, key, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("s3://%s/%s: %w", b.Name, key, err)
	}
	return data, nil
}

func (b Bucket) head(ctx context.Context, key string) (*s3.HeadObjectOutput, error) {
	out, err := b.S3.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(b.Name), Key: aws.String(key), ExpectedBucketOwner: aws.String(b.Account),
	})
	if isMissing(err) {
		return nil, fmt.Errorf("s3://%s/%s: %w", b.Name, key, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("s3://%s/%s: %w", b.Name, key, err)
	}
	return out, nil
}

// shaMetadata is the object metadata holding the SHA-256 of an upload.
const shaMetadata = "sha256"

// SHA256 is the hex SHA-256 of data.
func SHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Upload puts data at key with the tags, unless the object there already has
// the same content. It reports whether it uploaded.
func (b Bucket) Upload(ctx context.Context, key string, data []byte, tagging string) (bool, error) {
	sum := SHA256(data)
	head, err := b.head(ctx, key)
	switch {
	case err == nil && head.Metadata[shaMetadata] == sum:
		return false, nil
	case err != nil && !errors.Is(err, ErrNotFound):
		return false, err
	}
	_, err = b.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:              aws.String(b.Name),
		Key:                 aws.String(key),
		Body:                bytes.NewReader(data),
		Metadata:            map[string]string{shaMetadata: sum},
		Tagging:             aws.String(tagging),
		ExpectedBucketOwner: aws.String(b.Account),
	})
	if err != nil {
		return false, fmt.Errorf("upload s3://%s/%s: %w", b.Name, key, err)
	}
	return true, nil
}

// Empty deletes every object, version and unfinished upload in the bucket.
func (b Bucket) Empty(ctx context.Context) error {
	owner := aws.String(b.Account)
	name := aws.String(b.Name)
	for {
		// The bucket has no versioning, but one may have been turned on by
		// hand; listing versions finds everything either way. Each round
		// deletes what it lists, so it starts from the top again.
		out, err := b.S3.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{Bucket: name, ExpectedBucketOwner: owner})
		if err != nil {
			return fmt.Errorf("empty %s: %w", b.Name, err)
		}
		var ids []s3types.ObjectIdentifier
		for _, v := range out.Versions {
			ids = append(ids, s3types.ObjectIdentifier{Key: v.Key, VersionId: v.VersionId})
		}
		for _, m := range out.DeleteMarkers {
			ids = append(ids, s3types.ObjectIdentifier{Key: m.Key, VersionId: m.VersionId})
		}
		if len(ids) == 0 {
			break
		}
		del, err := b.S3.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: name, ExpectedBucketOwner: owner, Delete: &s3types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return fmt.Errorf("empty %s: %w", b.Name, err)
		}
		if len(del.Errors) > 0 {
			return fmt.Errorf("empty %s: %s: %s", b.Name, aws.ToString(del.Errors[0].Key), aws.ToString(del.Errors[0].Message))
		}
	}
	uploads, err := b.S3.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: name, ExpectedBucketOwner: owner})
	if err != nil {
		return fmt.Errorf("empty %s: %w", b.Name, err)
	}
	for _, u := range uploads.Uploads {
		_, err := b.S3.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
			Bucket: name, ExpectedBucketOwner: owner, Key: u.Key, UploadId: u.UploadId,
		})
		if err != nil && !hasCode(err, "NoSuchUpload") {
			return fmt.Errorf("empty %s: %w", b.Name, err)
		}
	}
	return nil
}

// Delete deletes the empty bucket; one that is already gone is fine.
func (b Bucket) Delete(ctx context.Context) error {
	_, err := b.S3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(b.Name), ExpectedBucketOwner: aws.String(b.Account)})
	if err != nil && !isMissing(err) {
		return fmt.Errorf("delete %s: %w", b.Name, err)
	}
	return nil
}

// SizeGB is the size of the bucket's objects in GB (10^9 bytes, as S3 prices
// them), every version counted: they are all billed.
func (b Bucket) SizeGB(ctx context.Context) (float64, error) {
	var total int64
	in := &s3.ListObjectVersionsInput{Bucket: aws.String(b.Name), ExpectedBucketOwner: aws.String(b.Account)}
	for {
		out, err := b.S3.ListObjectVersions(ctx, in)
		if err != nil {
			return 0, fmt.Errorf("size of %s: %w", b.Name, err)
		}
		for _, v := range out.Versions {
			total += aws.ToInt64(v.Size)
		}
		if !aws.ToBool(out.IsTruncated) {
			return float64(total) / 1e9, nil
		}
		in.KeyMarker, in.VersionIdMarker = out.NextKeyMarker, out.NextVersionIdMarker
	}
}
