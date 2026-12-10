//go:build !darwin

package dash

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBirthTimeInContainer(t *testing.T) {
	dir := t.TempDir()
	jsonl := filepath.Join(dir, "s.jsonl")
	os.WriteFile(jsonl, []byte(`{"type":"summary","summary":"x"}`+"\n"+`{"type":"user","timestamp":"2026-12-01T03:04:05.678Z"}`+"\n"+`{"type":"assistant","timestamp":"2026-12-02T00:00:00Z"}`+"\n"), 0o644)
	st, _ := os.Stat(jsonl)
	want := float64(time.Date(2026, 12, 1, 3, 4, 5, 678e6, time.UTC).UnixNano()) / 1e9
	if got := birthTime(jsonl, st); got != want {
		t.Errorf("transcript born %v, want its first timestamp %v", got, want)
	}

	other := filepath.Join(dir, "SKILL.md")
	os.WriteFile(other, []byte("x"), 0o644)
	mod := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(other, mod, mod)
	st, _ = os.Stat(other)
	if got := birthTime(other, st); got != float64(mod.UnixNano())/1e9 {
		t.Errorf("non-transcript born %v, want its mtime", got)
	}

	empty := filepath.Join(dir, "e.jsonl")
	os.WriteFile(empty, []byte(`{"type":"summary"}`+"\n"), 0o644)
	os.Chtimes(empty, mod, mod)
	st, _ = os.Stat(empty)
	if got := birthTime(empty, st); got != float64(mod.UnixNano())/1e9 {
		t.Errorf("transcript without a timestamp born %v, want its mtime", got)
	}
}
