package wca

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestWCASyncSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		calls := 0
		runSyncLoop(ctx, func() {
			want := 15*time.Minute + time.Duration(calls)*time.Hour
			if got := time.Since(start); got != want {
				t.Fatalf("check %d at %v, want %v", calls, got, want)
			}
			calls++
			if calls == 25 {
				cancel()
			}
		})
		if calls != 25 {
			t.Fatalf("sync stopped after %d checks", calls)
		}
	})
}

func TestWCACleanupBeforeImport(t *testing.T) {
	s := syncer{currentDB: "wca_20261225"}
	m := ratingManifest{WCA: "wca_20261225", Previous: "wca_20261224"}
	names := []string{
		"wca_20261223", "wca_20261224", "wca_20261225", "wca_20261226", "wca_20261227",
		"cubing_pro", "mysql", "wca_rating_20200101", "wca_20200230", "wca_20261224_backup",
		"wca_2026122", "wca_2026122a", "20261223", "WCA_20200101",
	}
	got, err := s.expiredDatabases(names, m, "20261225")
	if err != nil || !slices.Equal(got, []string{"wca_20261223", "wca_20261224"}) {
		t.Fatalf("unexpected drop list before importing Dec 26: %v, %v", got, err)
	}
	// After several failed imports the current DB is old and the incomplete
	// Dec 26 DB should be reclaimed before checking the next export.
	got, err = s.expiredDatabases(names, m, "20261228")
	if err != nil || !slices.Equal(got, []string{"wca_20261223", "wca_20261224", "wca_20261226", "wca_20261227"}) {
		t.Fatalf("unexpected drop list after failed imports: %v, %v", got, err)
	}
}

func TestWCACleanupPreservesLiveDatabases(t *testing.T) {
	s := syncer{currentDB: "wca_20261225", activeDB: "wca_20261224"}
	m := ratingManifest{WCA: "wca_20261223", Previous: "wca_20261222"}
	names := []string{m.Previous, m.WCA, s.activeDB, s.currentDB}
	for _, status := range []string{"ready", "building", "failed"} {
		m.Status = status
		got, err := s.expiredDatabases(names, m, "20261228")
		if err != nil || !slices.Equal(got, []string{m.Previous}) {
			t.Fatalf("%s: unexpected drop list %v, %v", status, got, err)
		}
	}
	if got, err := s.expiredDatabases(names[:3], m, "20261228"); err == nil || len(got) != 0 {
		t.Fatalf("missing published database: %v, %v", got, err)
	}
}

func TestWCACleanupFilesUTC(t *testing.T) {
	s := syncer{DbPath: t.TempDir(), SyncPath: t.TempDir()}
	days := []string{"20261230", "20261231", "20270101", "20260230", "other"}
	for _, day := range days {
		if err := os.Mkdir(filepath.Join(s.DbPath, day), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.SyncPath, day+".zip"), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	// Without wca.txt no database deletion should be attempted.
	midnight := time.Date(2027, 1, 1, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	for _, now := range []time.Time{midnight.Add(-time.Second), midnight} {
		if err := s.clean(nil, ratingManifest{}, now); err != nil {
			t.Fatal(err)
		}
		for _, day := range days {
			for _, path := range []string{filepath.Join(s.DbPath, day), filepath.Join(s.SyncPath, day+".zip")} {
				_, err := os.Stat(path)
				if day == "20261230" && now == midnight {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("expired export still present: %s, %v", path, err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestWCASyncInvalidPointers(t *testing.T) {
	s := syncer{DbPath: t.TempDir(), SyncPath: t.TempDir()}
	for _, name := range []string{"", "cubing_pro", "wca_20261225_backup", "wca_20260230"} {
		if err := writeWCAPointer(s.DbPath, "wca.txt", []byte(name)); err != nil {
			t.Fatal(err)
		}
		if err := s.init(); err == nil {
			t.Fatalf("accepted invalid pointer %q", name)
		}
	}
	if err := writeWCAPointer(s.DbPath, "wca.txt", []byte("wca_20261225\n")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.DbPath, ratingFile), []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	var syntax *json.SyntaxError
	if err := s.sync(); !errors.As(err, &syntax) || s.currentDB != "wca_20261225" {
		t.Fatalf("expected invalid ratings to stop cleanup: %v, %q", err, s.currentDB)
	}
}
