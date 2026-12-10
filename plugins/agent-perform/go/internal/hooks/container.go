package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"agentperform/internal/common"
)

// DashImage is the dashboard's public image; its tag is the plugin version.
const DashImage = "ghcr.io/phelixtw/agent-perform-dashboard"

const dashContainer = "agent-perform-dashboard"

// engineDirs are where Podman and Docker Desktop put their CLIs when the hook's PATH lacks them.
var engineDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/Applications/Docker.app/Contents/Resources/bin"}

// Engine is the container CLI the dashboard runs under: podman, else docker; "" when neither is
// installed. Tests replace it.
var Engine = findEngine

func findEngine() string {
	if p, ok := os.LookupEnv("AP_ENGINE"); ok { // tests: a stub, or "" for none
		return p
	}
	for _, name := range []string{"podman", "docker"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		for _, d := range engineDirs {
			p := filepath.Join(d, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

// NoEngineMessage tells the user what to install; the dashboard has no host fallback.
const NoEngineMessage = "agent-perform's localhost dashboard runs in a container, and neither Podman nor Docker is installed. " +
	"Install one, then start a new Claude Code session: Podman (`brew install podman`, then `podman machine init` and `podman machine start`) " +
	"or Docker Desktop (https://www.docker.com/products/docker-desktop/). The Claude Mod above the prompt works without them."

// PinFile holds an image reference that replaces this version's image: a user rolling back writes the
// previous version's image there, and removing the file follows the plugin version again.
func PinFile() string { return filepath.Join(common.Home(), ".config", "agent-perform", "image") }

// dashImage is the image the dashboard runs and the version its /health then reports.
func dashImage(version string) (ref, want string) {
	if b, err := os.ReadFile(PinFile()); err == nil {
		if ref = strings.TrimSpace(string(b)); ref != "" {
			if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
				return ref, ref[i+1:]
			}
			return ref, ""
		}
	}
	return DashImage + ":" + version, version
}

// TokenSecret is the Podman secret that carries the Optimize page's claude -p login into the container.
const TokenSecret = "agent-perform-claude-token"

// TokenEnv is the host variable a Docker user sets instead: plain `docker run` has no secrets, and setting
// CLAUDE_CODE_OAUTH_TOKEN itself on the host would also change Claude Code's own login there.
const TokenEnv = "AGENT_PERFORM_CLAUDE_TOKEN"

// tokenArgs hand the login to the container as the environment variable CLAUDE_CODE_OAUTH_TOKEN, the
// only place the dashboard reads it: from the Podman secret, else from TokenEnv, passed by name so the
// value never appears in a command line. ok is false when neither exists; the Run buttons then say so.
func tokenArgs(engine string) (args []string, env string, ok bool) {
	if filepath.Base(engine) == "podman" && exec.Command(engine, "secret", "exists", TokenSecret).Run() == nil {
		return []string{"--secret", TokenSecret + ",type=env,target=CLAUDE_CODE_OAUTH_TOKEN"}, "", true
	}
	if v := os.Getenv(TokenEnv); v != "" {
		return []string{"-e", "CLAUDE_CODE_OAUTH_TOKEN"}, v, true
	}
	return nil, "", false
}

// dashRunArgs are the arguments of `<engine> run` for the dashboard image ref, with extra (the token
// arguments) before the image. Every mounted folder keeps its host path, so the paths the dashboard
// shows and opens are the host's.
func dashRunArgs(home, ref, tz string, port int, extra ...string) []string {
	p := strconv.Itoa(port) // the same number inside: the dashboard checks the Host header against it
	// Docker brings "always" containers back when its engine starts; under Podman the next session's hook does.
	args := []string{"run", "-d", "--name", dashContainer, "--restart", "always", "--label", "agent-perform.port=" + p,
		"-p", "127.0.0.1:" + p + ":" + p, "-e", "HOME=" + home, "-e", "TZ=" + tz,
		"-v", filepath.Join(home, ".claude") + ":" + filepath.Join(home, ".claude")}
	if st, err := os.Stat(filepath.Join(home, "Gits")); err == nil && st.IsDir() { // the optimize page's fixes edit clones there
		g := filepath.Join(home, "Gits")
		args = append(args, "-v", g+":"+g)
	}
	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); err == nil {
		g := filepath.Join(home, ".gitconfig")
		args = append(args, "-v", g+":"+g+":ro")
	}
	for _, d := range linkedDirs(home) {
		args = append(args, "-v", d+":"+d+":ro")
	}
	args = append(args, extra...)
	return append(args, ref, p)
}

// linkedDirs are the folders outside ~/.claude that its symlinks point into (skills kept by a
// skill manager, say); the container sees only what is mounted.
func linkedDirs(home string) []string {
	root := filepath.Join(home, ".claude")
	seen := map[string]bool{}
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() && (rel == "projects" || rel == filepath.Join("plugins", "cache") || strings.Count(rel, string(filepath.Separator)) >= 4) {
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink == 0 {
			return nil
		}
		// The link's own text, not its resolved path: the container reads the same text.
		target, err := os.Readlink(p)
		if err != nil {
			return nil
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		dir := filepath.Dir(target)
		inside := func(base string) bool { return dir == base || strings.HasPrefix(dir, base+string(filepath.Separator)) }
		if dir == home || inside(root) || inside(filepath.Join(home, "Gits")) || !inside(home) || seen[dir] { // never all of $HOME
			return nil
		}
		seen[dir] = true
		out = append(out, dir)
		return nil
	})
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func localTZ() string {
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if _, tz, ok := strings.Cut(l, "zoneinfo/"); ok {
			return tz
		}
	}
	return "UTC"
}

// startDashContainer brings up the dashboard container of the wanted image, in the background (the
// first run pulls the image). A container already made from that image is only started, since a
// slow /health is no reason to replace it; any other is replaced.
func startDashContainer(engine string) {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	run := []string{q(engine)}
	ref, _ := dashImage(common.Version)
	extra, token, _ := tokenArgs(engine)
	if token != "" {
		os.Setenv("CLAUDE_CODE_OAUTH_TOKEN", token) // read by `-e CLAUDE_CODE_OAUTH_TOKEN` in the engine child only
	}
	for _, a := range dashRunArgs(common.Home(), ref, localTZ(), common.DashPort(), extra...) {
		run = append(run, q(a))
	}
	e := q(engine)
	replace := e + " rm -f " + dashContainer + " >/dev/null 2>&1; " + strings.Join(run, " ")
	// Kept only when made from the wanted image for the configured port (its label); one that will
	// not start (left broken by an engine crash) is replaced too.
	want := ref + " " + strconv.Itoa(common.DashPort())
	script := `if [ "$(` + e + ` container inspect --format '{{.Config.Image}} {{index .Config.Labels "agent-perform.port"}}' ` + dashContainer + ` 2>/dev/null)" = ` + q(want) + ` ] && ` +
		e + " start " + dashContainer + " >/dev/null; then :; else " + replace + "; fi"
	detach("", claudeFile("agent-perform-dashboard.log"), "/bin/sh", "-c", script)
}
