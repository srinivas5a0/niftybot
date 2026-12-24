package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenLogFileAppendsToDateNamedFile(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2025, time.June, 8, 12, 0, 0, 0, ist)
	path := filepath.Join(dir, "2025-06-08.log")

	for _, line := range []string{"first\n", "second\n"} {
		file, err := openLogFile(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString(line); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "first\nsecond\n" {
		t.Fatalf("log contents = %q, want appended lines", got)
	}
}
