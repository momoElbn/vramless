package results

import (
	"testing"
	"testing/fstest"
)

func TestNewestCoding(t *testing.T) {
	fsys := fstest.MapFS{
		"coding-2026-12-01.json":          {Data: []byte(`{"date":"2026-12-01","models":{}}`)},
		"frontier-coding-2026-12-24.json": {Data: []byte(`{"date":"2026-12-24","models":{}}`)}, // an older benchmark's
		"coding-2026-12-16.json":          {Data: []byte(`{"source":"Someone","date":"2026-12-16","models":{"sonnet":{"score":97.8,"version":"Sonnet (max)"},"ergo":{"score":null}}}`)},
	}
	c, err := newestCoding(fsys)
	if err != nil || c == nil || c.Date != "2026-12-16" || *c.Models["sonnet"].Score != 97.8 || c.Models["ergo"].Score != nil {
		t.Fatalf("newestCoding = %+v, %v", c, err)
	}
	for name, body := range map[string]string{
		"coding-2026-12-17.json": `{"date":"2026-12-01","models":{}}`,
		"coding-2026-12-18.json": `{"date":"2026-12-18","models":{"x":{"score":143}}}`,
	} {
		if _, err := newestCoding(fstest.MapFS{name: {Data: []byte(body)}}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if c, err := newestCoding(fstest.MapFS{}); c != nil || err != nil {
		t.Errorf("no file: %v, %v", c, err)
	}
	if c, err := NewestCoding(); err != nil || c == nil {
		t.Errorf("the committed coding result: %v, %v", c, err)
	}
}
