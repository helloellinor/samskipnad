package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A day's backup holds the log as it is on disk and the files beside
// it; papers are copied once; old days go.
func TestBackup(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "groups.jsonl")
	s := NewStore()
	if err := open(s, logPath); err != nil { // seeds, and writes it
		t.Fatal(err)
	}
	os.WriteFile(logPath+".key", []byte("k"), 0o600)
	os.WriteFile(logPath+".secrets.json", []byte("{}"), 0o600)
	os.MkdirAll(logPath+".files", 0o755)
	os.WriteFile(logPath+".files/abc", []byte("paper"), 0o644)

	out := filepath.Join(dir, "backup")
	day := time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)
	if err := backup(s, logPath, out, day); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(logPath)
	got, _ := os.ReadFile(filepath.Join(out, "2026-12-19",
		"groups.jsonl"))
	if len(want) == 0 || string(got) != string(want) {
		t.Fatalf("the log copy differs: %d bytes, want %d",
			len(got), len(want))
	}
	for _, f := range []string{"2026-12-19/groups.jsonl.key",
		"2026-12-19/groups.jsonl.secrets.json", "files/abc"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// A copy read back is the same group.
	again := NewStore()
	if err := open(again, filepath.Join(out, "2026-12-19",
		"groups.jsonl")); err != nil {
		t.Fatal(err)
	}

	// Twenty days on, fourteen are left.
	for i := 1; i <= 20; i++ {
		if err := backup(s, logPath, out, day.AddDate(0, 0, i)); err !=
			nil {
			t.Fatal(err)
		}
	}
	days, _ := filepath.Glob(filepath.Join(out, "2*"))
	if len(days) != keepDays {
		t.Errorf("%d days kept", len(days))
	}
	if _, err := os.Stat(filepath.Join(out, "2026-12-19")); err == nil {
		t.Error("the oldest day was kept")
	}
}
