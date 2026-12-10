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
	t.Setenv("AGENT_PERFORM_PORT", "80")
	if p := DashPort(); p != 9001 {
		t.Errorf("a port below 1024 is ignored, got %d", p)
	}
}
