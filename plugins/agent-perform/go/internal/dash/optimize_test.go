package dash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestOwnership(t *testing.T) {
	me := person{"Alex", "alex@example.co.uk"}
	for _, c := range []struct {
		people []person
		want   string
	}{
		{[]person{{"", "ALEX@example.co.uk"}}, ownMine},
		{[]person{{"Alex", ""}}, ownMine},
		{[]person{{"Acme", ""}, {"AI Team", "ai-team@example.com"}}, ownOrg},
		{[]person{{"Anthropic", "support@anthropic.com"}}, ownOther},
		{[]person{{}}, ownOther},
	} {
		if got := ownership(me, c.people); got != c.want {
			t.Errorf("%v: %s, want %s", c.people, got, c.want)
		}
	}
	if got := ownership(person{"a", "a@gmail.com"}, []person{{"b", "b@gmail.com"}}); got != ownOther {
		t.Errorf("free mail counted as one organisation: %s", got)
	}
}

// call is a stream-json line in which an agent calls StructuredOutput; parent
// is empty for the main thread.
func call(parent, input string) string {
	p := "null"
	if parent != "" {
		p = `"` + parent + `"`
	}
	return `{"type":"assistant","parent_tool_use_id":` + p + `,"message":{"role":"assistant","content":[{"type":"text","text":"done"},{"type":"tool_use","id":"t1","name":"StructuredOutput","input":` + input + `}]}}` + "\n"
}

func titles(fs []Finding) []string {
	var ts []string
	for _, f := range fs {
		ts = append(ts, f.Title)
	}
	return ts
}

func TestParseFindings(t *testing.T) {
	findings := `{"findings":[
		{"id":"AP1","group":"g","title":"one","files":["/a/b/../c.md","rel/x.md","/a/c.md"],"evidence":"e","why":"w","confidence":"HIGH","action":"Rewrite ","ownership":"使用者","diff":"d"},
		{"id":"AP1","group":"g","title":"two","files":[],"confidence":"sure","action":"nuke"},
		{"id":"audit","group":"g","title":"three","files":[],"confidence":"low","action":"move"},
		{"id":"","group":"g","title":"four","files":[],"confidence":"medium","action":"delete"}]}`
	fs, err := parseFindings(`{"type":"system","subtype":"init"}` + "\n" + call("", strings.ReplaceAll(findings, "\n", "")) +
		`{"type":"result","is_error":false,"result":"已回傳 4 項"}` + "\n")
	if err != nil {
		t.Fatal(err)
	}
	var ids, actions, confs []string
	for _, f := range fs {
		ids, actions, confs = append(ids, f.ID), append(actions, f.Action), append(confs, f.Confidence)
	}
	for name, c := range map[string][2][]string{
		"ids":        {ids, {"AP1", "AP1-2", "audit-2", "AP4"}},
		"actions":    {actions, {"rewrite", "flag", "move", "delete"}},
		"confidence": {confs, {"high", "low", "low", "medium"}},
	} {
		if !reflect.DeepEqual(c[0], c[1]) {
			t.Errorf("%s: %v, want %v", name, c[0], c[1])
		}
	}
	if !reflect.DeepEqual(fs[0].Files, []string{"/a/c.md"}) {
		t.Errorf("files cleaned, relative dropped, deduplicated: %v", fs[0].Files)
	}
	if fs, err := parseFindings(call("", `{"findings":[]}`)); err != nil || fs == nil || len(fs) != 0 {
		t.Errorf("an empty list is a valid audit: %v %v", fs, err)
	}
}

func TestParseFindingsStream(t *testing.T) {
	one := func(title string) string { return `{"findings":[{"id":"AP1","title":"` + title + `","files":[]}]}` }
	prose := `{"type":"result","is_error":false,"result":"最後的清單有 32 項，取代了前兩版"}` + "\n"
	long := strings.Repeat("x", 2<<20)
	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"the last main-thread call wins over earlier ones and a prose result": {
			call("", one("first")) + `{"type":"result","is_error":false,"structured_output":` + one("first") + `}` + "\n" +
				call("", one("second")) + prose, []string{"second"}},
		"a subagent's call is not the audit": {
			call("", one("main")) + call("toolu_agent", one("subagent")) + prose, []string{"main"}},
		"a result's structured output when no call was streamed": {
			`{"type":"result","is_error":false,"structured_output":` + one("from result") + `}` + "\n" + prose, []string{"from result"}},
		"a line longer than a megabyte": {
			`{"type":"user","message":{"role":"user","content":"` + long + `"}}` + "\n" + call("", one(long)) + prose, []string{long}},
	} {
		fs, err := parseFindings(c.in)
		if err != nil || !reflect.DeepEqual(titles(fs), c.want) {
			t.Errorf("%s: %v %v", name, titles(fs), err)
		}
	}
	for in, want := range map[string]string{
		`{"type":"result","is_error":true,"result":"rate limited"}`:                     "rate limited",
		call("toolu_agent", one("subagent")) + prose:                                    "沒有照格式",
		`{"type":"result","is_error":false,"result":"# report"}`:                        "沒有照格式",
		"waiting on subagents\n# report":                                                "沒有照格式",
		call("", `{"findings":"not a list"}`) + prose:                                   "格式不對",
		`{"type":"result","is_error":true,"result":"` + strings.Repeat("長", 500) + `"}`: "長長",
	} {
		_, err := parseFindings(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want an error with %q", in[:min(len(in), 80)], err, want)
		} else if len([]rune(err.Error())) > 300 {
			t.Errorf("an error result is truncated: %d runes", len([]rune(err.Error())))
		}
	}
}

func TestTargetOf(t *testing.T) {
	h := testHome(t)
	c := filepath.Join(h, ".claude")
	plugins := []plugin{
		{Name: "mine", Market: "m", Owner: ownMine, Cache: "/cache/m/mine/1.0"},
		{Name: "org", Market: "m", Owner: ownOrg, Cache: "/cache/m/org/1.0"},
		{Name: "other", Market: "m", Owner: ownOther, Cache: "/cache/m/other/1.0"},
		{Name: "old", Market: "m", Owner: ownMine, Cache: "/cache/m/old/1.0", Stale: true},
		{Name: "oldother", Market: "m", Owner: ownOther, Cache: "/cache/m/oldother/1.0", Stale: true},
	}
	for _, tc := range []struct {
		files []string
		kind  kind
		plug  string
	}{
		{[]string{c + "/CLAUDE.md"}, kUser, ""},
		{[]string{c + "/rules/a.md", c + "/rules/b.md"}, kUser, ""},
		{[]string{c + "/skills/s/SKILL.md"}, kUser, ""},
		{[]string{c + "/skills/synced/s/SKILL.md"}, kSynced, ""},
		{[]string{"/cache/m/mine/1.0/skills/a/SKILL.md"}, kMine, "mine"},
		{[]string{"/cache/m/org/1.0/agents/x.md"}, kOrg, "org"},
		{[]string{"/cache/m/other/1.0/commands/y.md"}, kOther, "other"},
		{[]string{"/cache/m/old/1.0/skills/a/SKILL.md"}, kStale, "old"},
		{[]string{"/cache/m/oldother/1.0/skills/a/SKILL.md"}, kOther, "oldother"},
		{[]string{c + "/settings.json"}, kOutside, ""},
		{[]string{c + "/CLAUDE.md.bak"}, kOutside, ""},
		{[]string{"/cache/m/mine/1.0-old/x.md"}, kOutside, ""},
		{[]string{c + "/CLAUDE.md", "/cache/m/mine/1.0/x.md"}, kMixed, ""},
		{[]string{c + "/rules/a.md", c + "/skills/synced/s/SKILL.md"}, kMixed, ""},
		{nil, kOutside, ""},
	} {
		got := targetOf(Finding{Files: tc.files}, plugins)
		name := ""
		if got.plug != nil {
			name = got.plug.Name
		}
		if got.kind != tc.kind || name != tc.plug {
			t.Errorf("%v: kind %d plugin %q, want %d %q", tc.files, got.kind, name, tc.kind, tc.plug)
		}
	}

	writeFile(t, filepath.Join(c, "plugins", "installed_plugins.json"), `{"plugins":{"mine@m":[{"scope":"user","installPath":"/cache/m/mine/1.0"}],"org@m":[{"scope":"user","installPath":"/cache/m/org/1.1"}]}}`)
	now := installedNow(plugins[:3])
	if now[0].Stale || !now[1].Stale || !now[2].Stale || plugins[1].Stale {
		t.Errorf("stale is the installed folder moving or going away, on a copy: %+v", now)
	}
}

type optFix struct {
	h, dir                       string
	claudeMD, rule, skill        string
	synced                       string
	mineCache, mineFile, mineSrc string
	repo                         string
	orgCache, orgFile, otherFile string
}

func newOptFix(t *testing.T) *optFix {
	t.Helper()
	h := testHome(t)
	c := filepath.Join(h, ".claude")
	fx := &optFix{h: h, dir: filepath.Join(h, "fake"),
		claudeMD: filepath.Join(c, "CLAUDE.md"), rule: filepath.Join(c, "rules", "r.md"),
		skill: filepath.Join(c, "skills", "s", "SKILL.md"), synced: filepath.Join(c, "skills", "synced", "x", "SKILL.md"),
		mineCache: filepath.Join(c, "plugins", "cache", "mk-mine", "p-mine", "1.0"),
		orgCache:  filepath.Join(c, "plugins", "cache", "mk-org", "p-org", "2.0"),
		repo:      filepath.Join(h, "Gits", "market")}
	fx.mineFile = filepath.Join(fx.mineCache, "skills", "a", "SKILL.md")
	fx.mineSrc = filepath.Join(fx.repo, "plugins", "p-mine", "skills", "a", "SKILL.md")
	fx.orgFile = filepath.Join(fx.orgCache, "skills", "b", "SKILL.md")
	otherCache := filepath.Join(c, "plugins", "cache", "mk-other", "p-other", "3.0")
	fx.otherFile = filepath.Join(otherCache, "skills", "c", "SKILL.md")
	writeFile(t, filepath.Join(h, ".gitconfig"), "[user]\n\tname = Me\n\temail = me@example.com\n")
	for _, p := range []string{fx.claudeMD, fx.rule, fx.skill, fx.synced, fx.mineFile, fx.orgFile, fx.otherFile} {
		writeFile(t, p, "original\n")
	}
	writeFile(t, filepath.Join(fx.mineCache, ".claude-plugin", "plugin.json"), `{"name":"p-mine","author":{"name":"Me","email":"me@example.com"}}`)
	writeFile(t, filepath.Join(fx.orgCache, ".claude-plugin", "plugin.json"), `{"name":"p-org","author":{"email":"teammate@example.com"}}`)
	writeFile(t, filepath.Join(otherCache, ".claude-plugin", "plugin.json"), `{"name":"p-other","author":{"email":"x@vendor.io"}}`)
	writeFile(t, filepath.Join(c, "plugins", "installed_plugins.json"), `{"plugins":{
		"p-mine@mk-mine":[{"scope":"user","installPath":"`+fx.mineCache+`"}],
		"p-org@mk-org":[{"scope":"user","installPath":"`+fx.orgCache+`"}],
		"p-other@mk-other":[{"scope":"user","installPath":"`+otherCache+`"}]}}`)
	writeFile(t, filepath.Join(c, "plugins", "known_marketplaces.json"), `{"mk-mine":{"source":{"source":"github","repo":"me/market"}}}`)

	os.MkdirAll(fx.repo, 0o755)
	gitIn(t, fx.repo, "init")
	gitIn(t, fx.repo, "remote", "add", "origin", "git@github.com:me/market.git")
	writeFile(t, filepath.Join(fx.repo, ".claude-plugin", "marketplace.json"), `{"plugins":[{"name":"p-mine","source":"./plugins/p-mine"}]}`)
	writeFile(t, filepath.Join(fx.repo, "plugins", "p-mine", ".claude-plugin", "plugin.json"), `{"name":"p-mine"}`)
	writeFile(t, fx.mineSrc, "original\n")
	writeFile(t, filepath.Join(fx.repo, "notes.md"), "at HEAD\n")
	gitIn(t, fx.repo, "add", ".")
	gitIn(t, fx.repo, "commit", "-m", "init")
	writeFile(t, filepath.Join(fx.repo, "notes.md"), "the user's own uncommitted work\n")

	finding := func(id, group, title, action string, files ...string) map[string]any {
		return map[string]any{"id": id, "group": group, "title": title, "files": files, "lines": "1", "evidence": "original",
			"why": "why " + id, "confidence": "high", "action": action, "ownership": "x", "diff": "--- a\n+++ b\n-original\n+better\n"}
	}
	input, _ := json.Marshal(map[string]any{"findings": []any{
		finding("AP1", "CLAUDE.md 與 rules", "CLAUDE.md 有舊指示", "rewrite", fx.claudeMD),
		finding("AP2", "plugin：你維護的", "p-mine 的 skill", "rewrite", fx.mineFile),
		finding("AP3", "plugin：你所屬組織的", "p-org 的 skill", "rewrite", fx.orgFile),
		finding("AP4", "plugin：別人的", "p-other 的 skill", "rewrite", fx.otherFile),
		finding("AP5", "CLAUDE.md 與 rules", "要你決定", "flag", fx.rule),
		finding("AP6", "使用者 skills", "同步的 skill", "rewrite", fx.synced),
		finding("AP7", "CLAUDE.md 與 rules", "FAILME", "rewrite", fx.rule),
		finding("AP8", "使用者 skills", "skill 太長", "rewrite", fx.skill),
	}})
	writeFile(t, filepath.Join(fx.dir, "audit.json"), `{"type":"system","subtype":"init"}`+"\n"+call("", string(input))+
		`{"type":"result","is_error":false,"result":"8 項建議已用結構化輸出回傳"}`+"\n")
	bin := filepath.Join(fx.dir, "claude")
	writeFile(t, bin, `#!/bin/sh
d='`+fx.dir+`'
{ printf '%s\n' "$@"; echo "key=$ANTHROPIC_API_KEY probe=$CLAUDE_CTX_PROBE child=$CLAUDE_AP_CHILD"; echo "--END--"; } >> "$d/args"
case "$2" in
"/claude-api prompt-audit"*)
  while [ -f "$d/hold-audit" ]; do sleep 0.02; done
  cat "$d/audit.json" ;;
*)
  while [ -f "$d/hold-fix" ]; do sleep 0.02; done
  case "$2" in *FAILME*) echo boom >&2; exit 1;; esac
  edits=""
  for p in $(printf '%s\n' "$2" | sed -n 's/^- \(\/.*\)$/\1/p'); do edits="$edits{\"path\":\"$p\",\"old\":\"original\\n\",\"new\":\"fixed by claude\\n\"},"; done
  case "$2" in *'"id":"AP8"'*) edits="$edits{\"path\":\"$HOME/.claude/rules/stray.md\",\"old\":\"\",\"new\":\"stray\\n\"},";; esac
  printf '{"type":"assistant","parent_tool_use_id":null,"message":{"content":[{"type":"tool_use","name":"StructuredOutput","input":{"edits":[%s]}}]}}\n' "${edits%,}"
  echo '{"type":"result","is_error":false,"result":"ok"}' ;;
esac
`)
	os.Chmod(bin, 0o755)
	old := auditBin
	auditBin = bin
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	t.Cleanup(func() {
		os.Remove(filepath.Join(fx.dir, "hold-audit"))
		os.Remove(filepath.Join(fx.dir, "hold-fix"))
		auditBin = old
	})
	return fx
}

func (fx *optFix) hold(t *testing.T, what string) {
	writeFile(t, filepath.Join(fx.dir, "hold-"+what), "")
}

func (fx *optFix) release(what string) { os.Remove(filepath.Join(fx.dir, "hold-"+what)) }

func (fx *optFix) runs() []string {
	raw, _ := os.ReadFile(filepath.Join(fx.dir, "args"))
	return strings.Split(strings.TrimSuffix(string(raw), "--END--\n"), "--END--\n")
}

func waitFor(t *testing.T, what string, ok func(optState) bool) optState {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if st := loadState(); ok(st) {
			return st
		}
	}
	t.Fatalf("timed out waiting for %s: %+v", what, loadState())
	return optState{}
}

func idle(st optState) bool { return st.Running == "" && len(st.Queue) == 0 }

func TestAuditRun(t *testing.T) {
	fx := newOptFix(t)
	writeFile(t, auditMD(), "# the old report\n")
	fx.hold(t, "audit")
	if err := enqueue("", 0, func() {}); err != nil {
		t.Fatal(err)
	}
	if err := enqueue("", 0, func() {}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the audit to start", func(st optState) bool { return st.Running == auditJob })
	page := OptimizeView()
	mustHave(t, page, "健檢中，開始於")
	mustHave(t, page, `<button data-job="audit" disabled data-busy>`)
	fx.release("audit")
	st := waitFor(t, "the audit to finish", func(st optState) bool { return idle(st) && st.At > 0 })

	if !st.OK || len(st.Findings) != 8 {
		t.Fatalf("audit: ok=%v error=%q findings=%d", st.OK, st.Error, len(st.Findings))
	}
	runs := fx.runs()
	if len(runs) != 1 {
		t.Fatalf("%d claude runs, want 1", len(runs))
	}
	for _, want := range []string{"-p\n/claude-api prompt-audit\n", "--no-session-persistence", "--permission-mode\ndontAsk\n",
		"--output-format\nstream-json\n--verbose\n--json-schema\n", "--disallowedTools\nEdit\nWrite\nNotebookEdit\n", fx.claudeMD,
		"p-mine (marketplace mk-mine) [" + ownMine + "]: " + fx.mineCache, "p-other (marketplace mk-other) [" + ownOther + "]: ",
		"key= probe=1 child=1"} {
		mustHave(t, runs[0], want)
	}
	if st.Plugins[0].Name != "p-mine" || st.Plugins[0].Source != filepath.Join(fx.repo, "plugins", "p-mine") {
		t.Errorf("the plugin the user maintains maps to its source clone: %+v", st.Plugins[0])
	}
	if _, err := os.Stat(auditMD()); err == nil {
		t.Error("the old markdown report is still there")
	}

	page = OptimizeView()
	mustHave(t, page, "上次健檢：")
	mustHave(t, page, "找到 8 項")
	for _, want := range []string{`<h2 class="nh">CLAUDE.md 與 rules</h2>`, `id="f-AP1"`, "plugin p-mine · " + ownMine,
		"plugin p-org · " + ownOrg, "plugin p-other · 別人的", "claude.ai 同步的 skill", "信心高", "只提醒",
		"~/.claude/CLAUDE.md</code> 第 1 行", `<span class="da">+better`} {
		mustHave(t, page, want)
	}
	if i, j := strings.Index(page, "CLAUDE.md 與 rules</h2>"), strings.Index(page, "plugin：你維護的</h2>"); i < 0 || j < i {
		t.Error("groups are not in the order the audit gave them")
	}
	if strings.Count(page, "CLAUDE.md 與 rules</h2>") != 1 {
		t.Error("a group's cards are not under one heading")
	}
	for _, gone := range []string{"複製修復 prompt", `id="cp"`, "data-busy"} {
		mustNot(t, page, gone)
	}
}

func TestAuditFailureKeepsTheList(t *testing.T) {
	fx := newOptFix(t)
	enqueue("", 0, func() {})
	waitFor(t, "the first audit", func(st optState) bool { return idle(st) && st.OK })
	writeFile(t, filepath.Join(fx.dir, "audit.json"), `{"is_error":false,"result":"# a markdown report"}`)
	enqueue("", 0, func() {})
	st := waitFor(t, "the failed audit", func(st optState) bool { return idle(st) && !st.OK })
	if len(st.Findings) != 8 || !strings.Contains(st.Error, "沒有照格式") {
		t.Errorf("failed run: %d findings, error %q", len(st.Findings), st.Error)
	}
	raw, _ := os.ReadFile(filepath.Join(tmState(), "prompt_audit.raw.txt"))
	mustHave(t, string(raw), "# a markdown report")
	page := OptimizeView()
	mustHave(t, page, "上次健檢失敗")
	mustHave(t, page, `id="f-AP1"`)
}

func TestLegacyState(t *testing.T) {
	testHome(t)
	writeFile(t, statePath(), `{"at": 1764140000, "seconds": 300, "ok": true}`)
	page := OptimizeView()
	mustHave(t, page, "上次健檢：")
	mustHave(t, page, "新版需要重新健檢一次")
	mustHave(t, page, `<button data-job="audit">執行健檢</button>`)
}

func TestResumeOptimize(t *testing.T) {
	newOptFix(t)
	saveState(optState{At: 50, OK: true, Findings: []Finding{{ID: "AP1"}}, Running: auditJob, RunningSince: 100})
	resumeOptimize(func() {})
	st := loadState()
	if st.Running != "" || st.OK || !strings.Contains(st.Error, "服務重啟") || st.At != 100 || len(st.Findings) != 1 {
		t.Errorf("an audit cut off by a restart fails and keeps the list: %+v", st)
	}

	saveState(optState{Queue: []string{auditJob}})
	resumeOptimize(func() {})
	if st := waitFor(t, "the queued audit", func(st optState) bool { return idle(st) && st.At > 0 }); !st.OK {
		t.Errorf("the queue left behind did not run: %+v", st)
	}
}

func TestWorkerHoldsBusy(t *testing.T) {
	fx := newOptFix(t)
	base := busy.Load()
	fx.hold(t, "audit")
	enqueue("", 0, func() {})
	waitFor(t, "the audit to start", func(st optState) bool { return st.Running == auditJob })
	if busy.Load() <= base {
		t.Error("a running job does not hold busy, so the idle watcher could re-exec under it")
	}
	fx.release("audit")
	waitFor(t, "the audit to finish", idle)
	for end := time.Now().Add(5 * time.Second); busy.Load() != base; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("busy %d after the queue drained, want %d", busy.Load(), base)
		}
	}
}

func TestBlocked(t *testing.T) {
	other := &plugin{Name: "p", Market: "vendor-mk"}
	for _, c := range []struct {
		t      target
		action string
		want   string
	}{
		{target{kind: kUser}, "rewrite", ""},
		{target{kind: kMine, plug: &plugin{}}, "move", ""},
		{target{kind: kOrg, plug: &plugin{}}, "delete", ""},
		{target{kind: kUser}, "flag", "只提醒"},
		{target{kind: kOther, plug: other}, "rewrite", "請回報作者（marketplace vendor-mk）"},
		{target{kind: kSynced}, "rewrite", "claude.ai 同步"},
		{target{kind: kStale, plug: &plugin{}}, "rewrite", "plugin 已經更新，請重新健檢"},
		{target{}, "rewrite", "不在可以自動修的範圍"},
	} {
		got := blocked(Finding{Action: c.action}, c.t)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("kind %d %s: %q, want %q", c.t.kind, c.action, got, c.want)
		}
	}
}

func cardOf(page, id string) string {
	i := strings.Index(page, `id="f-`+id+`"`)
	if i < 0 {
		return ""
	}
	if j := strings.Index(page[i:], `<div class="card fnd"`); j >= 0 {
		return page[i : i+j]
	}
	return page[i:]
}

func TestOptimizeQueue(t *testing.T) {
	fx := newOptFix(t)
	fin := func() {}
	enqueue("", 0, fin)
	at := waitFor(t, "the audit", func(st optState) bool { return idle(st) && st.OK }).At

	page := OptimizeView()
	for _, id := range []string{"AP1", "AP2", "AP3", "AP7", "AP8"} {
		mustHave(t, cardOf(page, id), `<button data-job="`+id+`">執行</button>`)
	}
	for _, id := range []string{"AP4", "AP5", "AP6"} {
		mustNot(t, cardOf(page, id), "data-job")
	}
	mustHave(t, cardOf(page, "AP4"), "別人的 plugin，請回報作者（marketplace mk-other）")
	mustHave(t, cardOf(page, "AP5"), "只提醒：這一項要你自己決定怎麼改")
	mustHave(t, cardOf(page, "AP6"), "claude.ai 同步的 skill")
	mustHave(t, cardOf(page, "AP2"), "會同時改 cache 和 ~/Gits/market/plugins/p-mine，不會 commit")
	mustHave(t, cardOf(page, "AP3"), "只會改 cache，plugin 更新後會被蓋掉")

	fx.hold(t, "fix")
	for _, id := range []string{"AP1", "AP2", "AP1"} {
		if err := enqueue(id, at, fin); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}
	waitFor(t, "AP1 to start", func(st optState) bool { return st.Running == "AP1" })
	if err := enqueue("AP2", at, fin); err != nil {
		t.Fatal(err)
	}
	if q := loadState().Queue; !reflect.DeepEqual(q, []string{"AP2"}) {
		t.Errorf("queue %v, want AP2 once", q)
	}
	page = OptimizeView()
	mustHave(t, cardOf(page, "AP1"), "執行中…")
	mustHave(t, cardOf(page, "AP2"), "排隊中")
	mustHave(t, cardOf(page, "AP2"), "data-busy")
	fx.release("fix")
	st := waitFor(t, "AP1 and AP2", func(st optState) bool { return idle(st) && len(st.Fixes) == 2 })

	page = OptimizeView()
	ap1, ap2 := cardOf(page, "AP1"), cardOf(page, "AP2")
	for _, want := range []string{"已套用", "實際修改", "-original", "+fixed by claude", `data-revert="AP1"`} {
		mustHave(t, ap1, want)
	}
	mustNot(t, ap1, "data-job")
	mustHave(t, ap2, "已套用")
	mustHave(t, ap2, "未 commit")
	mustNot(t, ap2, "notes.md")
	var changed []string
	for _, c := range st.Fixes["AP2"].Files {
		changed = append(changed, c.Path)
	}
	if want := []string{fx.mineFile, fx.mineSrc}; !reflect.DeepEqual(changed, want) {
		t.Errorf("AP2 changed %v, want both copies %v", changed, want)
	}
	for _, p := range []string{fx.claudeMD, fx.mineFile, fx.mineSrc} {
		if b, _ := os.ReadFile(p); string(b) != "fixed by claude\n" {
			t.Errorf("%s = %q, want the edit written by the dashboard", p, b)
		}
	}

	if err := revertFix("AP1", at); err != nil {
		t.Fatalf("revert AP1: %v", err)
	}
	if b, _ := os.ReadFile(fx.claudeMD); string(b) != "original\n" {
		t.Errorf("CLAUDE.md after 還原 = %q", b)
	}
	ap1 = cardOf(OptimizeView(), "AP1")
	mustHave(t, ap1, "已還原")
	mustHave(t, ap1, `<button data-job="AP1">執行</button>`)
	mustHave(t, ap1, "還原前的修改")
	if err := revertFix("AP1", at); err == nil {
		t.Error("a reverted fix must not revert twice")
	}
	if err := revertFix("AP2", at-1); err == nil || !strings.Contains(err.Error(), "健檢結果已經更新") {
		t.Errorf("a revert posted from an older list: %v", err)
	}
	if out := gitIn(t, fx.repo, "status", "--porcelain"); !strings.Contains(out, "plugins/p-mine/skills/a/SKILL.md") || strings.Contains(gitIn(t, fx.repo, "log", "--oneline"), "\n") {
		t.Errorf("the source edit is left uncommitted on the branch: %q", out)
	}

	enqueue("AP3", at, fin)
	waitFor(t, "AP3", func(st optState) bool { return idle(st) && len(st.Fixes) == 3 })
	ap3 := cardOf(OptimizeView(), "AP3")
	mustHave(t, ap3, "已套用")
	mustHave(t, ap3, `<span class="warnchip">plugin 更新後會被蓋掉</span>`)
	mustNot(t, ap3, "未 commit")
	writeFile(t, fx.orgFile, "the user edited it after\n")
	if err := revertFix("AP3", at); err == nil || !strings.Contains(err.Error(), "又被改過") {
		t.Errorf("revert over a later edit: %v", err)
	}
	if b, _ := os.ReadFile(fx.orgFile); string(b) != "the user edited it after\n" {
		t.Errorf("a refused revert must leave the file alone: %q", b)
	}

	for id, want := range map[string]string{"AP4": "別人的 plugin", "AP5": "只提醒", "AP6": "claude.ai 同步", "nope": "找不到這一項", "AP2": "已套用"} {
		if err := enqueue(id, at, fin); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("enqueue %s: %v, want %q", id, err, want)
		}
	}
	if err := enqueue("AP8", at-1, fin); err == nil || !strings.Contains(err.Error(), "健檢結果已經更新") {
		t.Errorf("a fix posted from an older list: %v", err)
	}

	enqueue("AP7", at, fin)
	waitFor(t, "AP7", func(st optState) bool { return idle(st) && len(st.Fixes) == 4 })
	ap7 := cardOf(OptimizeView(), "AP7")
	mustHave(t, ap7, "失敗：boom")
	mustHave(t, ap7, `<button data-job="AP7">重試</button>`)

	enqueue("AP8", at, fin)
	waitFor(t, "AP8", func(st optState) bool { return idle(st) && len(st.Fixes) == 5 })
	mustHave(t, cardOf(OptimizeView(), "AP8"), "失敗：Claude 想改清單外的檔案 ~/.claude/rules/stray.md，沒有套用")
	if b, _ := os.ReadFile(fx.skill); string(b) != "original\n" {
		t.Errorf("an edit list with one bad path writes nothing: %q", b)
	}
	if _, err := os.Stat(filepath.Join(fx.h, ".claude", "rules", "stray.md")); err == nil {
		t.Error("the stray file was written")
	}

	runs := map[string]string{}
	for _, r := range fx.runs() {
		for _, id := range []string{"AP1", "AP2"} {
			if strings.Contains(r, `"id":"`+id+`"`) {
				runs[id] = r
			}
		}
	}
	for _, want := range []string{"--permission-mode\ndontAsk\n", "--no-session-persistence\n", "--json-schema\n",
		"--allowedTools\nRead\nGrep\nGlob\n--disallowedTools\nEdit\nWrite\nBash\nNotebookEdit\n",
		"\n- " + fx.mineFile + "\n", "\n- " + fx.mineSrc + "\n",
		"--add-dir\n" + fx.mineCache + "\n", "--add-dir\n" + filepath.Join(fx.repo, "plugins", "p-mine") + "\n",
		"Do not run any interview", "Submit the identical change for both copies", "key= probe=1 child=1"} {
		mustHave(t, runs["AP2"], want)
	}
	mustHave(t, runs["AP1"], "\n- "+fx.claudeMD+"\n")
	for _, r := range []string{runs["AP1"], runs["AP2"]} {
		for _, gone := range []string{"Bash(git", "--model", "Edit(/", fx.rule} {
			mustNot(t, r, gone)
		}
	}
	mustNot(t, runs["AP1"], "--add-dir")

	fx.hold(t, "audit")
	enqueue("", 0, fin)
	waitFor(t, "the re-audit to start", func(st optState) bool { return st.Running == auditJob })
	ap8 := cardOf(OptimizeView(), "AP8")
	mustHave(t, ap8, `<button data-job="AP8" disabled>`)
	mustHave(t, ap8, "健檢中，等新清單出來再執行")
	if err := enqueue("AP8", at, fin); err == nil || !strings.Contains(err.Error(), "健檢中") {
		t.Errorf("a fix while the audit runs: %v", err)
	}
	fx.release("audit")
	st = waitFor(t, "the re-audit", func(st optState) bool { return idle(st) && len(st.Fixes) == 0 })
	mustHave(t, cardOf(OptimizeView(), "AP1"), `<button data-job="AP1">執行</button>`)

	writeFile(t, filepath.Join(fx.h, ".claude", "plugins", "installed_plugins.json"), `{"plugins":{"p-org@mk-org":[{"scope":"user","installPath":"`+fx.orgCache+`-new"}]}}`)
	mustHave(t, cardOf(OptimizeView(), "AP3"), "plugin 已經更新，請重新健檢")
	if err := enqueue("AP3", st.At, fin); err == nil || !strings.Contains(err.Error(), "plugin 已經更新") {
		t.Errorf("a fix for a plugin updated since the audit: %v", err)
	}
}

func TestResumeOptimizeFix(t *testing.T) {
	fx := newOptFix(t)
	saveState(optState{At: 7, OK: true, Running: "AP2", Queue: []string{"AP3"}, Findings: []Finding{
		{ID: "AP2", Files: []string{fx.rule}, Action: "rewrite"}, {ID: "AP3", Files: []string{fx.skill}, Action: "rewrite"}}})
	resumeOptimize(func() {})
	st := waitFor(t, "the queue left behind", func(st optState) bool { return idle(st) && len(st.Fixes) == 2 })
	if r := st.Fixes["AP2"]; r.OK || !strings.Contains(r.Error, "服務重啟") {
		t.Errorf("a fix cut off by a restart is failed, not re-run: %+v", r)
	}
	if !st.Fixes["AP3"].OK {
		t.Errorf("the queued fix did not run: %+v", st.Fixes["AP3"])
	}
	mustHave(t, cardOf(OptimizeView(), "AP2"), `<button data-job="AP2">重試</button>`)
}
