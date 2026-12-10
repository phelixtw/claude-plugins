package dash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"agentperform/internal/ojson"
	"agentperform/internal/py"
)

const auditTimeout = 30 * time.Minute

var (
	optMu    sync.Mutex
	workerOn bool
	auditBin = "claude"
)

func statePath() string { return filepath.Join(tmState(), "prompt_audit.json") }

func auditMD() string { return filepath.Join(tmState(), "prompt_audit.md") }

const (
	ownMine  = "你維護的"
	ownOrg   = "你所屬組織的"
	ownOther = "別人的：只能回報作者"
)

// freeMail domains say nothing about who someone works with.
var freeMail = map[string]bool{"gmail": true, "googlemail": true, "outlook": true, "hotmail": true, "yahoo": true, "icloud": true, "me": true, "proton": true, "protonmail": true, "qq": true, "163": true}

// orgLabel is the organisation part of an e-mail: "example" for both
// a@example.com and b@example.co.uk; "" for free mail or no address.
func orgLabel(email string) string {
	_, dom, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	if !ok || dom == "" {
		return ""
	}
	l, _, _ := strings.Cut(dom, ".")
	if freeMail[l] {
		return ""
	}
	return l
}

type person struct{ name, email string }

// ownership is how a plugin relates to the user, from its manifest people.
func ownership(me person, people []person) string {
	eq := func(a, b string) bool {
		return a != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	org := orgLabel(me.email)
	best := ownOther
	for _, p := range people {
		if eq(p.email, me.email) || eq(p.name, me.name) {
			return ownMine
		}
		if org != "" && orgLabel(p.email) == org {
			best = ownOrg
		}
	}
	return best
}

func personOf(v any) person {
	o := ojson.Obj(v)
	if o == nil {
		return person{}
	}
	return person{py.Str(orNil(ojson.Field(o, "name"), "")), py.Str(orNil(ojson.Field(o, "email"), ""))}
}

func readJSON(path string) any {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	v, err := ojson.Parse(raw)
	if err != nil {
		return nil
	}
	return v
}

func gitConfig(key string) string {
	out, _ := exec.Command("git", "config", "--global", key).Output()
	return strings.TrimSpace(string(out))
}

type plugin struct {
	Name     string `json:"name"`
	Market   string `json:"market"`
	Owner    string `json:"owner"`
	Cache    string `json:"cache"`
	Source   string `json:"source"`
	NoSource string `json:"no_source"`
	Stale    bool   `json:"-"`
}

func installPaths() map[string]string {
	inst := ojson.Obj(ojson.Field(readJSON(filepath.Join(home(), ".claude", "plugins", "installed_plugins.json")), "plugins"))
	out := map[string]string{}
	if inst == nil {
		return out
	}
	for _, key := range inst.Keys {
		v, _ := inst.Get(key)
		list, _ := v.([]any)
		for _, e := range list {
			if sc := getStr(e, "scope", ""); sc == "user" || (sc == "project" && getStr(e, "projectPath", "") == home()) {
				if p := getStr(e, "installPath", ""); p != "" {
					out[key] = p
				}
				break
			}
		}
	}
	return out
}

func installedPlugins(me person) []plugin {
	root := filepath.Join(home(), ".claude", "plugins")
	var out []plugin
	for key, path := range installPaths() {
		name, market, _ := strings.Cut(key, "@")
		people := []person{personOf(ojson.Field(readJSON(filepath.Join(path, ".claude-plugin", "plugin.json")), "author"))}
		mk := readJSON(filepath.Join(root, "marketplaces", market, ".claude-plugin", "marketplace.json"))
		people = append(people, personOf(ojson.Field(mk, "owner")))
		if ps, ok := ojson.Field(mk, "plugins").([]any); ok {
			for _, p := range ps {
				if getStr(p, "name", "") == name {
					people = append(people, personOf(ojson.Field(p, "author")))
				}
			}
		}
		p := plugin{Name: name, Market: market, Owner: ownership(me, people), Cache: path}
		if p.Owner == ownMine {
			p.Source, p.NoSource = sourceDir(market, name)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name+"@"+out[i].Market < out[j].Name+"@"+out[j].Market
	})
	return out
}

func installedNow(ps []plugin) []plugin {
	live := installPaths()
	out := slices.Clone(ps)
	for i := range out {
		out[i].Stale = live[out[i].Name+"@"+out[i].Market] != out[i].Cache
	}
	return out
}

type Finding struct {
	ID         string   `json:"id"`
	Group      string   `json:"group"`
	Title      string   `json:"title"`
	Files      []string `json:"files"`
	Lines      string   `json:"lines,omitempty"`
	Evidence   string   `json:"evidence"`
	Why        string   `json:"why"`
	Confidence string   `json:"confidence"`
	Action     string   `json:"action"`
	Diff       string   `json:"diff"`
}

const findingsSchema = `{"type":"object","required":["findings"],"properties":{"findings":{"type":"array","items":{"type":"object",
"required":["id","group","title","files","evidence","why","confidence","action","ownership","diff"],
"properties":{
"id":{"type":"string","description":"AP1, AP2, ... unique within this audit"},
"group":{"type":"string","description":"section heading"},
"title":{"type":"string"},
"files":{"type":"array","items":{"type":"string"},"description":"absolute path of every file this one fix touches, a move's destination included"},
"lines":{"type":"string","description":"line range in the first file, such as 12-18"},
"evidence":{"type":"string","description":"the quoted text"},
"why":{"type":"string"},
"confidence":{"type":"string","enum":["high","medium","low"]},
"action":{"type":"string","enum":["rewrite","move","delete","flag"]},
"ownership":{"type":"string","description":"the plugin's ownership label given in the prompt, or 使用者"},
"diff":{"type":"string","description":"unified diff for this finding only, with absolute paths"}}}}}}`

var (
	actionLabel = map[string]string{"rewrite": "改寫", "move": "搬移", "delete": "刪除", "flag": "只提醒"}
	confLabel   = map[string]string{"high": "信心高", "medium": "信心中", "low": "信心低"}
)

// structured reads a stream-json run. A session that waits on background
// agents spans several turns and may print a prose result last, so the
// answer is the last main-thread StructuredOutput call, not the final result.
func structured(out string) (json.RawMessage, error) {
	var called, returned json.RawMessage
	var last struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	for line := range strings.Lines(out) {
		var ev struct {
			Type       string          `json:"type"`
			Parent     *string         `json:"parent_tool_use_id"`
			Message    json.RawMessage `json:"message"`
			IsError    bool            `json:"is_error"`
			Result     string          `json:"result"`
			Structured json.RawMessage `json:"structured_output"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch {
		case ev.Type == "assistant" && ev.Parent == nil:
			var msg struct {
				Content []struct {
					Type  string          `json:"type"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"content"`
			}
			json.Unmarshal(ev.Message, &msg)
			for _, c := range msg.Content {
				if c.Type == "tool_use" && c.Name == "StructuredOutput" {
					called = c.Input
				}
			}
		case ev.Type == "result":
			last.IsError, last.Result = ev.IsError, ev.Result
			if len(ev.Structured) > 0 && string(ev.Structured) != "null" {
				returned = ev.Structured
			}
		}
	}
	if called == nil {
		called = returned
	}
	switch {
	case called == nil && last.IsError:
		return nil, errors.New("Claude 回報錯誤：" + py.Head(last.Result, 200))
	case called == nil:
		return nil, errors.New("Claude 沒有照格式回傳清單")
	}
	return called, nil
}

func parseFindings(out string) ([]Finding, error) {
	called, err := structured(out)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Findings []Finding `json:"findings"`
	}
	if err := json.Unmarshal(called, &payload); err != nil {
		return nil, errors.New("Claude 的輸出格式不對：" + py.Head(err.Error(), 120))
	}
	fs := payload.Findings
	seen := map[string]bool{auditJob: true}
	for i := range fs {
		f := &fs[i]
		id := strings.TrimSpace(f.ID)
		if id == "" {
			id = "AP" + strconv.Itoa(i+1)
		}
		for base, n := id, 2; seen[id]; n++ {
			id = base + "-" + strconv.Itoa(n)
		}
		seen[id], f.ID = true, id
		if f.Action = strings.ToLower(strings.TrimSpace(f.Action)); actionLabel[f.Action] == "" {
			f.Action = "flag"
		}
		if f.Confidence = strings.ToLower(strings.TrimSpace(f.Confidence)); confLabel[f.Confidence] == "" {
			f.Confidence = "low"
		}
		files := f.Files[:0]
		for _, p := range f.Files {
			if p = filepath.Clean(strings.TrimSpace(p)); filepath.IsAbs(p) && !slices.Contains(files, p) {
				files = append(files, p)
			}
		}
		f.Files = files
	}
	if fs == nil {
		fs = []Finding{}
	}
	return fs, nil
}

type kind int

const (
	kOutside kind = iota
	kUser
	kSynced
	kMine
	kOrg
	kOther
	kStale
	kMixed
)

var kinds = map[kind]struct{ label, block string }{
	kOutside: {"範圍外", "檔案不在可以自動修的範圍"},
	kUser:    {"你的設定", ""},
	kSynced:  {"claude.ai 同步的 skill", "claude.ai 同步的 skill，這裡改了會被蓋回去"},
	kMine:    {ownMine, ""},
	kOrg:     {ownOrg, ""},
	kOther:   {"別人的", "別人的 plugin，請回報作者"},
	kStale:   {"plugin 已更新", "plugin 已經更新，請重新健檢"},
	kMixed:   {"跨多處", "牽涉不同位置的檔案（例如你的設定和 plugin），請自己處理"},
}

var ownerKind = map[string]kind{ownMine: kMine, ownOrg: kOrg, ownOther: kOther}

type target struct {
	kind kind
	plug *plugin
}

func targetOf(f Finding, plugins []plugin) target {
	if len(f.Files) == 0 {
		return target{}
	}
	t := scopeOf(f.Files[0], plugins)
	for _, p := range f.Files[1:] {
		if scopeOf(p, plugins) != t {
			return target{kind: kMixed}
		}
	}
	return t
}

func scopeOf(p string, plugins []plugin) target {
	for i := range plugins {
		if under(p, plugins[i].Cache) {
			k := ownerKind[plugins[i].Owner]
			if plugins[i].Stale && (k == kMine || k == kOrg) {
				k = kStale
			}
			return target{k, &plugins[i]}
		}
	}
	c := filepath.Join(home(), ".claude")
	switch {
	case under(p, filepath.Join(c, "skills", "synced")):
		return target{kind: kSynced}
	case p == filepath.Join(c, "CLAUDE.md"), under(p, filepath.Join(c, "rules")), under(p, filepath.Join(c, "skills")):
		return target{kind: kUser}
	}
	return target{}
}

func blocked(f Finding, t target) string {
	if f.Action == "flag" {
		return "只提醒：這一項要你自己決定怎麼改"
	}
	if r := kinds[t.kind].block; r != "" {
		if t.kind == kOther {
			r += "（marketplace " + t.plug.Market + "）"
		}
		return r
	}
	return ""
}

func under(p, root string) bool {
	return root != "" && strings.HasPrefix(p, root+string(filepath.Separator))
}

type optState struct {
	At      int64  `json:"at"`
	Seconds int64  `json:"seconds"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`

	Plugins  []plugin             `json:"plugins"`
	Findings []Finding            `json:"findings"`
	Fixes    map[string]fixResult `json:"fixes"`

	Queue        []string `json:"queue"`
	Running      string   `json:"running"`
	RunningSince int64    `json:"running_since"`

	Legacy bool `json:"-"`
}

const auditJob = "audit"

type fixResult struct {
	OK       bool         `json:"ok"`
	At       int64        `json:"at"`
	Error    string       `json:"error,omitempty"`
	Files    []fileChange `json:"files"`
	Reverted bool         `json:"reverted,omitempty"`
}

func (st *optState) find(id string) (Finding, bool) {
	for _, f := range st.Findings {
		if f.ID == id {
			return f, true
		}
	}
	return Finding{}, false
}

func loadState() optState {
	st := optState{}
	raw, err := os.ReadFile(statePath())
	var keys map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &keys) != nil || json.Unmarshal(raw, &st) != nil {
		st = optState{}
	} else {
		_, cards := keys["findings"]
		st.Legacy = !cards
	}
	if st.Fixes == nil {
		st.Fixes = map[string]fixResult{}
	}
	return st
}

func saveState(st optState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	os.MkdirAll(tmState(), 0o755)
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, statePath())
}

func mutate(fn func(*optState) error) (optState, error) {
	optMu.Lock()
	defer optMu.Unlock()
	st := loadState()
	if err := fn(&st); err != nil {
		return st, err
	}
	return st, saveState(st)
}

type jobState string

const (
	jobIdle     jobState = ""
	jobQueued   jobState = "queued"
	jobRunning  jobState = "running"
	jobApplied  jobState = "applied"
	jobFailed   jobState = "failed"
	jobReverted jobState = "reverted"
)

func (s jobState) pending() bool { return s == jobQueued || s == jobRunning }

func statusOf(st optState, id string) jobState {
	switch r, ok := st.Fixes[id]; {
	case st.Running == id:
		return jobRunning
	case slices.Contains(st.Queue, id):
		return jobQueued
	case ok && r.Reverted:
		return jobReverted
	case ok && r.OK:
		return jobApplied
	case ok:
		return jobFailed
	}
	return jobIdle
}

func (st *optState) interrupt(why string) {
	if st.Running == auditJob {
		st.At, st.Seconds, st.OK, st.Error = st.RunningSince, 0, false, why
	} else if _, ok := st.find(st.Running); ok {
		st.Fixes[st.Running] = fixResult{At: time.Now().Unix(), Error: why}
	}
	st.Running = ""
}

var (
	errNoop       = errors.New("nothing to do")
	errQueueEmpty = errors.New("queue empty")
)

func enqueue(fix string, audit int64, done func()) error {
	_, err := mutate(func(st *optState) error {
		auditing := statusOf(*st, auditJob).pending()
		if fix == "" {
			if auditing {
				return errNoop
			}
			st.Queue = append(st.Queue, auditJob)
			return nil
		}
		if auditing {
			return errors.New("健檢中，等新清單出來再執行")
		}
		if audit != st.At {
			return errors.New("健檢結果已經更新，請重新整理頁面")
		}
		f, ok := st.find(fix)
		if !ok {
			return errors.New("找不到這一項")
		}
		if r := blocked(f, targetOf(f, installedNow(st.Plugins))); r != "" {
			return errors.New(r)
		}
		switch statusOf(*st, fix) {
		case jobQueued, jobRunning:
			return errNoop
		case jobApplied:
			return errors.New("已套用")
		}
		st.Queue = append(st.Queue, fix)
		return nil
	})
	if err != nil && err != errNoop {
		return err
	}
	kick(done)
	return nil
}

func kick(done func()) {
	optMu.Lock()
	if workerOn {
		optMu.Unlock()
		return
	}
	workerOn = true
	optMu.Unlock()
	busy.Add(1)
	go func() {
		defer busy.Add(-1)
		for {
			st, err := mutate(func(st *optState) error {
				panicked := st.Running != ""
				if panicked {
					st.interrupt("執行時出錯，已中止")
				}
				if len(st.Queue) == 0 {
					workerOn = false
					if !panicked {
						return errQueueEmpty
					}
					return nil
				}
				st.Running, st.Queue, st.RunningSince = st.Queue[0], st.Queue[1:], time.Now().Unix()
				return nil
			})
			if err != nil && err != errQueueEmpty {
				optMu.Lock()
				workerOn = false
				optMu.Unlock()
			}
			if err != nil || st.Running == "" {
				return
			}
			done()
			func() {
				defer logPanic("optimize " + st.Running)
				if st.Running == auditJob {
					runAudit()
				} else {
					runFix(st.Running)
				}
			}()
			done()
		}
	}()
}

func resumeOptimize(done func()) {
	st, _ := mutate(func(st *optState) error {
		if st.Running == "" {
			return errNoop
		}
		st.interrupt("服務重啟，執行被中斷")
		return nil
	})
	if len(st.Queue) > 0 {
		kick(done)
	}
}

func runClaude(timeout time.Duration, prompt string, flags ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, auditBin, append([]string{"-p", prompt, "--no-session-persistence", "--permission-mode", "dontAsk"}, flags...)...)
	cmd.Dir = filepath.Join(home(), ".claude")
	// With ANTHROPIC_API_KEY set, claude -p bills the API instead of the subscription.
	cmd.Env = childEnv(os.Environ())
	cmd.Env = append(cmd.Env, "CLAUDE_CTX_PROBE=1", "CLAUDE_AP_CHILD=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return out.String(), errors.New("超過 " + strconv.Itoa(int(timeout.Minutes())) + " 分鐘，已中止")
	case err != nil:
		return out.String(), errors.New(py.Head(strings.TrimSpace(errb.String()+" "+err.Error()), 300))
	}
	return out.String(), nil
}

func auditPrompt(plugins []plugin) string {
	c := filepath.Join(home(), ".claude")
	var b strings.Builder
	b.WriteString("/claude-api prompt-audit\n\n")
	b.WriteString("Scope (user-level configuration; it is named here, so it is in scope):\n")
	b.WriteString("- " + filepath.Join(c, "CLAUDE.md") + "\n- " + filepath.Join(c, "rules") + "/\n- " + filepath.Join(c, "skills") + "/\n")
	if len(plugins) > 0 {
		b.WriteString("\nInstalled plugins - audit only their skills/, commands/ and agents/ folders. Tag every finding in a plugin with the ownership label given here:\n")
		for _, p := range plugins {
			b.WriteString("- " + p.Name + " (marketplace " + p.Market + ") [" + p.Owner + "]: " + p.Cache + "\n")
		}
	}
	b.WriteString("\nDo not print a report. Return the findings only, in the output schema, one finding per independent fix. " +
		"Write every text field in Traditional Chinese (Taiwan). " +
		"Group them as: CLAUDE.md 與 rules, 使用者 skills, then one group per plugin ownership label. " +
		"files lists every file this one fix touches, a move's destination included, as absolute paths. " +
		"For plugins labelled " + ownOther + ", say in why that the fix has to go to the plugin's author (name the marketplace). " +
		"Use action flag when the fix needs a human decision. Propose only; do not edit any file. " +
		"Wait until every subagent has finished, then submit the findings with the structured output exactly once, as the final step.\n")
	return b.String()
}

func runAudit() {
	me := person{gitConfig("user.name"), gitConfig("user.email")}
	plugins := installedPlugins(me)
	t0 := time.Now()
	out, err := runClaude(auditTimeout, auditPrompt(plugins),
		"--output-format", "stream-json", "--verbose", "--json-schema", findingsSchema,
		"--allowedTools", "Read", "Grep", "Glob", "Bash(git log:*)", "Bash(git blame:*)",
		"--disallowedTools", "Edit", "Write", "NotebookEdit")
	var fs []Finding
	if err == nil {
		if fs, err = parseFindings(out); err != nil {
			os.WriteFile(filepath.Join(tmState(), "prompt_audit.raw.txt"), []byte(out), 0o644)
		}
	}
	secs := int64(time.Since(t0).Seconds())
	mutate(func(st *optState) error {
		if err != nil {
			st.At, st.Seconds, st.OK, st.Error, st.Running = t0.Unix(), secs, false, err.Error(), ""
			return nil
		}
		*st = optState{At: t0.Unix(), Seconds: secs, OK: true, Plugins: plugins, Findings: fs, Fixes: map[string]fixResult{}}
		return nil
	})
	if err == nil {
		os.Remove(auditMD())
	}
}

func OptimizeView() string {
	st := loadState()
	plugins := installedNow(st.Plugins)
	audit := statusOf(st, auditJob)
	var b strings.Builder
	b.WriteString(`<h1 class="view">優化</h1><p class="lede">用 Claude Code 內建的 <code>/claude-api prompt-audit</code> 檢查 ~/.claude 的 CLAUDE.md、rules、skills，以及已安裝 plugin 的 skills、commands、agents，找出為舊模型寫的、彼此矛盾或已經過時的指示。健檢每次跑幾分鐘，用訂閱額度，只提出建議。每一項建議一張卡：你自己的設定、你維護的和你所屬組織的 plugin 有「執行」按鈕，按下會在背景只修那一項，一次做一項。</p>`)
	b.WriteString(`<div id="opt" data-audit="` + strconv.FormatInt(st.At, 10) + `">`)
	btn, status := `<button data-job="audit">執行健檢</button>`, ""
	switch {
	case audit == jobRunning:
		btn = `<button data-job="audit" disabled data-busy>健檢中…</button>`
		status = "健檢中，開始於 " + time.Unix(st.RunningSince, 0).Format("15:04")
	case audit == jobQueued:
		btn = `<button data-job="audit" disabled data-busy>排隊中</button>`
		status = "等目前這一項做完就開始健檢"
	case st.At > 0 && st.OK:
		status = "上次健檢：" + time.Unix(st.At, 0).Format("2006-01-02 15:04") + "，花了 " + strconv.FormatInt(st.Seconds, 10) + " 秒，找到 " + strconv.Itoa(len(st.Findings)) + " 項"
	case st.At > 0:
		status = "上次健檢失敗（" + time.Unix(st.At, 0).Format("2006-01-02 15:04") + "）：" + st.Error
	}
	b.WriteString(`<p>` + btn + ` <span class="dim">` + Esc(status) + `</span></p>`)
	if st.Legacy {
		b.WriteString(`<p class="dim">新版需要重新健檢一次，才會出現可以一鍵執行的建議。</p>`)
	}
	var groups []string
	byGroup := map[string][]Finding{}
	for _, f := range st.Findings {
		if _, ok := byGroup[f.Group]; !ok {
			groups = append(groups, f.Group)
		}
		byGroup[f.Group] = append(byGroup[f.Group], f)
	}
	for _, g := range groups {
		b.WriteString(`<h2 class="nh">` + Esc(g) + `</h2>`)
		for _, f := range byGroup[g] {
			b.WriteString(findingCard(f, targetOf(f, plugins), statusOf(st, f.ID), st.Fixes[f.ID], audit.pending()))
		}
	}
	b.WriteString(`</div>`)
	return b.String()
}

func findingCard(f Finding, t target, state jobState, res fixResult, auditing bool) string {
	label := kinds[t.kind].label
	if t.plug != nil {
		label = "plugin " + t.plug.Name + " · " + label
	}
	var b strings.Builder
	b.WriteString(`<div class="card fnd" id="f-` + Esc(f.ID) + `"><h2><span class="mono">` + Esc(f.ID) + `</span> ` + Esc(f.Title) + `</h2>`)
	b.WriteString(`<p class="tags"><span class="chip">` + confLabel[f.Confidence] + `</span> <span class="chip">` + actionLabel[f.Action] + `</span> <span class="chip">` + Esc(label) + `</span></p>`)
	b.WriteString(`<p class="where">`)
	for i, p := range f.Files {
		if i > 0 {
			b.WriteString(`<br>`)
		}
		b.WriteString(`<code>` + Esc(tilde(p)) + `</code>`)
		if i == 0 && f.Lines != "" {
			b.WriteString(` 第 ` + Esc(f.Lines) + ` 行`)
		}
	}
	b.WriteString(`</p>`)
	if f.Evidence != "" {
		b.WriteString(`<blockquote>` + Esc(f.Evidence) + `</blockquote>`)
	}
	b.WriteString(`<p class="why">` + Esc(f.Why) + `</p>`)
	if f.Diff != "" {
		b.WriteString(foldID("d-"+Esc(f.ID), "建議的修改", diffHTML(f.Diff)))
	}
	b.WriteString(`<div class="fact">` + strings.Join(actions(f, t, state, res, auditing), " ") + `</div>`)
	if d := res.diff(); d != "" {
		title := "實際修改"
		if res.Reverted {
			title = "還原前的修改"
		}
		b.WriteString(foldID("r-"+Esc(f.ID), title, diffHTML(d)))
	}
	b.WriteString(`</div>`)
	return b.String()
}

func actions(f Finding, t target, state jobState, res fixResult, auditing bool) []string {
	var out []string
	reason := blocked(f, t)
	switch {
	case state == jobQueued:
		out = append(out, `<span class="dim" data-busy>排隊中</span>`)
	case state == jobRunning:
		out = append(out, `<span class="dim" data-busy>執行中…</span>`)
	case state == jobApplied:
		out = append(out, `<span class="fok">已套用</span>`, `<button class="ghost" data-revert="`+Esc(f.ID)+`">還原</button>`)
		inSource, inCache := false, false
		for _, c := range res.Files {
			inSource = inSource || (t.plug != nil && under(c.Path, t.plug.Source))
			inCache = inCache || (t.plug != nil && under(c.Path, t.plug.Cache))
		}
		if inSource {
			out = append(out, `<span class="warnchip">未 commit</span><span class="dim">改在 `+Esc(tilde(t.plug.Source))+` 目前的 branch，看過再自己 commit</span>`)
		} else if inCache {
			out = append(out, `<span class="warnchip">plugin 更新後會被蓋掉</span>`)
		}
	case reason != "":
		out = append(out, `<span class="dim">`+Esc(reason)+`</span>`)
	default:
		label, dis := "執行", ""
		switch state {
		case jobFailed:
			label = "重試"
		case jobReverted:
			out = append(out, `<span class="dim">已還原</span>`)
		}
		if auditing {
			dis = " disabled"
		}
		out = append(out, `<button data-job="`+Esc(f.ID)+`"`+dis+`>`+label+`</button>`)
		switch {
		case auditing:
			out = append(out, `<span class="dim">健檢中，等新清單出來再執行</span>`)
		case t.kind == kMine && t.plug.Source != "":
			out = append(out, `<span class="dim">會同時改 cache 和 `+Esc(tilde(t.plug.Source))+`，不會 commit</span>`)
		case t.kind == kMine:
			out = append(out, `<span class="dim">找不到 source repo（`+Esc(t.plug.NoSource)+`），只會改 cache</span>`)
		case t.kind == kOrg:
			out = append(out, `<span class="dim">只會改 cache，plugin 更新後會被蓋掉</span>`)
		}
	}
	if state == jobFailed {
		out = append(out, `<span class="fbad">失敗：`+Esc(res.Error)+`</span>`)
	}
	return out
}

func diffHTML(d string) string {
	var b strings.Builder
	b.WriteString(`<pre class="fdiff">`)
	for _, l := range strings.SplitAfter(strings.TrimRight(d, "\n"), "\n") {
		cls := ""
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "@@"):
			cls = "dh"
		case strings.HasPrefix(l, "+"):
			cls = "da"
		case strings.HasPrefix(l, "-"):
			cls = "dd"
		}
		if cls == "" {
			b.WriteString(Esc(l))
		} else {
			b.WriteString(`<span class="` + cls + `">` + Esc(l) + `</span>`)
		}
	}
	b.WriteString(`</pre>`)
	return b.String()
}

// childEnv is claude -p's environment: without ANTHROPIC_API_KEY, and with the container's
// CLAUDE_CODE_OAUTH_TOKEN trimmed, since a secret typed in ends with the newline of its Enter.
func childEnv(env []string) []string {
	var out []string
	for _, e := range env {
		switch {
		case strings.HasPrefix(e, "ANTHROPIC_API_KEY="):
		case strings.HasPrefix(e, "CLAUDE_CODE_OAUTH_TOKEN="):
			out = append(out, "CLAUDE_CODE_OAUTH_TOKEN="+strings.TrimSpace(strings.TrimPrefix(e, "CLAUDE_CODE_OAUTH_TOKEN=")))
		default:
			out = append(out, e)
		}
	}
	return out
}
