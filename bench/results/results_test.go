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
