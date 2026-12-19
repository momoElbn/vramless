package awsx_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

func TestEnsureStateBucketMakesAndSetsItUp(t *testing.T) {
	cloud := awsfake.New(region)
	b, created, err := awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v1")
	if err != nil || !created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if want := "vramless-" + awsfake.Account + "-" + region + "-state"; b.Name != want {
		t.Errorf("name = %q, want %q", b.Name, want)
	}
	st := cloud.BucketSettings[b.Name]
	switch {
	case st == nil:
		t.Fatal("no settings were recorded")
	case st.Region != region:
		t.Errorf("region = %q", st.Region)
	case !st.Versioning || !st.Encrypted || !st.PublicBlocked:
		t.Errorf("settings = %+v: want versioned, encrypted and closed to the public", *st)
	case !strings.Contains(st.Policy, `"aws:SecureTransport":"false"`) || !strings.Contains(st.Policy, b.Name+"/*"):
		t.Errorf("policy = %s", st.Policy)
	case st.Tags["vramless:managed"] != "true" || st.Tags["vramless:stack"] != awsx.StateTagStack || st.Tags["vramless:version"] != "v1":
		t.Errorf("tags = %v", st.Tags)
	}

	// Again: it is finished, so nothing is changed.
	mutations := len(cloud.Mutations())
	if _, created, err = awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v2"); err != nil || created {
		t.Fatalf("second time: created = %v, err = %v", created, err)
	}
	if got := cloud.Mutations()[mutations:]; len(got) != 0 {
		t.Errorf("the second run changed %v", got)
	}
	if st.Tags["vramless:version"] != "v1" {
		t.Errorf("the second run changed the tags: %v", st.Tags)
	}
}

// A run that stopped before the tags (they are last) leaves a bucket the next
// run finishes.
func TestEnsureStateBucketFinishesOneLeftHalfMade(t *testing.T) {
	cloud := awsfake.New(region)
	b, _, err := awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v1")
	if err != nil {
		t.Fatal(err)
	}
	st := cloud.BucketSettings[b.Name]
	st.Versioning, st.Tags = false, nil
	if _, created, err := awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v2"); err != nil || created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if !st.Versioning || st.Tags["vramless:version"] != "v2" {
		t.Errorf("settings = %+v", *st)
	}
}

// Two computers can make it at the same moment: the second one finds it.
func TestEnsureStateBucketAcceptsOneAnotherComputerMade(t *testing.T) {
	cloud := awsfake.New(region)
	cloud.Buckets[awsx.StateBucketName(awsfake.Account, region)] = map[string]awsfake.Object{}
	// The first look says there is none: the other computer makes it after that.
	late := &lateBucket{Cloud: cloud}
	if _, created, err := awsx.EnsureStateBucket(t.Context(), late, awsfake.Account, region, "v1"); err != nil || created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
}

// lateBucket doesn't see the bucket the first time it is asked.
type lateBucket struct {
	*awsfake.Cloud
	asked bool
}

func (l *lateBucket) HeadBucket(ctx context.Context, in *s3.HeadBucketInput, opts ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	if !l.asked {
		l.asked = true
		return nil, apiErr("NotFound", "no bucket")
	}
	return l.Cloud.HeadBucket(ctx, in, opts...)
}

func TestEnsureStateBucketFailuresSayWhatFailed(t *testing.T) {
	for op, want := range map[string]string{
		"CreateBucket":         "make the state bucket",
		"PutBucketVersioning":  "could not turn on versioning",
		"PutBucketEncryption":  "could not turn on encryption",
		"PutPublicAccessBlock": "could not block public access",
		"PutBucketPolicy":      "could not refuse plain HTTP",
		"PutBucketTagging":     "could not tag it",
	} {
		t.Run(op, func(t *testing.T) {
			cloud := awsfake.New(region)
			cloud.Errors[op] = apiErr("AccessDenied", "denied")
			_, _, err := awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v1")
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want %q", err, want)
			}
		})
	}
}

func TestStateObjectsOfAStack(t *testing.T) {
	cloud := awsfake.New(region)
	b, _, err := awsx.EnsureStateBucket(t.Context(), cloud, awsfake.Account, region, "v1")
	if err != nil {
		t.Fatal(err)
	}
	put := func(key string) {
		t.Helper()
		if _, err := cloud.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String(b.Name), Key: aws.String(key), Body: bytes.NewReader([]byte("{}")), ExpectedBucketOwner: aws.String(awsfake.Account),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, stack := range []string{"dev", "site", "team", "zz"} {
		put(awsx.StateKey(stack))
		put(awsx.VarsKey(stack))
	}
	put(awsx.StateKey("dev") + ".tflock")

	if has, err := b.HasState(t.Context(), "dev"); err != nil || !has {
		t.Errorf("HasState(dev) = %v, %v", has, err)
	}
	// Four stacks over three pages: the listing follows the continuation token.
	got, err := b.StacksWithState(t.Context())
	if err != nil || !slices.Equal(got, []string{"dev", "site", "team", "zz"}) {
		t.Errorf("stacks = %v, %v", got, err)
	}

	if err := b.DeleteStack(t.Context(), "dev"); err != nil {
		t.Fatal(err)
	}
	if has, _ := b.HasState(t.Context(), "dev"); has {
		t.Error("the state is still there")
	}
	if has, _ := b.Has(t.Context(), awsx.VarsKey("dev")); has {
		t.Error("the recorded variables are still there")
	}
	if has, _ := b.Has(t.Context(), awsx.StateKey("dev")+".tflock"); has {
		t.Error("the lock file is still there")
	}
	if has, _ := b.HasState(t.Context(), "site"); !has {
		t.Error("another stack's state went with it")
	}
}
