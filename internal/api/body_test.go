package api

import (
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
)

func TestInjectIncludeUsage(t *testing.T) {
	const inject = `"stream_options":{"include_usage":true}`
	tests := []struct {
		name, in, want string
	}{
		{"added at the end", `{"model":"m","stream":true}`, `{"model":"m","stream":true,` + inject + `}`},
		{
			"formatting kept",
			"{ \"model\" : \"m\" ,\n  \"stream\" : true , \"n\" : 1.50e2 ,\"s\":\"é\\u00e9\"  }\n",
			"{ \"model\" : \"m\" ,\n  \"stream\" : true , \"n\" : 1.50e2 ,\"s\":\"é\\u00e9\"," + inject + "  }\n",
		},
		{"empty object", `{}`, `{` + inject + `}`},
		{"empty object with space", "{ \n}", "{" + inject + " \n}"},
		{"null options", `{"stream_options":null,"stream":true}`, `{"stream_options":{"include_usage":true},"stream":true}`},
		{"empty options", `{"stream_options":{},"stream":true}`, `{"stream_options":{"include_usage":true},"stream":true}`},
		{
			"other options kept",
			`{"stream_options": {"continuous_usage_stats": true}, "stream":true}`,
			`{"stream_options": {"continuous_usage_stats": true,"include_usage":true}, "stream":true}`,
		},
		{"false becomes true", `{"stream_options":{"include_usage": false}}`, `{"stream_options":{"include_usage": true}}`},
		{"already true", `{"stream_options":{ "include_usage" :true },"stream":true}`, `{"stream_options":{ "include_usage" :true },"stream":true}`},
		{
			"duplicates all set",
			`{"stream_options":{"include_usage":false},"stream_options":null}`,
			`{"stream_options":{"include_usage":true},"stream_options":{"include_usage":true}}`,
		},
		{
			"nested keys untouched",
			`{"messages":[{"role":"user","content":"x","stream_options":1}],"tools":[{"stream_options":{}}],"stream":true}`,
			`{"messages":[{"role":"user","content":"x","stream_options":1}],"tools":[{"stream_options":{}}],"stream":true,` + inject + `}`,
		},
		{"escaped key", `{"stream_options":{}}`, `{"stream_options":{"include_usage":true}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := injectIncludeUsage([]byte(tt.in))
			if err != nil {
				t.Fatalf("injectIncludeUsage(%q): %v", tt.in, err)
			}
			if string(got) != tt.want {
				t.Errorf("injectIncludeUsage(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestInjectIncludeUsageErrors(t *testing.T) {
	for _, in := range []string{
		`{"stream_options":"yes"}`,
		`{"stream_options":[true]}`,
		`[]`,
		`{"a":1} {"b":2}`,
		`{"a":}`,
		`{"a":1`,
		``,
	} {
		if got, err := injectIncludeUsage([]byte(in)); err == nil {
			t.Errorf("injectIncludeUsage(%q) = %q, want an error", in, got)
		}
	}
}

func TestParseRequest(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantModel  string
		wantStream bool
		wantBody   string
	}{
		{"non-streamed body untouched", `{"model":"m", "stream":false, "x":1}`, "m", false, `{"model":"m", "stream":false, "x":1}`},
		{"stream absent", `{"model":"m"}`, "m", false, `{"model":"m"}`},
		{"stream null", `{"model":"m","stream":null}`, "m", false, `{"model":"m","stream":null}`},
		{"streamed", `{"model":"m","stream":true}`, "m", true, `{"model":"m","stream":true,"stream_options":{"include_usage":true}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := parseRequest(backend.PathChatCompletions, []byte(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			if req.Path != backend.PathChatCompletions || req.Model != tt.wantModel || req.Stream != tt.wantStream || string(req.Body) != tt.wantBody {
				t.Errorf("parseRequest = %+v (body %q)", req, req.Body)
			}
		})
	}
}

func TestParseRequestErrors(t *testing.T) {
	for in, want := range map[string]string{
		`not json`:                     "JSON object",
		`null`:                         "JSON object",
		`["model"]`:                    "JSON object",
		`{"stream":true}`:              `"model"`,
		`{"model":""}`:                 `"model"`,
		`{"model":7}`:                  `"model"`,
		`{"model":"m","stream":"yes"}`: `"stream"`,
		`{"model":"m","stream":1}`:     `"stream"`,
		`{"model":"m","stream":true,"stream_options":"x"}`: `"stream_options"`,
	} {
		_, err := parseRequest(backend.PathCompletions, []byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseRequest(%q) = %v, want an error about %s", in, err, want)
		}
	}
}
