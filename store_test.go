package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/denied-party-sanctions-screener/internal/screen"
)

func TestOpenStoreOnAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if !filepath.IsAbs(store.Path()) {
		t.Errorf("Path() = %q, want an absolute path", store.Path())
	}
	store.Read(func(r *screen.Register) {
		if len(r.Lists) != 0 || len(r.Log) != 0 || r.Settings.ReviewAt != screen.DefaultReviewAt {
			t.Errorf("fresh register %+v", r.Settings)
		}
	})
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("OpenStore created %s before anything was saved", path)
	}
}

func TestOpenStoreOnAnEmptyFileAndRubbish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("an empty file should load as an empty register: %v", err)
	}
	if err := os.WriteFile(path, []byte("this is not JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("rubbish accepted, or the error does not name the file: %v", err)
	}
}

func TestOpenStoreFillsDefaultsForAnOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"business":"Asha Exports"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(r *screen.Register) {
		if r.Settings.Business != "Asha Exports" || r.Settings.StrongAt != screen.DefaultStrongAt || r.Lists == nil || r.Log == nil {
			t.Errorf("not normalised: %+v", r.Settings)
		}
	})
}

func TestWriteIsAtomicAndAFailedEditSavesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *screen.Register) error {
		_, err := r.RecordScreening(screen.Request{Parties: []screen.Party{{Name: "Acme"}}}, clock)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := store.Write(func(r *screen.Register) error { return errors.New("refused") }); err == nil {
		t.Fatal("error swallowed")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a refused edit changed the file")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}
