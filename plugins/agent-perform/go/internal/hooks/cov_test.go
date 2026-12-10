package hooks

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"agentperform/internal/common"
	"agentperform/internal/ojson"
)

// fakeEngine stands in for podman: it records its arguments, one call per line.
func fakeEngine(t *testing.T) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	eng := filepath.Join(dir, "podman")
	os.WriteFile(eng, []byte("#!/bin/sh\necho \"$*\" >> "+calls+"\n"), 0o755)
	old := Engine
	Engine = func() string { return eng }
	t.Cleanup(func() { Engine = old })
	return calls
}

func TestEnsureDashboardLeavesCurrentOneAlone(t *testing.T) {
	home := tempHome(t)
	fakeEngine(t)
	t.Setenv("AP_PLUGIN_ROOT", "/plugin/root")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-AP-Container", "1")
		w.Header().Set("X-AP-Version", common.Version)
	}))
	defer srv.Close()
	old := DashURL
	DashURL = srv.URL
	t.Cleanup(func() { DashURL = old })
	if EnsureDashboard() != 0 {
		t.Fatal("must return 0")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "agent-perform-dashboard.log")); err == nil {
		t.Error("a current dashboard must not be relaunched")
	}
}

func TestEnsureDashboardSkipsOptimizeChild(t *testing.T) {
	home := tempHome(t)
	t.Setenv("CLAUDE_AP_CHILD", "1")
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()
	old := DashURL
	DashURL = srv.URL
	t.Cleanup(func() { DashURL = old })
	EnsureDashboard()
	if hit {
		t.Error("the optimize page's claude -p child must not probe or replace the dashboard")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "agent-perform-dashboard.log")); err == nil {
		t.Error("the optimize page's claude -p child must not launch a dashboard")
	}
}

func TestKillListenerTermsListeningPids(t *testing.T) {
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- sleeper.Wait() }()
	t.Cleanup(func() { sleeper.Process.Kill() })
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "lsof"), []byte("#!/bin/sh\necho "+strconv.Itoa(sleeper.Process.Pid)+"\necho notapid\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	killListener(8799)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "terminated") {
			t.Errorf("wait = %v, want killed by SIGTERM", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("listener was not terminated")
	}
}

func TestScrubJSONOnlyRewritesWhenChanged(t *testing.T) {
	dir := t.TempDir()
	strip := func(v any) {
		ojson.Obj(v).Set("secret", "")
	}
	scrubJSON(filepath.Join(dir, "missing.json"), strip) // no file: nothing happens
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("not json"), 0o644)
	scrubJSON(bad, strip)
	if b, _ := os.ReadFile(bad); string(b) != "not json" {
		t.Errorf("bad json must stay: %q", b)
	}
	p := filepath.Join(dir, "a.json")
	os.WriteFile(p, []byte(`{"keep": 1, "secret": "x"}`), 0o644)
	scrubJSON(p, strip)
	if b, _ := os.ReadFile(p); strings.Contains(string(b), `"x"`) || !strings.Contains(string(b), "keep") {
		t.Errorf("scrubbed = %q", b)
	}
	st1, _ := os.Stat(p)
	time.Sleep(10 * time.Millisecond)
	scrubJSON(p, strip)
	if st2, _ := os.Stat(p); !st2.ModTime().Equal(st1.ModTime()) {
		t.Error("an unchanged file must not be rewritten")
	}
}

func TestAppendLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "l.log")
	appendLog(p, "a\n")
	appendLog(p, "b\n")
	if b, _ := os.ReadFile(p); string(b) != "a\nb\n" {
		t.Errorf("log = %q", b)
	}
	appendLog(filepath.Join(t.TempDir(), "no", "dir", "l.log"), "x") // unwritable: silently dropped
}

func TestEnsureDashboardLeavesManagedContainerAlone(t *testing.T) {
	home := tempHome(t)
	fakeEngine(t)
	os.MkdirAll(filepath.Dir(ContainerOnlyFile()), 0o755)
	os.WriteFile(ContainerOnlyFile(), nil, 0o644)
	t.Setenv("AP_PLUGIN_ROOT", "/plugin/root")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-AP-Root", "/opt/agent-perform")
		w.Header().Set("X-AP-Container", "1")
	}))
	defer srv.Close()
	old := DashURL
	DashURL = srv.URL
	t.Cleanup(func() { DashURL = old })
	if EnsureDashboard() != 0 {
		t.Fatal("must return 0")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "agent-perform-dashboard.log")); err == nil {
		t.Error("on a container-only machine a running container of any version stays: its deploys pick the version")
	}
}

func TestEnsureDashboardContainerOnlyStartsNothing(t *testing.T) {
	home := tempHome(t)
	t.Setenv("AP_PLUGIN_ROOT", "/plugin/root")
	os.MkdirAll(filepath.Dir(ContainerOnlyFile()), 0o755)
	os.WriteFile(ContainerOnlyFile(), nil, 0o644)
	old := DashURL
	DashURL = "http://127.0.0.1:1" // nothing answers: the container is down
	t.Cleanup(func() { DashURL = old })
	if EnsureDashboard() != 0 {
		t.Fatal("must return 0")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "agent-perform-dashboard.log")); err == nil {
		t.Error("a container-only machine must not start the dashboard on the host")
	}
}

func TestEnsureDashboardReplacesOtherVersionContainer(t *testing.T) {
	home := tempHome(t)
	calls := fakeEngine(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-AP-Container", "1")
		w.Header().Set("X-AP-Version", "0.0.1")
	}))
	defer srv.Close()
	old := DashURL
	DashURL = srv.URL
	t.Cleanup(func() { DashURL = old })
	EnsureDashboard()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(calls); err == nil && strings.Contains(string(b), "run -d") {
			got = string(b)
			break
		}
	}
	if !strings.Contains(got, "rm -f agent-perform-dashboard") || !strings.Contains(got, "run -d --name agent-perform-dashboard") ||
		!strings.Contains(got, DashImage+":"+common.Version) {
		t.Errorf("the container of another version is not replaced by this version's; engine calls:\n%s", got)
	}
	if !strings.Contains(got, "-v "+filepath.Join(home, ".claude")+":"+filepath.Join(home, ".claude")) {
		t.Errorf("~/.claude is not mounted at its own path:\n%s", got)
	}
}

func TestNudgeNamesAnEngineToInstall(t *testing.T) {
	tempHome(t)
	old := Engine
	Engine = func() string { return "" }
	t.Cleanup(func() { Engine = old })
	out := captureStdout(t, func() { Nudge() })
	if !strings.Contains(out, "Podman") || !strings.Contains(out, "Docker Desktop") {
		t.Errorf("without Podman or Docker the user is not told what to install:\n%s", out)
	}
}

func TestDashRunArgsMountsLinkedSkills(t *testing.T) {
	home := t.TempDir()
	shared := filepath.Join(home, ".config", "skillshare", "skills", "grill")
	os.MkdirAll(shared, 0o755)
	os.MkdirAll(filepath.Join(home, ".claude", "skills"), 0o755)
	os.Symlink(shared, filepath.Join(home, ".claude", "skills", "grill"))
	args := strings.Join(dashRunArgs(home, DashImage+":9.9.9", "Asia/Taipei", 8787), " ")
	d := filepath.Join(home, ".config", "skillshare", "skills")
	for _, want := range []string{"-p 127.0.0.1:8787:8787", "-v " + d + ":" + d + ":ro", DashImage + ":9.9.9 8787", "TZ=Asia/Taipei"} {
		if !strings.Contains(args, want) {
			t.Errorf("run args lack %q:\n%s", want, args)
		}
	}
}

func TestPinnedImageRollsBack(t *testing.T) {
	tempHome(t)
	calls := fakeEngine(t)
	os.MkdirAll(filepath.Dir(PinFile()), 0o755)
	os.WriteFile(PinFile(), []byte(DashImage+":2.1.7\n"), 0o644)
	pinned := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-AP-Container", "1")
		w.Header().Set("X-AP-Version", "2.1.7")
	}))
	defer pinned.Close()
	old := DashURL
	DashURL = pinned.URL
	t.Cleanup(func() { DashURL = old })
	EnsureDashboard()
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(calls); len(b) > 0 {
		t.Errorf("the pinned version is running, yet the engine was called:\n%s", b)
	}
	DashURL = "http://127.0.0.1:1"
	EnsureDashboard()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(calls); err == nil && strings.Contains(string(b), "run -d") {
			got = string(b)
			break
		}
	}
	if !strings.Contains(got, DashImage+":2.1.7 8787") {
		t.Errorf("a stopped dashboard does not come back as the pinned image:\n%s", got)
	}
}

func TestEngineForwardersAreNeverKilled(t *testing.T) {
	for comm, want := range map[string]bool{
		"/opt/homebrew/Cellar/podman/6.2.1/libexec/podman/gvproxy":   true,
		"/opt/podman/bin/gvproxy":                                    true,
		"com.docker.backend":                                         true,
		"/Applications/Docker.app/Contents/MacOS/com.docker.backend": true,
		"vpnkit": true,
		"/Users/x/.claude/plugins/cache/m/agent-perform/2.0.3/bin/ap": false,
	} {
		if isEngineProcess(comm) != want {
			t.Errorf("isEngineProcess(%q) = %v, want %v", comm, !want, want)
		}
	}
}

func TestLinkedDirsNeverMountHome(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.WriteFile(filepath.Join(home, "CLAUDE.md"), nil, 0o644)
	os.Symlink(filepath.Join(home, "CLAUDE.md"), filepath.Join(home, ".claude", "CLAUDE.md"))
	if d := linkedDirs(home); len(d) != 0 {
		t.Errorf("a link to a file directly in $HOME must not mount all of $HOME: %v", d)
	}
}

func TestBrokenContainerOfTheRightImageIsReplaced(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	eng := filepath.Join(dir, "podman")
	ref := DashImage + ":" + common.Version
	os.WriteFile(eng, []byte("#!/bin/sh\necho \"$*\" >> "+calls+"\ncase \"$1 $2\" in\n\"container inspect\") echo '"+ref+" 8787' ;;\n\"start \"*|start*) exit 125 ;;\nesac\n"), 0o755)
	old := Engine
	Engine = func() string { return eng }
	t.Cleanup(func() { Engine = old })
	oldURL := DashURL
	DashURL = "http://127.0.0.1:1"
	t.Cleanup(func() { DashURL = oldURL })
	EnsureDashboard()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(calls); err == nil && strings.Contains(string(b), "run -d") {
			got = string(b)
			break
		}
	}
	if !strings.Contains(got, "start agent-perform-dashboard") || !strings.Contains(got, "rm -f agent-perform-dashboard") || !strings.Contains(got, "run -d") {
		t.Errorf("a container of the right image that will not start is not replaced:\n%s", got)
	}
}

func TestTokenReachesTheContainerOnlyAsAnEnvironmentVariable(t *testing.T) {
	home := tempHome(t)
	args := strings.Join(dashRunArgs(home, DashImage+":9.9.9", "UTC", 8787, "--secret", TokenSecret+",type=env,target=CLAUDE_CODE_OAUTH_TOKEN"), " ")
	if !strings.Contains(args, "--secret "+TokenSecret+",type=env,target=CLAUDE_CODE_OAUTH_TOKEN "+DashImage) {
		t.Errorf("the token secret is not passed before the image:\n%s", args)
	}
	if strings.Contains(args, "--env-file") || strings.Contains(args, "sk-ant") {
		t.Errorf("the token must reach the container only as an environment variable from a secret:\n%s", args)
	}
	t.Setenv(TokenEnv, "sk-ant-oat01-test")
	extra, env, ok := tokenArgs("/usr/local/bin/docker")
	if !ok || env != "sk-ant-oat01-test" || strings.Join(extra, " ") != "-e CLAUDE_CODE_OAUTH_TOKEN" {
		t.Errorf("docker: args %v env %q ok %v; want the variable passed by name only", extra, env, ok)
	}
	t.Setenv(TokenEnv, "")
	if _, _, ok := tokenArgs("/usr/local/bin/docker"); ok {
		t.Error("without a secret or the variable there is no token to pass")
	}
}

func TestContainerOnAnotherPortIsReplaced(t *testing.T) {
	tempHome(t)
	t.Setenv("AGENT_PERFORM_PORT", "9100")
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	eng := filepath.Join(dir, "podman")
	ref := DashImage + ":" + common.Version
	// The running container is the right image, but was made for 8787.
	os.WriteFile(eng, []byte("#!/bin/sh\necho \"$*\" >> "+calls+"\ncase \"$1 $2\" in\n\"container inspect\") echo '"+ref+" 8787' ;;\nesac\n"), 0o755)
	old := Engine
	Engine = func() string { return eng }
	t.Cleanup(func() { Engine = old })
	oldURL := DashURL
	DashURL = "http://127.0.0.1:1"
	t.Cleanup(func() { DashURL = oldURL })
	EnsureDashboard()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(calls); err == nil && strings.Contains(string(b), "run -d") {
			got = string(b)
			break
		}
	}
	if strings.Contains(got, "start agent-perform-dashboard") || !strings.Contains(got, "-p 127.0.0.1:9100:9100") || !strings.Contains(got, "agent-perform.port=9100") {
		t.Errorf("a container made for another port must be replaced on the new one:\n%s", got)
	}
}
