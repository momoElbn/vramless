package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewSoloRefusesEmptyKey(t *testing.T) {
	if _, err := NewSolo(""); !errors.Is(err, ErrNoKey) {
		t.Fatalf("NewSolo(\"\") error = %v, want ErrNoKey", err)
	}
}

func TestCheck(t *testing.T) {
	s, err := NewSolo("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		header string
		want   error
	}{
		{"right key", "Bearer s3cret", nil},
		{"lower-case scheme", "bearer s3cret", nil},
		{"no header", "", ErrMissingKey},
		{"scheme only", "Bearer", ErrMissingKey},
		{"empty key", "Bearer   ", ErrMissingKey},
		{"basic auth", "Basic czNjcmV0", ErrMissingKey},
		{"wrong key", "Bearer nope", ErrWrongKey},
		{"prefix of key", "Bearer s3cre", ErrWrongKey},
		{"key with suffix", "Bearer s3cretX", ErrWrongKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/chat/completions", nil)
			if tt.header != "" {
				r.Header.Set("Authorization", tt.header)
			}
			if err := s.Check(r); !errors.Is(err, tt.want) {
				t.Errorf("Check(%q) = %v, want %v", tt.header, err, tt.want)
			}
		})
	}
}
