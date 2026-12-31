package conformance

import (
	"fmt"
	"math"
	"strconv"
)

// schema is the part of JSON Schema that opencode's tools use, but for its
// limits on values and on further keys: those are opencode's to refuse.
type schema struct {
	Type       string            `json:"type"`
	Properties map[string]schema `json:"properties"`
	Required   []string          `json:"required"`
	Items      *schema           `json:"items"`
}

// check returns the first value that hasn't the type the schema asks for, or
// the first required key that is missing.
func (s schema) check(at string, v any) error {
	name := at
	if name == "" {
		name = "the arguments"
	}
	ok := false
	switch s.Type {
	case "object":
		var obj map[string]any
		if obj, ok = v.(map[string]any); !ok {
			break
		}
		for _, k := range s.Required {
			if _, has := obj[k]; !has {
				return fmt.Errorf("%s: %q is missing", name, k)
			}
		}
		for k, p := range s.Properties {
			got, has := obj[k]
			if !has {
				continue
			}
			if at != "" {
				k = at + "." + k
			}
			if err := p.check(k, got); err != nil {
				return err
			}
		}
	case "array":
		var list []any
		if list, ok = v.([]any); !ok || s.Items == nil {
			break
		}
		for i, x := range list {
			if err := s.Items.check(at+"["+strconv.Itoa(i)+"]", x); err != nil {
				return err
			}
		}
	case "string":
		_, ok = v.(string)
	case "boolean":
		_, ok = v.(bool)
	case "integer":
		var n float64
		n, ok = v.(float64)
		ok = ok && n == math.Trunc(n)
	default:
		return fmt.Errorf("%s: the checker doesn't know the type %q", name, s.Type)
	}
	if !ok {
		return fmt.Errorf("%s: want %s, got %s", name, s.Type, kind(v))
	}
	return nil
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case []any:
		return "array"
	}
	return "object"
}
