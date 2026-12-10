package common

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDashPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_PERFORM_PORT", "")
	if p := DashPort(); p != 8787 {
		t.Errorf("default port %d, want 8787", p)
	}
	os.MkdirAll(filepath.Join(home, ".config", "agent-perform"), 0o755)
	os.WriteFile(filepath.Join(home, ".config", "agent-perform", "port"), []byte("9001\n"), 0o644)
	if p := DashPort(); p != 9001 {
		t.Errorf("port file says 9001, got %d", p)
	}
	t.Setenv("AGENT_PERFORM_PORT", "9002")
	if p, u := DashPort(), DashURL(); p != 9002 || u != "http://127.0.0.1:9002" {
		t.Errorf("the variable wins over the file: %d %s", p, u)
	}
	for _, bad := range []string{"80", "+9004", "90 04", "70000", "x"} {
		t.Setenv("AGENT_PERFORM_PORT", bad)
		if p := DashPort(); p != 9001 {
			t.Errorf("AGENT_PERFORM_PORT=%q is not a port and must fall back to the file, got %d", bad, p)
		}
	}
	for in, want := range map[string]int{" 9003\n": 9003, "09005": 9005} {
		t.Setenv("AGENT_PERFORM_PORT", in)
		if p := DashPort(); p != want {
			t.Errorf("AGENT_PERFORM_PORT=%q gives %d, want %d", in, p, want)
		}
	}
}
