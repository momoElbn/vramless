package awsx

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// pagedVersions lists three objects over two pages.
type pagedVersions struct {
	S3
	calls int
}

func (p *pagedVersions) ListObjectVersions(_ context.Context, in *s3.ListObjectVersionsInput, _ ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	p.calls++
	if in.KeyMarker == nil {
		return &s3.ListObjectVersionsOutput{
			Versions:    []s3types.ObjectVersion{{Size: aws.Int64(1e9)}, {Size: aws.Int64(2e9)}},
			IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("k"), NextVersionIdMarker: aws.String("v"),
		}, nil
	}
	return &s3.ListObjectVersionsOutput{Versions: []s3types.ObjectVersion{{Size: aws.Int64(500e6)}}}, nil
}

func TestBucketSizeGB(t *testing.T) {
	p := &pagedVersions{}
	gb, err := Bucket{S3: p, Name: "b", Account: "1"}.SizeGB(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if gb != 3.5 || p.calls != 2 {
		t.Errorf("size = %v GB in %d calls, want 3.5 in 2", gb, p.calls)
	}
}
