package dash

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUdiff(t *testing.T) {
	for _, c := range []struct {
		name, a, b, want string
	}{
		{"insert", "a\nb\n", "a\nx\nb\n", "@@ -1,2 +1,3 @@\n a\n+x\n b\n"},
		{"delete", "a\nb\nc\n", "a\nc\n", "@@ -1,3 +1,2 @@\n a\n-b\n c\n"},
		{"change", "a\nb\nc\n", "a\nB\nc\n", "@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n"},
		{"no trailing newline", "a\nb", "a\nb\n", "@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+b\n"},
		{"into empty", "", "x\n", "@@ -0,0 +1,1 @@\n+x\n"},
		{"two hunks", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n", "1\nB\n3\n4\n5\n6\n7\n8\n9\n10\nK\n12\n",
			"@@ -1,5 +1,5 @@\n 1\n-2\n+B\n 3\n 4\n 5\n@@ -8,5 +8,5 @@\n 8\n 9\n 10\n-11\n+K\n 12\n"},
	} {
		if got := udiff("f", "f", c.a, c.b); got != "--- f\n+++ f\n"+c.want {
			t.Errorf("%s:\n%s", c.name, got)
		}
	}
	x := "x\n"
	if got := fileDiff("/x/new.md", nil, &x); got != "--- /dev/null\n+++ /x/new.md\n@@ -0,0 +1,1 @@\n+x\n" {
		t.Errorf("new file:\n%s", got)
	}
	if got := fileDiff("/x/old.md", &x, nil); got != "--- /x/old.md\n+++ /dev/null\n@@ -1,1 +0,0 @@\n-x\n" {
		t.Errorf("deleted file:\n%s", got)
	}
}

func TestApplyEdits(t *testing.T) {
	dir := t.TempDir()
	a, b, c, bin := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md"), filepath.Join(dir, "sub", "c.md"), filepath.Join(dir, "bin")
	allowed := []string{a, b, c, bin}
	reset := func() {
		writeFile(t, a, "one\ntwo\nthree\n")
		writeFile(t, b, "dup\ndup\n")
		os.RemoveAll(filepath.Join(dir, "sub"))
		writeFile(t, bin, "x\x00y")
	}
	read := func(p string) string { s, _ := os.ReadFile(p); return string(s) }
	for _, tc := range []struct {
		name  string
		edits []edit
		err   string
		a     string
	}{
		{"replace then replace", []edit{{Path: a, Old: "two", New: "2"}, {Path: a, Old: "2\nthree", New: "2\n3"}}, "", "one\n2\n3\n"},
		{"outside the list", []edit{{Path: a, Old: "two", New: "2"}, {Path: filepath.Join(dir, "z.md"), Old: "", New: "z"}}, "清單外", "one\ntwo\nthree\n"},
		{"old not found", []edit{{Path: a, Old: "two", New: "2"}, {Path: a, Old: "four", New: "4"}}, "找不到要改的原文", "one\ntwo\nthree\n"},
		{"old twice", []edit{{Path: b, Old: "dup", New: "x"}}, "出現 2 次", "one\ntwo\nthree\n"},
		{"create over an existing file", []edit{{Path: a, Old: "", New: "new"}}, "已經存在", "one\ntwo\nthree\n"},
		{"binary", []edit{{Path: bin, Old: "x", New: "y"}}, "不是文字檔", "one\ntwo\nthree\n"},
		{"no change", []edit{{Path: a, Old: "two", New: "two"}}, "沒有東西要改", "one\ntwo\nthree\n"},
	} {
		reset()
		_, err := applyEdits(tc.edits, allowed)
		if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
			t.Errorf("%s: err %v, want %q", tc.name, err, tc.err)
		}
		if got := read(a); got != tc.a {
			t.Errorf("%s: a.md = %q, want %q", tc.name, got, tc.a)
		}
	}

	reset()
	cs, err := applyEdits([]edit{{Path: c, New: "made\n"}, {Path: b, Delete: true}}, allowed)
	if err != nil {
		t.Fatal(err)
	}
	if read(c) != "made\n" || fileExists(b) {
		t.Fatalf("create and delete: c=%q b exists=%v", read(c), fileExists(b))
	}
	if err := writeChanges(cs, true); err != nil {
		t.Fatal(err)
	}
	if fileExists(c) || read(b) != "dup\ndup\n" {
		t.Errorf("writing back removes the created file and restores the deleted one: c exists=%v b=%q", fileExists(c), read(b))
	}
}

func TestSourceDir(t *testing.T) {
	h := testHome(t)
	gits := filepath.Join(h, "Gits")
	repo := filepath.Join(gits, "market")
	os.MkdirAll(repo, 0o755)
	gitIn(t, repo, "init")
	gitIn(t, repo, "remote", "add", "origin", "git@github.com:O/R.git")
	writeFile(t, filepath.Join(repo, ".claude-plugin", "marketplace.json"), `{"plugins":[{"name":"p1","source":"./plugins/p1"}]}`)
	writeFile(t, filepath.Join(repo, "plugins", "p1", ".claude-plugin", "plugin.json"), `{"name":"p1"}`)
	writeFile(t, filepath.Join(repo, "plugins", "p3", ".claude-plugin", "plugin.json"), `{"name":"p3"}`)
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-m", "init")
	gitIn(t, repo, "worktree", "add", filepath.Join(gits, "w"), "-b", "wt")
	longer := filepath.Join(gits, "group", "market-copy")
	os.MkdirAll(longer, 0o755)
	gitIn(t, longer, "init")
	gitIn(t, longer, "remote", "add", "origin", "https://github.com/o/r")
	writeFile(t, filepath.Join(longer, "plugins", "p1", ".claude-plugin", "plugin.json"), `{"name":"p1"}`)

	local := filepath.Join(h, "local")
	writeFile(t, filepath.Join(local, ".claude-plugin", "marketplace.json"), `{"metadata":{"pluginRoot":"./pl"},"plugins":[{"name":"p2","source":"p2"}]}`)
	writeFile(t, filepath.Join(local, "pl", "p2", ".claude-plugin", "plugin.json"), `{"name":"p2"}`)
	writeFile(t, filepath.Join(h, ".claude", "plugins", "known_marketplaces.json"), `{
		"mk":{"source":{"source":"github","repo":"o/r"}},
		"dir":{"source":{"source":"directory","path":"`+local+`"}},
		"gone":{"source":{"source":"github","repo":"x/y"}},
		"web":{"source":{"source":"url","url":"https://example.com/m.json"}}}`)

	for _, c := range []struct{ market, name, dir, why string }{
		{"mk", "p1", filepath.Join(repo, "plugins", "p1"), ""},
		{"mk", "p3", filepath.Join(repo, "plugins", "p3"), ""},
		{"dir", "p2", filepath.Join(local, "pl", "p2"), ""},
		{"mk", "nope", "", "找不到 nope"},
		{"gone", "p1", "", "找不到 x/y 的 clone"},
		{"web", "p1", "", "來源不是"},
		{"unknown", "p1", "", "known_marketplaces.json 裡沒有 unknown"},
	} {
		dir, why := sourceDir(c.market, c.name)
		if dir != c.dir || !strings.Contains(why, c.why) || (c.why == "") != (why == "") {
			t.Errorf("%s/%s: %q %q, want %q %q", c.market, c.name, dir, why, c.dir, c.why)
		}
	}
	for in, want := range map[string]string{
		"git@github.com:O/R.git":       "github.com/o/r",
		"https://github.com/o/r":       "github.com/o/r",
		"https://user@github.com/o/r/": "github.com/o/r",
		"ssh://git@github.com/o/r.git": "github.com/o/r",
		"github.com/o/r":               "github.com/o/r",
		"git@gitlab.example.com:g/s/r": "gitlab.example.com/g/s/r",
	} {
		if got := normRemote(in); got != want {
			t.Errorf("normRemote(%q) = %q, want %q", in, got, want)
		}
	}
}
