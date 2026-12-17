package terraform

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Resources that take no tags in AWS.
var siteUntagged = []string{
	"aws_s3_bucket_public_access_block", "aws_s3_bucket_server_side_encryption_configuration",
	"aws_s3_bucket_lifecycle_configuration", "aws_s3_bucket_versioning", "aws_s3_bucket_ownership_controls",
	"aws_s3_bucket_policy", "aws_iam_role_policy", "aws_route53_record", "aws_acm_certificate_validation",
	"aws_cloudfront_function", "aws_cloudfront_origin_access_control", "aws_cloudfront_response_headers_policy",
}

// The site's module (Phase 11): a private bucket that only CloudFront reads, security
// headers, a certificate for vramless.com and www, and a deploy role that only the
// repository's production environment can assume.
func TestSitePlan(t *testing.T) {
	m := newModule(t, "site")
	csp, err := filepath.Abs(filepath.Join("..", "..", "site", "csp.txt"))
	if err != nil {
		t.Fatal(err)
	}
	p := m.plan(t, map[string]any{
		"domain_name":                 "vramless.com",
		"create_github_oidc_provider": true, // so that the plan reads nothing from IAM
		"csp_file":                    csp,
		"release":                     "v0.0.1-test",
	})

	t.Run("the bucket is private", func(t *testing.T) {
		b := p.one(t, "aws_s3_bucket")
		if b["bucket"] != "vramless-site-"+accountID {
			t.Errorf("bucket = %v", b["bucket"])
		}
		block := p.one(t, "aws_s3_bucket_public_access_block")
		for _, k := range []string{"block_public_acls", "block_public_policy", "ignore_public_acls", "restrict_public_buckets"} {
			if block[k] != true {
				t.Errorf("%s = %v, want true", k, block[k])
			}
		}
		if got := at(t, p.one(t, "aws_s3_bucket_versioning"), "versioning_configuration", 0, "status"); got != "Enabled" {
			t.Errorf("versioning = %v", got)
		}
		if got := at(t, p.one(t, "aws_s3_bucket_server_side_encryption_configuration"), "rule", 0, "apply_server_side_encryption_by_default", 0, "sse_algorithm"); got != "AES256" {
			t.Errorf("encryption = %v", got)
		}
		if got := p.one(t, "aws_s3_bucket_ownership_controls"); at(t, got, "rule", 0, "object_ownership") != "BucketOwnerEnforced" {
			t.Errorf("ownership = %v", got)
		}
		if n := len(p.managed("aws_s3_bucket_policy")); n != 1 {
			t.Errorf("%d bucket policies, want 1", n)
		}
		if n := len(p.managed("aws_s3_bucket_website_configuration")) + len(p.managed("aws_s3_bucket_acl")); n != 0 {
			t.Error("the bucket is a website or has an ACL: only CloudFront may read it")
		}
	})

	t.Run("CloudFront serves it over HTTPS on vramless.com", func(t *testing.T) {
		d := p.one(t, "aws_cloudfront_distribution")
		if got := toStrings(d["aliases"]); !slices.Equal(got, []string{"vramless.com", "www.vramless.com"}) {
			t.Errorf("aliases = %v", got)
		}
		if d["default_root_object"] != "index.html" || d["http_version"] != "http2and3" || d["is_ipv6_enabled"] != true {
			t.Errorf("distribution = %v %v %v", d["default_root_object"], d["http_version"], d["is_ipv6_enabled"])
		}
		beh := at(t, d, "default_cache_behavior", 0)
		if at(t, beh, "viewer_protocol_policy") != "redirect-to-https" {
			t.Errorf("viewer_protocol_policy = %v", at(t, beh, "viewer_protocol_policy"))
		}
		if got := toStrings(at(t, beh, "allowed_methods")); !slices.Equal(got, []string{"GET", "HEAD"}) {
			t.Errorf("allowed methods = %v: a static site answers GET and HEAD only", got)
		}
		cert := at(t, d, "viewer_certificate", 0)
		if at(t, cert, "minimum_protocol_version") != "TLSv1.2_2021" || at(t, cert, "ssl_support_method") != "sni-only" {
			t.Errorf("viewer certificate = %v", cert)
		}
		var codes []string
		for _, e := range at(t, d, "custom_error_response").([]any) {
			codes = append(codes, strings.Join([]string{at(t, e, "response_page_path").(string)}, ""))
			if fmt.Sprint(at(t, e, "response_code")) != "404" {
				t.Errorf("a missing page answers %v, want 404", at(t, e, "response_code"))
			}
		}
		if len(codes) != 2 || codes[0] != "/404.html" {
			t.Errorf("error pages = %v, want /404.html twice", codes)
		}
		if n := len(p.managed("aws_cloudfront_origin_access_control")); n != 1 {
			t.Errorf("%d origin access controls, want 1", n)
		}
		if n := len(p.managed("aws_acm_certificate")); n != 1 {
			t.Errorf("%d certificates, want 1", n)
		}
		cf := p.one(t, "aws_cloudfront_function")
		code := cf["code"].(string)
		for _, want := range []string{`host === "www.vramless.com"`, `statusCode: 301`, `"https://vramless.com"`, `request.uri = uri + "index.html"`} {
			if !strings.Contains(code, want) {
				t.Errorf("the router function lacks %q:\n%s", want, code)
			}
		}
		if got := p.PlannedValues.Outputs["site_url"].Value; got != "https://vramless.com" {
			t.Errorf("site_url = %v", got)
		}
	})

	t.Run("the headers are the site's tested CSP", func(t *testing.T) {
		h := p.one(t, "aws_cloudfront_response_headers_policy")
		sec := at(t, h, "security_headers_config", 0)
		want, err := os.ReadFile(filepath.Join("..", "..", "site", "csp.txt"))
		if err != nil {
			t.Fatal(err)
		}
		var directives []string
		for _, l := range strings.Split(string(want), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				directives = append(directives, l)
			}
		}
		if got := at(t, sec, "content_security_policy", 0, "content_security_policy"); got != strings.Join(directives, "; ") {
			t.Errorf("CSP = %v", got)
		}
		for _, bad := range []string{"unsafe-inline", "unsafe-eval", "http:", "*"} {
			if strings.Contains(strings.Join(directives, " "), bad) {
				t.Errorf("the CSP allows %q", bad)
			}
		}
		if at(t, sec, "frame_options", 0, "frame_option") != "DENY" {
			t.Error("frames aren't denied")
		}
		if got := at(t, sec, "strict_transport_security", 0, "access_control_max_age_sec"); got.(float64) < 31536000 {
			t.Errorf("HSTS max age = %v", got)
		}
		if at(t, sec, "content_type_options", 0, "override") != true {
			t.Error("no nosniff")
		}
	})

	t.Run("DNS and the certificate", func(t *testing.T) {
		z := p.one(t, "aws_route53_zone")
		if z["name"] != "vramless.com" {
			t.Errorf("zone = %v", z["name"])
		}
		// A and AAAA for the bare domain and www.
		if n := len(p.managed("aws_route53_record")); n != 4+2 { // 4 aliases + 2 validation records
			t.Errorf("%d DNS records, want 6", n)
		}
		cert := p.one(t, "aws_acm_certificate")
		if cert["domain_name"] != "vramless.com" || !slices.Contains(toStrings(cert["subject_alternative_names"]), "www.vramless.com") || cert["validation_method"] != "DNS" {
			t.Errorf("certificate = %v", cert)
		}
	})

	t.Run("the tags", func(t *testing.T) {
		for _, r := range p.ResourceChanges {
			if r.Mode != "managed" || slices.Contains(siteUntagged, r.Type) {
				continue
			}
			tags, ok := r.Change.After["tags_all"].(map[string]any)
			if !ok {
				t.Errorf("%s: no tags", r.Address)
				continue
			}
			if tags["vramless:site"] != "true" || tags["vramless:version"] != "v0.0.1-test" {
				t.Errorf("%s: tags %v", r.Address, tags)
			}
			// The stacks' tags mean "bills until deleted": make cloud-leaks must not list the site.
			for _, k := range []string{"vramless:managed", "vramless:stack"} {
				if _, ok := tags[k]; ok {
					t.Errorf("%s: has the tag %s that make cloud-leaks looks for", r.Address, k)
				}
			}
		}
	})

	t.Run("nothing bills while idle but the zone", func(t *testing.T) {
		for _, r := range p.ResourceChanges {
			if r.Mode == "managed" && forbidden.MatchString(r.Type) {
				t.Errorf("%s bills while nothing is asked", r.Address)
			}
		}
		for _, typ := range []string{"aws_wafv2_web_acl", "aws_cloudfront_distribution_tenant", "aws_kms_key"} {
			if n := len(p.managed(typ)); n != 0 {
				t.Errorf("%s: %d planned, each adds a monthly fee the plan doesn't mention", typ, n)
			}
		}
	})
}

// The deploy role's trust and policy hold unknown values until apply (the OIDC
// provider's and the distribution's ARNs), so the plan can't show them: read the
// source for what they allow.
func TestSiteDeployRoleIsNarrow(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "deploy", "terraform", "site", "github-oidc.tf"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	for _, want := range []string{
		`:environment:${var.github_environment}`, // only the production environment
		`"sts.amazonaws.com"`,
		`token.actions.githubusercontent.com:sub`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the trust policy lacks %q", want)
		}
	}
	if strings.Contains(text, `StringLike`) {
		t.Error("the trust policy uses StringLike: a wildcard could let another repository or environment in")
	}
	// Every action the role may take.
	actions := regexp.MustCompile(`actions\s*=\s*\[([^\]]*)\]`).FindAllStringSubmatch(text, -1)
	var got []string
	for _, a := range actions {
		for _, s := range strings.Split(a[1], ",") {
			if s = strings.Trim(strings.TrimSpace(s), `"`); s != "" && s != "sts:AssumeRoleWithWebIdentity" {
				got = append(got, s)
			}
		}
	}
	slices.Sort(got)
	want := []string{"cloudfront:CreateInvalidation", "cloudfront:GetInvalidation", "s3:DeleteObject", "s3:GetObject", "s3:ListBucket", "s3:PutObject"}
	if !slices.Equal(got, want) {
		t.Errorf("the deploy role may %v, want exactly %v", got, want)
	}
	if regexp.MustCompile(`resources\s*=\s*\[\s*"\*"`).MatchString(text) {
		t.Error("a statement applies to every resource")
	}
}
