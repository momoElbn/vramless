package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/momoElbn/vramless/internal/backend"
)

// parseRequest reads what the gateway needs from a completion request body
// and returns the request to forward. The body is forwarded unchanged,
// except that streamed calls get stream_options.include_usage = true. Its
// errors are the client's: answer them with 400.
func parseRequest(path string, body []byte) (*backend.Request, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil || top == nil {
		return nil, errors.New("the body must be a JSON object")
	}
	req := &backend.Request{Path: path, Body: body}

	if err := json.Unmarshal(top["model"], &req.Model); err != nil || req.Model == "" {
		return nil, errors.New(`"model" must be a non-empty string`)
	}
	if raw, ok := top["stream"]; ok {
		var stream *bool
		if err := json.Unmarshal(raw, &stream); err != nil {
			return nil, errors.New(`"stream" must be true or false`)
		}
		req.Stream = stream != nil && *stream
	}
	if req.Stream {
		b, err := injectIncludeUsage(body)
		if err != nil {
			return nil, err
		}
		req.Body = b
	}
	return req, nil
}

// injectIncludeUsage returns body with stream_options.include_usage set to
// true, so that the backend reports token usage at the end of the stream.
// Every other byte is kept.
func injectIncludeUsage(body []byte) ([]byte, error) {
	return editMember(body, "stream_options", func(opts []byte) ([]byte, error) {
		if opts == nil || string(opts) == "null" {
			return []byte(`{"include_usage":true}`), nil
		}
		if opts[0] != '{' {
			return nil, errors.New(`"stream_options" must be an object`)
		}
		return editMember(opts, "include_usage", func([]byte) ([]byte, error) {
			return []byte("true"), nil
		})
	})
}

// editMember returns the JSON object obj with the value of each member
// named key replaced by edit(old value). If there is no such member, it adds
// one with the value edit(nil) after the last member. Every other byte of
// obj is kept: member order, whitespace and number formatting.
func editMember(obj []byte, key string, edit func(old []byte) ([]byte, error)) ([]byte, error) {
	type span struct{ start, end int }
	var spans []span
	dec := json.NewDecoder(bytes.NewReader(obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	members := 0
	insertAt := int(dec.InputOffset()) // after the last member, or after "{"
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("parse JSON: %w", err)
		}
		name, ok := tok.(string)
		if !ok {
			return nil, errors.New("parse JSON: object key is not a string")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("parse JSON: %w", err)
		}
		// The decoder's offset is now just after the value, and the raw
		// value is exactly the source bytes, without surrounding space.
		end := int(dec.InputOffset())
		if name == key {
			spans = append(spans, span{end - len(value), end})
		}
		members++
		insertAt = end
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("parse JSON: unterminated object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse JSON: data after the object")
	}

	var out bytes.Buffer
	if len(spans) == 0 {
		value, err := edit(nil)
		if err != nil {
			return nil, err
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, fmt.Errorf("encode key: %w", err)
		}
		out.Write(obj[:insertAt])
		if members > 0 {
			out.WriteByte(',')
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
		out.Write(obj[insertAt:])
		return out.Bytes(), nil
	}
	prev := 0
	for _, s := range spans {
		value, err := edit(obj[s.start:s.end])
		if err != nil {
			return nil, err
		}
		out.Write(obj[prev:s.start])
		out.Write(value)
		prev = s.end
	}
	out.Write(obj[prev:])
	return out.Bytes(), nil
}
