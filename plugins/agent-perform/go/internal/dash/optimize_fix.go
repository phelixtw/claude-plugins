package dash

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"agentperform/internal/ojson"
	"agentperform/internal/py"
)

const (
	editCap      = 512 << 10
	fixTimeout   = 10 * time.Minute
	maxDiffCells = 4_000_000 // the LCS table is len(a)*len(b); past this the diff is "remove all, add all"
)

const editsSchema = `{"type":"object","required":["edits"],"properties":{"edits":{"type":"array","items":{"type":"object",
"required":["path","old","new"],
"properties":{
"path":{"type":"string","description":"absolute path of the file"},
"old":{"type":"string","description":"text copied exactly from the file, long enough to occur once; empty to create a new file"},
"new":{"type":"string","description":"replacement text, or the whole content of a new file"},
"delete_file":{"type":"boolean","description":"true to delete the whole file; old and new are ignored"}}}}}}`

type edit struct {
	Path   string `json:"path"`
	Old    string `json:"old"`
	New    string `json:"new"`
	Delete bool   `json:"delete_file"`
}

// fileChange keeps both sides of a written file so 還原 can put it back; nil is no file.
type fileChange struct {
	Path   string  `json:"path"`
	Before *string `json:"before"`
	After  *string `json:"after"`
}

// The child claude only proposes edits: Claude Code refuses writes under
// ~/.claude even when a rule allows them, and the dashboard writing the
// checked edits itself keeps the child from writing anything at all.
func runFix(id string) {
	st := loadState()
	f, ok := st.find(id)
	var edits []edit
	err := errors.New("找不到這一項")
	if ok {
		t := targetOf(f, installedNow(st.Plugins))
		if r := blocked(f, t); r != "" {
			err = errors.New(r)
		} else {
			edits, err = proposeEdits(f, t)
		}
	}
	mutate(func(st *optState) error {
		st.Running = ""
		f, ok := st.find(id)
		if !ok {
			return nil
		}
		res := fixResult{At: time.Now().Unix()}
		if err == nil {
			res.Files, err = applyEdits(edits, expected(f, targetOf(f, installedNow(st.Plugins))))
		}
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK = true
		}
		st.Fixes[id] = res
		return nil
	})
}

func proposeEdits(f Finding, t target) ([]edit, error) {
	out, err := runClaude(fixTimeout, fixPrompt(f, t), fixFlags(t)...)
	if err != nil {
		return nil, err
	}
	raw, err := structured(out)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Edits []edit `json:"edits"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("Claude 的輸出格式不對：" + py.Head(err.Error(), 120))
	}
	if len(payload.Edits) == 0 {
		return nil, errors.New("Claude 沒有提出任何修改")
	}
	return payload.Edits, nil
}

// applyEdits checks every edit before writing any: each path must be one the
// finding lists, and each old text must occur exactly once.
func applyEdits(edits []edit, allowed []string) ([]fileChange, error) {
	var order []string
	cur := map[string]*string{}
	orig := map[string]*string{}
	for _, e := range edits {
		p := filepath.Clean(e.Path)
		if !slices.Contains(allowed, p) {
			return nil, errors.New("Claude 想改清單外的檔案 " + tilde(p) + "，沒有套用")
		}
		if _, seen := cur[p]; !seen {
			c, err := readText(p)
			if err != nil {
				return nil, err
			}
			cur[p], orig[p] = c, c
			order = append(order, p)
		}
		c := cur[p]
		switch {
		case e.Delete:
			if c == nil {
				return nil, errors.New(tilde(p) + " 已經不存在，沒有套用")
			}
			cur[p] = nil
		case e.Old == "":
			if c != nil {
				return nil, errors.New(tilde(p) + " 已經存在，沒有套用")
			}
			cur[p] = &e.New
		case c == nil:
			return nil, errors.New("找不到 " + tilde(p) + "，沒有套用")
		default:
			switch n := strings.Count(*c, e.Old); n {
			case 1:
				v := strings.Replace(*c, e.Old, e.New, 1)
				cur[p] = &v
			case 0:
				return nil, errors.New(tilde(p) + " 裡找不到要改的原文，沒有套用")
			default:
				return nil, errors.New(tilde(p) + " 裡要改的原文出現 " + strconv.Itoa(n) + " 次，沒有套用")
			}
		}
	}
	var out []fileChange
	for _, p := range order {
		if eqText(orig[p], cur[p]) {
			continue
		}
		out = append(out, fileChange{p, orig[p], cur[p]})
	}
	if len(out) == 0 {
		return nil, errors.New("Claude 提出的修改和現在的內容一樣，沒有東西要改")
	}
	if err := writeChanges(out, false); err != nil {
		return nil, err
	}
	return out, nil
}

// revertFix puts every file back as it was before 執行, but only while each
// still reads exactly as 執行 left it.
func revertFix(id string, audit int64) error {
	_, err := mutate(func(st *optState) error {
		if audit != st.At {
			return errors.New("健檢結果已經更新，請重新整理頁面")
		}
		res, ok := st.Fixes[id]
		if !ok || !res.OK || res.Reverted {
			return errors.New("這一項沒有可以還原的修改")
		}
		for _, c := range res.Files {
			now, err := readText(c.Path)
			if err != nil {
				return err
			}
			if !eqText(now, c.After) {
				return errors.New(tilde(c.Path) + " 在套用後又被改過，沒有還原")
			}
		}
		if err := writeChanges(res.Files, true); err != nil {
			return err
		}
		res.Reverted, res.At = true, time.Now().Unix()
		st.Fixes[id] = res
		return nil
	})
	return err
}

func writeChanges(cs []fileChange, back bool) error {
	for _, c := range cs {
		v := c.After
		if back {
			v = c.Before
		}
		var err error
		if v == nil {
			err = os.Remove(c.Path)
		} else {
			os.MkdirAll(filepath.Dir(c.Path), 0o755)
			err = os.WriteFile(c.Path, []byte(*v), 0o644)
		}
		if err != nil {
			return errors.New("寫入 " + tilde(c.Path) + " 失敗：" + py.Head(err.Error(), 120))
		}
	}
	return nil
}

func readText(p string) (*string, error) {
	b, err := os.ReadFile(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, errors.New("讀不到 " + tilde(p) + "：" + py.Head(err.Error(), 120))
	case len(b) > editCap:
		return nil, errors.New(tilde(p) + " 超過 512 KB，不自動修改")
	case bytes.IndexByte(b, 0) >= 0:
		return nil, errors.New(tilde(p) + " 不是文字檔，不自動修改")
	}
	s := string(b)
	return &s, nil
}

func eqText(a, b *string) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func (r fixResult) diff() string {
	var d string
	for _, c := range r.Files {
		d += fileDiff(tilde(c.Path), c.Before, c.After)
	}
	return d
}

func expected(f Finding, t target) []string {
	out := slices.Clone(f.Files)
	if t.kind == kMine && t.plug.Source != "" {
		for _, p := range f.Files {
			rel, _ := filepath.Rel(t.plug.Cache, p)
			out = append(out, filepath.Join(t.plug.Source, rel))
		}
	}
	return out
}

func fixFlags(t target) []string {
	flags := []string{"--output-format", "stream-json", "--verbose", "--json-schema", editsSchema,
		"--allowedTools", "Read", "Grep", "Glob",
		"--disallowedTools", "Edit", "Write", "Bash", "NotebookEdit"}
	if t.plug != nil {
		flags = append(flags, "--add-dir", t.plug.Cache)
		if t.plug.Source != "" {
			flags = append(flags, "--add-dir", t.plug.Source)
		}
	}
	return flags
}

// fixPrompt opens by ruling out the workflows a user's CLAUDE.md may ask
// for (interviews, planning), since the child claude loads it too.
func fixPrompt(f Finding, t target) string {
	var j bytes.Buffer
	enc := json.NewEncoder(&j)
	enc.SetEscapeHTML(false)
	enc.Encode(f)
	var b strings.Builder
	b.WriteString("This is a fully specified edit from an approved prompt-audit finding. " +
		"Do not run any interview, grilling, brainstorming or planning workflow, do not load skills for it, and do not ask questions.\n\n")
	b.WriteString("Work out the edits for exactly one finding from a prompt audit, and nothing else. You cannot write files: " +
		"read the files, then submit the edits through the structured output, once. The dashboard applies them.\n" +
		"Finding (JSON): " + j.String() + "Edit only these files:\n")
	for _, p := range expected(f, t) {
		b.WriteString("- " + p + "\n")
	}
	if t.kind == kMine && t.plug.Source != "" {
		b.WriteString("\nEach file under " + t.plug.Cache + " has a copy under " + t.plug.Source + " at the same relative path. " +
			"Submit the identical change for both copies. If they already differ, apply the intent to each.\n")
	}
	b.WriteString("\nEach edit replaces old with new in one file. Copy old exactly from the file as you read it, whitespace included, " +
		"with enough surrounding text that it occurs exactly once. Several edits to one file apply in order. " +
		"To create a file, leave old empty and put the whole content in new; to delete a file, set delete_file.\n")
	return b.String()
}

func fileDiff(p string, a, b *string) string {
	from, to, as, bs := p, p, "", ""
	if a == nil {
		from = "/dev/null"
	} else {
		as = *a
	}
	if b == nil {
		to = "/dev/null"
	} else {
		bs = *b
	}
	return udiff(from, to, as, bs)
}

func udiff(from, to, a, b string) string {
	al, bl := lines(a), lines(b)
	type op struct {
		k    byte
		line string
	}
	var ops []op
	if len(al)*len(bl) > maxDiffCells {
		for _, l := range al {
			ops = append(ops, op{'-', l})
		}
		for _, l := range bl {
			ops = append(ops, op{'+', l})
		}
	} else {
		n, m := len(al), len(bl)
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if al[i] == bl[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && al[i] == bl[j]:
				ops = append(ops, op{' ', al[i]})
				i, j = i+1, j+1
			case j == m || (i < n && lcs[i+1][j] >= lcs[i][j+1]):
				ops = append(ops, op{'-', al[i]})
				i++
			default:
				ops = append(ops, op{'+', bl[j]})
				j++
			}
		}
	}
	aAt, bAt := make([]int, len(ops)+1), make([]int, len(ops)+1)
	for k, o := range ops {
		aAt[k+1], bAt[k+1] = aAt[k], bAt[k]
		if o.k != '+' {
			aAt[k+1]++
		}
		if o.k != '-' {
			bAt[k+1]++
		}
	}
	const ctx = 3
	var w strings.Builder
	w.WriteString("--- " + from + "\n+++ " + to + "\n")
	for k := 0; k < len(ops); {
		for k < len(ops) && ops[k].k == ' ' {
			k++
		}
		if k == len(ops) {
			break
		}
		start, end := max(0, k-ctx), k
		for {
			for end < len(ops) && ops[end].k != ' ' {
				end++
			}
			next := end
			for next < len(ops) && ops[next].k == ' ' {
				next++
			}
			if next < len(ops) && next-end <= 2*ctx {
				end = next
				continue
			}
			end = min(end+ctx, next)
			break
		}
		na, nb := aAt[end]-aAt[start], bAt[end]-bAt[start]
		sa, sb := aAt[start], bAt[start]
		if na > 0 {
			sa++
		}
		if nb > 0 {
			sb++
		}
		w.WriteString("@@ -" + strconv.Itoa(sa) + "," + strconv.Itoa(na) + " +" + strconv.Itoa(sb) + "," + strconv.Itoa(nb) + " @@\n")
		for _, o := range ops[start:end] {
			w.WriteByte(o.k)
			if strings.HasSuffix(o.line, "\n") {
				w.WriteString(o.line)
			} else {
				w.WriteString(o.line + "\n\\ No newline at end of file\n")
			}
		}
		k = end
	}
	return w.String()
}

func sourceDir(market, name string) (dir, why string) {
	src := ojson.Field(ojson.Field(readJSON(filepath.Join(home(), ".claude", "plugins", "known_marketplaces.json")), market), "source")
	var repo string
	switch getStr(src, "source", "") {
	case "github":
		r := getStr(src, "repo", "")
		if repo = findClone(normRemote("github.com/" + r)); repo == "" {
			return "", "~/Gits 裡找不到 " + r + " 的 clone"
		}
	case "git":
		u := getStr(src, "url", "")
		if repo = findClone(normRemote(u)); repo == "" {
			return "", "~/Gits 裡找不到 " + u + " 的 clone"
		}
	case "directory":
		repo = getStr(src, "path", "")
	case "":
		return "", "known_marketplaces.json 裡沒有 " + market
	default:
		return "", market + " 的來源不是 GitHub、git 或本機資料夾"
	}
	if dir = pluginDir(repo, name); dir == "" {
		return "", tilde(repo) + " 裡找不到 " + name
	}
	return dir, ""
}

func findClone(want string) string {
	if want == "" {
		return ""
	}
	var gits []string
	for _, pat := range []string{"*", "*/*"} {
		m, _ := filepath.Glob(filepath.Join(home(), "Gits", pat, ".git"))
		gits = append(gits, m...)
	}
	best := ""
	for _, g := range gits {
		if st, err := os.Stat(g); err != nil || !st.IsDir() { // a worktree's .git is a file
			continue
		}
		repo := filepath.Dir(g)
		if normRemote(gitOut(repo, "remote", "get-url", "origin")) != want || gitOut(repo, "rev-parse", "--git-common-dir") != ".git" {
			continue
		}
		if best == "" || len(repo) < len(best) {
			best = repo
		}
	}
	return best
}

func gitOut(repo string, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	return strings.TrimSpace(string(out))
}

func pluginDir(repo, name string) string {
	mk := readJSON(filepath.Join(repo, ".claude-plugin", "marketplace.json"))
	root := getStr(ojson.Field(mk, "metadata"), "pluginRoot", "")
	var cands []string
	if ps, ok := ojson.Field(mk, "plugins").([]any); ok {
		for _, p := range ps {
			if s, ok := ojson.Field(p, "source").(string); ok && getStr(p, "name", "") == name {
				cands = append(cands, s, filepath.Join(root, s))
			}
		}
	}
	for _, c := range append(cands, filepath.Join(root, name), filepath.Join("plugins", name)) {
		if d := filepath.Join(repo, c); fileExists(filepath.Join(d, ".claude-plugin", "plugin.json")) {
			return d
		}
	}
	return ""
}

func normRemote(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	} else if at := strings.Index(u, "@"); at >= 0 && strings.Contains(u[at:], ":") {
		u = strings.Replace(u[at+1:], ":", "/", 1)
	}
	if at := strings.LastIndex(u, "@"); at >= 0 {
		u = u[at+1:]
	}
	return strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
}

func lines(s string) []string {
	ls := strings.SplitAfter(s, "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	return ls
}
