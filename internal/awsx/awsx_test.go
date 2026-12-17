package awsx_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

const region = "ca-central-1"

var quiet = slog.New(slog.DiscardHandler)

func deployed(t *testing.T) *awsfake.Cloud {
	t.Helper()
	c := awsfake.New(region)
	c.Deploy("dev", []string{"c7i.xlarge", "c6i.xlarge"}, "1")
	return c
}

// calls returns the recorded operations that change security group rules.
func ruleCalls(c *awsfake.Cloud) []string {
	return slices.DeleteFunc(c.Calls(), func(s string) bool {
		return !strings.HasPrefix(s, "Authorize") && !strings.HasPrefix(s, "Revoke")
	})
}

func TestUpdaterFollowsTheAddress(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	ip := netip.MustParseAddr("203.0.113.7")
	var ipErr error
	changes := 0
	u := &awsx.Updater{
		EC2: cloud, Stack: "dev", Tags: awsx.Tags("dev", "v1"), Logger: quiet,
		IP:       func(context.Context) (netip.Addr, error) { return ip, ipErr },
		OnChange: func() { changes++ },
	}

	if err := u.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := cloud.CIDRs(), []string{"203.0.113.7/32"}; !slices.Equal(got, want) {
		t.Fatalf("rules = %v, want %v", got, want)
	}
	cloud.Update(func() {
		for k, v := range map[string]string{"vramless:stack": "dev", "vramless:version": "v1", "vramless:managed": "true"} {
			if got := cloud.Rules[0].Tags[k]; got != v {
				t.Errorf("tag %s = %q, want %q", k, got, v)
			}
		}
		if cloud.Rules[0].Port != 443 {
			t.Errorf("port = %d, want 443", cloud.Rules[0].Port)
		}
	})

	// The same address again touches nothing.
	before := len(cloud.Calls())
	if err := u.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if after := len(cloud.Calls()); after != before {
		t.Errorf("an unchanged address made %v", cloud.Calls()[before:])
	}
	if changes != 1 {
		t.Errorf("OnChange ran %d times for an address that was set once, want 1", changes)
	}

	// A new address: the new rule first, then the old one goes.
	ip = netip.MustParseAddr("198.51.100.9")
	if err := u.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := cloud.CIDRs(), []string{"198.51.100.9/32"}; !slices.Equal(got, want) {
		t.Errorf("rules = %v, want %v", got, want)
	}
	want := []string{
		"AuthorizeSecurityGroupIngress 203.0.113.7/32",
		"AuthorizeSecurityGroupIngress 198.51.100.9/32",
		"RevokeSecurityGroupIngress 1",
	}
	if got := ruleCalls(cloud); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	if changes != 2 {
		t.Errorf("OnChange ran %d times after the address moved, want 2", changes)
	}

	// A failed lookup leaves the rule alone.
	ipErr = errors.New("offline")
	if err := u.Sync(ctx); err == nil {
		t.Error("want the lookup's error")
	}
	if changes != 2 {
		t.Errorf("OnChange ran for a failed lookup: %d", changes)
	}
	if got := cloud.CIDRs(); len(got) != 1 {
		t.Errorf("rules = %v", got)
	}
}

func TestAllowOnlyRetriesAfterAFailedRevoke(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	old, next := netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("198.51.100.9")
	if _, err := awsx.AllowOnly(ctx, cloud, "sg-dev", old, nil); err != nil {
		t.Fatal(err)
	}
	u := &awsx.Updater{
		EC2: cloud, Stack: "dev", Logger: quiet,
		IP: func(context.Context) (netip.Addr, error) { return next, nil },
	}
	cloud.Update(func() { cloud.Errors["RevokeSecurityGroupIngress"] = errors.New("throttled") })
	if err := u.Sync(ctx); err == nil {
		t.Fatal("want the revoke error")
	}
	// The owner is never locked out in between.
	if got := cloud.CIDRs(); !slices.Contains(got, "198.51.100.9/32") {
		t.Errorf("rules = %v", got)
	}
	cloud.Update(func() { delete(cloud.Errors, "RevokeSecurityGroupIngress") })
	if err := u.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := cloud.CIDRs(), []string{"198.51.100.9/32"}; !slices.Equal(got, want) {
		t.Errorf("rules = %v, want %v", got, want)
	}
}

func TestPublicIP(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
		want   string
	}{
		{"203.0.113.7\n", 200, "203.0.113.7"},
		{"10.0.0.1", 200, ""},
		{"127.0.0.1", 200, ""},
		{"0.0.0.0", 200, ""},
		{"2001:db8::1", 200, ""},
		{"<html>", 200, ""},
		{"203.0.113.7", 503, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		ip, err := awsx.PublicIP(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		switch {
		case tc.want == "" && err == nil:
			t.Errorf("%q: accepted %s", tc.body, ip)
		case tc.want != "" && (err != nil || ip.String() != tc.want):
			t.Errorf("%q: %s, %v", tc.body, ip, err)
		}
	}
}

func TestEnsureAPIKey(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	if _, err := awsx.ReadAPIKey(ctx, cloud, "dev"); !errors.Is(err, awsx.ErrNotFound) {
		t.Fatalf("before up: %v, want ErrNotFound", err)
	}
	key, created, err := awsx.EnsureAPIKey(ctx, cloud, "dev", "v1")
	if err != nil || !created || len(key) != 64 {
		t.Fatalf("key of %d characters, created %v, %v", len(key), created, err)
	}
	cloud.Update(func() {
		name := "/vramless/dev/api-key"
		if got := cloud.ParamTypes[name]; got != "SecureString" {
			t.Errorf("type = %s", got)
		}
		if got := cloud.ParamTags[name]["vramless:stack"]; got != "dev" {
			t.Errorf("tags = %v", cloud.ParamTags[name])
		}
	})
	again, created, err := awsx.EnsureAPIKey(ctx, cloud, "dev", "v1")
	if err != nil || created || again != key {
		t.Errorf("a second call made another key (created %v, %v)", created, err)
	}
	if err := awsx.DeleteParameter(ctx, cloud, awsx.APIKeyParam("dev")); err != nil {
		t.Fatal(err)
	}
	if err := awsx.DeleteParameter(ctx, cloud, awsx.APIKeyParam("dev")); err != nil {
		t.Errorf("deleting what isn't there: %v", err)
	}
}

func TestPreflight(t *testing.T) {
	ctx := context.Background()
	req := awsx.Requirements{InstanceTypes: []string{"c7i.xlarge", "c6i.xlarge"}, Service: true}
	failed := func(checks []awsx.Check) []string {
		var out []string
		for _, c := range checks {
			if c.Failed() {
				out = append(out, c.Name)
				if c.Fix == "" {
					t.Errorf("%s: no fix", c.Name)
				}
			}
		}
		return out
	}
	for _, tc := range []struct {
		name   string
		broken func(*awsfake.Cloud)
		gpu    bool
		want   string // a part of the failed check's name; empty when all pass
	}{
		{name: "all good"},
		{name: "no credentials", broken: func(c *awsfake.Cloud) { c.Errors["GetCallerIdentity"] = errors.New("expired") }, want: "credentials"},
		{name: "keys in the shell", broken: func(c *awsfake.Cloud) { c.Source = "EnvConfigCredentials" }, want: "credentials"},
		{name: "not offered", broken: func(c *awsfake.Cloud) { c.Offered = nil }, want: "instance types"},
		{name: "quota too small", broken: func(c *awsfake.Cloud) { c.Quotas["L-34B43A08"] = 2 }, want: "Standard"},
		{name: "gpu quota default 0", broken: func(c *awsfake.Cloud) { delete(c.Quotas, "L-3819A6DF") }, gpu: true, want: "G and VT"},
		{name: "quota unreadable", broken: func(c *awsfake.Cloud) { c.Errors["GetServiceQuota"] = errors.New("denied") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cloud := awsfake.New(region)
			if tc.broken != nil {
				tc.broken(cloud)
			}
			r := req
			r.GPU = tc.gpu
			account, checks := awsx.Preflight(ctx, cloud.Clients(), r)
			got := failed(checks)
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("failed: %v", got)
			case tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)):
				t.Errorf("failed: %v, want one with %q", got, tc.want)
			}
			if tc.name != "no credentials" && account != awsfake.Account {
				t.Errorf("account = %q", account)
			}
			if m := cloud.Mutations(); len(m) != 0 {
				t.Errorf("preflight changed %v", m)
			}
		})
	}
}

func TestBucket(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New(region)
	b := awsx.Bucket{S3: cloud, Name: awsx.BucketName(awsfake.Account, region), Account: awsfake.Account}
	if ok, err := b.Exists(ctx); ok || err != nil {
		t.Fatalf("Exists = %v, %v", ok, err)
	}
	cloud.Update(func() { cloud.Buckets[b.Name] = map[string]awsfake.Object{} })
	for _, want := range []struct {
		data     string
		uploaded bool
	}{{"one", true}, {"one", false}, {"two", true}} {
		got, err := b.Upload(ctx, "agent/v1/vramless-agent", []byte(want.data), "vramless%3Astack=dev")
		if err != nil || got != want.uploaded {
			t.Errorf("Upload(%q) = %v, %v; want %v", want.data, got, err, want.uploaded)
		}
	}
	// Another account's bucket of the same name is refused.
	other := b
	other.Account = "999999999999"
	if _, err := other.Exists(ctx); err == nil {
		t.Error("a bucket owned by someone else was accepted")
	}
	for _, k := range []string{"a", "b", "c", "d"} {
		if _, err := b.Upload(ctx, k, []byte(k), ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Delete(ctx); err == nil {
		t.Error("a full bucket was deleted")
	}
	if err := b.Empty(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx); err != nil {
		t.Errorf("deleting what isn't there: %v", err)
	}
}

func TestSetInstanceTypesKeepsThePolicy(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	name := awsx.GroupName("dev")
	g, err := awsx.DescribeGroup(ctx, cloud, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := awsx.SetInstanceTypes(ctx, cloud, g, []string{"g7e.2xlarge"}); err != nil {
		t.Fatal(err)
	}
	g, err = awsx.DescribeGroup(ctx, cloud, name)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.InstanceTypes, []string{"g7e.2xlarge"}) || g.TemplateVersion != "1" {
		t.Errorf("group = %+v", g)
	}
	if _, err := awsx.DescribeGroup(ctx, cloud, "vramless-none-gpu"); !errors.Is(err, awsx.ErrNotFound) {
		t.Errorf("a missing group: %v", err)
	}
}

// A group whose types aren't offered in the same zones allows them in one
// attribute-based override: DescribeGroup reads them, and the types `up`
// sets for a copy are undone as they were.
func TestRestoreAllowedInstanceTypes(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	name := awsx.GroupName("dev")
	cloud.Update(func() {
		g := cloud.Groups[name]
		g.Types, g.Allowed = []string{"g6.2xlarge", "gr6.4xlarge"}, true
	})
	g, err := awsx.DescribeGroup(ctx, cloud, name)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.InstanceTypes, []string{"g6.2xlarge", "gr6.4xlarge"}) {
		t.Errorf("InstanceTypes = %q", g.InstanceTypes)
	}
	if err := awsx.SetInstanceTypes(ctx, cloud, g, []string{"m7i.xlarge"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := cloud.Group(name); got.Allowed || !slices.Equal(got.Types, []string{"m7i.xlarge"}) {
		t.Errorf("for the copy: %+v", got)
	}
	if err := awsx.RestoreInstanceTypes(ctx, cloud, g); err != nil {
		t.Fatal(err)
	}
	if got, _ := cloud.Group(name); !got.Allowed || !slices.Equal(got.Types, []string{"g6.2xlarge", "gr6.4xlarge"}) {
		t.Errorf("restored: %+v", got)
	}
}

func TestTerminated(t *testing.T) {
	ctx := context.Background()
	cloud := deployed(t)
	name := awsx.GroupName("dev")
	for _, n := range []int32{1, 0} {
		if err := awsx.SetDesired(ctx, cloud, name, n); err != nil {
			t.Fatal(err)
		}
	}
	acts, err := awsx.Activities(ctx, cloud, name)
	if err != nil {
		t.Fatal(err)
	}
	if awsx.Terminated(acts, "i-0001").IsZero() {
		t.Errorf("no end time in %+v", acts)
	}
	if !awsx.Terminated(acts, "i-9999").IsZero() {
		t.Error("an end time for an instance that never ran")
	}
}
