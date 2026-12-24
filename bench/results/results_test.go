package results

import (
	"fmt"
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

// The committed team-capacity results are what admission enforces, so each has
// to be read, and to say what was measured.
func TestCommittedTeamCapacity(t *testing.T) {
	tc, err := NewestTeamCapacity("qwen4-35b-team-1m")
	if err != nil || tc == nil {
		t.Fatalf("team capacity = %v, %v", tc, err)
	}
	if tc.Units <= 0 || tc.Instance == "" {
		t.Errorf("team capacity = %+v", tc)
	}
	if tc, err := NewestTeamCapacity("a-model-nobody-measured"); tc != nil || err != nil {
		t.Errorf("an unmeasured model has %+v, %v", tc, err)
	}
}

func TestTeamCapacityIsTheModelsNewest(t *testing.T) {
	file := func(model, date string, units int) *fstest.MapFile {
		return &fstest.MapFile{Data: fmt.Appendf(nil, `{"model":%q,"date":%q,"units":%d}`, model, date, units)}
	}
	fsys := fstest.MapFS{
		"team-capacity-2026-12-24.json":   file("a", "2026-12-24", 10),
		"team-capacity-a-2026-12-26.json": file("a", "2026-12-26", 8),
		"team-capacity-b-2026-12-25.json": file("b", "2026-12-25", 4),
	}
	for model, want := range map[string]int{"a": 8, "b": 4} {
		if tc, err := newestTeamCapacity(fsys, model); err != nil || tc == nil || tc.Units != want {
			t.Errorf("%s: %+v, %v, want %d units", model, tc, err, want)
		}
	}
	for name, f := range map[string]*fstest.MapFile{
		"team-capacity-2026-12-27.json":   file("a", "2026-12-26", 8), // another date
		"team-capacity-b-2026-12-27.json": file("a", "2026-12-27", 8), // another model
		"team-capacity-a-2026-12-28.json": file("a", "2026-12-28", 0),
	} {
		if _, err := newestTeamCapacity(fstest.MapFS{name: f}, "a"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
