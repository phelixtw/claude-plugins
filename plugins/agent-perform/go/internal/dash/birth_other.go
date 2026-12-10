//go:build !darwin

package dash

import (
	"bufio"
	"os"
	"strings"
	"time"

	"agentperform/internal/ojson"
)

// birthTime stands in for st_birthtime, which the Linux container cannot read over virtiofs:
// a transcript's first timestamp is when the conversation started; any other file falls back to its mtime.
func birthTime(path string, st os.FileInfo) float64 {
	if strings.HasSuffix(path, ".jsonl") {
		if t, ok := firstTimestamp(path); ok {
			return float64(t.UnixNano()) / 1e9
		}
	}
	return float64(st.ModTime().UnixNano()) / 1e9
}

// firstTimestamp is the first "timestamp" among a transcript's opening lines; the first lines
// can be summaries or snapshots without one.
func firstTimestamp(path string) (time.Time, bool) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for i := 0; i < 50 && sc.Scan(); i++ {
		v, err := ojson.Parse(sc.Bytes())
		if err != nil {
			continue
		}
		if s, ok := ojson.Obj(v).Get("timestamp"); ok {
			if str, ok := s.(string); ok {
				if t, err := time.Parse(time.RFC3339Nano, str); err == nil {
					return t, true
				}
			}
		}
	}
	return time.Time{}, false
}
