package opencode

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// parseJSONC parses JSON that may have // and /* */ comments and trailing
// commas, which opencode accepts in opencode.jsonc. It reports whether it
// saw a comment.
func parseJSONC(data []byte) (v any, hadComments bool, err error) {
	clean, hadComments := stripJSONC(data)
	dec := json.NewDecoder(bytes.NewReader(clean))
	if err := dec.Decode(&v); err != nil {
		return nil, false, fmt.Errorf("parse config file: %w", err)
	}
	if dec.More() {
		return nil, false, fmt.Errorf("parse config file: unexpected data after the JSON value")
	}
	return v, hadComments, nil
}

// stripJSONC removes comments and trailing commas outside strings. Removed
// comments become nothing, a removed comma becomes a space, so offsets in
// parse errors stay close.
func stripJSONC(in []byte) (out []byte, hadComments bool) {
	out = make([]byte, 0, len(in))
	for i := 0; i < len(in); {
		c := in[i]
		switch {
		case c == '"':
			j := i + 1
			for j < len(in) && in[j] != '"' {
				if in[j] == '\\' {
					j++
				}
				j++
			}
			end := min(j+1, len(in))
			out = append(out, in[i:end]...)
			i = end
		case c == '/' && i+1 < len(in) && in[i+1] == '/':
			hadComments = true
			for i < len(in) && in[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(in) && in[i+1] == '*':
			hadComments = true
			end := bytes.Index(in[i+2:], []byte("*/"))
			if end < 0 {
				i = len(in)
			} else {
				i += end + 4
			}
		case c == ',' && trailingComma(in, i+1):
			out = append(out, ' ')
			i++
		default:
			out = append(out, c)
			i++
		}
	}
	return out, hadComments
}

// trailingComma reports whether the next token after in[i:], skipping white
// space and comments, is a closing bracket or brace.
func trailingComma(in []byte, i int) bool {
	for i < len(in) {
		switch c := in[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(in) && in[i+1] == '*':
			end := bytes.Index(in[i+2:], []byte("*/"))
			if end < 0 {
				return false
			}
			i += end + 4
		default:
			return c == '}' || c == ']'
		}
	}
	return false
}
