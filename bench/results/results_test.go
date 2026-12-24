package results

import (
	"testing"
	"testing/fstest"
)

func TestNewestFrontier(t *testing.T) {
	// Made-up scores: only the choice of file is tested.
	fsys := fstest.MapFS{
		"frontier-models-2026-12-01.json": {Data: []byte(`{"date": "2026-12-01", "version": "2.0", "models": {}}`)},
		"frontier-models-2026-12-15.json": {Data: []byte(`{"date": "2026-12-15", "version": "2.1", "models": {"m": {"score": 1.5}}}`)},
		"coldstart-2026-12-20.json":       {Data: []byte(`{}`)},
	}
	f, err := newestFrontier(fsys)
	if err != nil || f == nil || f.Version != "2.1" || *f.Models["m"].Score != 1.5 {
		t.Fatalf("newest = %+v, %v; want the 2026-12-15 file", f, err)
	}
	if f, err := newestFrontier(fstest.MapFS{"coldstart.json": {}}); f != nil || err != nil {
		t.Errorf("without a frontier file: %+v, %v; want nil, nil", f, err)
	}
	bad := fstest.MapFS{"frontier-models-2026-12-15.json": {Data: []byte(`{"date": "2026-12-14"}`)}}
	if _, err := newestFrontier(bad); err == nil {
		t.Error("a file whose date isn't its name's was read")
	}
}

// The committed files, if any, read.
func TestCommittedFrontier(t *testing.T) {
	if _, err := NewestFrontier(); err != nil {
		t.Fatal(err)
	}
}

func TestNewestCoding(t *testing.T) {
	fsys := fstest.MapFS{
		"frontier-coding-2026-12-01.json": {Data: []byte(`{"date":"2026-12-01","models":{}}`)},
		"frontier-coding-2026-12-16.json": {Data: []byte(`{"source":"Epoch AI","date":"2026-12-16","models":{"sonnet":{"score":97.8,"version":"claude-sonnet-5-5_max"},"ergo":{"score":null}}}`)},
	}
	c, err := newestCoding(fsys)
	if err != nil || c == nil || c.Date != "2026-12-16" || *c.Models["sonnet"].Score != 97.8 || c.Models["ergo"].Score != nil {
		t.Fatalf("newestCoding = %+v, %v", c, err)
	}
	for name, body := range map[string]string{
		"frontier-coding-2026-12-17.json": `{"date":"2026-12-01","models":{}}`,
		"frontier-coding-2026-12-18.json": `{"date":"2026-12-18","models":{"x":{"score":143}}}`,
	} {
		if _, err := newestCoding(fstest.MapFS{name: {Data: []byte(body)}}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if c, err := newestCoding(fstest.MapFS{}); c != nil || err != nil {
		t.Errorf("no file: %v, %v", c, err)
	}
	if _, err := NewestCoding(); err != nil {
		t.Errorf("the committed coding result: %v", err)
	}
}

func TestNewestCapability(t *testing.T) {
	fsys := fstest.MapFS{
		"frontier-capability-2026-12-16.json": {Data: []byte(`{"date":"2026-12-16","models":{}}`)},
		"frontier-capability-2026-12-17.json": {Data: []byte(`{"source":"Epoch AI","index":"Epoch Capabilities Index","date":"2026-12-17","models":{"ergo":{"score":157.71,"name":"Amazon Ergo"}}}`)},
		"frontier-models-2026-12-18.json":     {Data: []byte(`{"date":"2026-12-18","models":{}}`)},
	}
	f, err := newestIndex(fsys, CapabilityPrefix)
	if err != nil || f == nil || f.Date != "2026-12-17" || *f.Models["ergo"].Score != 157.71 {
		t.Fatalf("newest = %+v, %v", f, err)
	}
	// The committed one loads.
	if f, err := NewestCapability(); err != nil || f == nil || f.Models["ergo"].Score == nil {
		t.Errorf("committed: %+v, %v", f, err)
	}
}

// The committed team-capacity result is what admission enforces, so it has to
// be read, and to say what was measured.
func TestNewestTeamCapacity(t *testing.T) {
	tc, err := NewestTeamCapacity()
	if err != nil || tc == nil {
		t.Fatalf("team capacity = %v, %v", tc, err)
	}
	if tc.Units <= 0 || tc.Model == "" || tc.Instance == "" {
		t.Errorf("team capacity = %+v", tc)
	}
}
