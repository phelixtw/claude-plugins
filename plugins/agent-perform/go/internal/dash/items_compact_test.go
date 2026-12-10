package dash

import (
	"path/filepath"
	"strings"
	"testing"
)

// A compaction in the middle of turn 2 must not push the chart's first turn past turn 2.
func TestStartTurnCompactedMidTurn(t *testing.T) {
	testHome(t)
	now := 1_700_000_000.0
	path := writeRows(t, filepath.Join(projects(), "-x", "mid-compact.jsonl"),
		userRec(now, "first prompt"),
		assistantRec(now+1, "m1", 1_000, 0, ""),
		userRec(now+10, "second prompt"),
		assistantRec(now+11, "m2", 1_000, 1_000, ""),
		obj("type", "system", "subtype", "compact_boundary", "timestamp", iso(now+12)),
		obj("type", "user", "timestamp", iso(now+13), "isCompactSummary", true,
			"message", obj("role", "user", "content", "summary of the earlier conversation")),
		assistantRec(now+14, "m3", 500, 0, ""),
		userRec(now+20, "third prompt"),
		assistantRec(now+21, "m4", 500, 500, ""),
	)
	at := now + 10
	items, _, turn, meta := ItemsForTest(path, &at, 0, false)
	if turn != 2 {
		t.Fatalf("turn = %d, want 2", turn)
	}
	if meta.StartTurn != 2 {
		t.Fatalf("StartTurn = %d, want 2 (the viewed turn)", meta.StartTurn)
	}
	_ = items

	// A compaction between turns still starts the chart at the next turn.
	at = now + 20
	_, _, turn, meta = ItemsForTest(path, &at, 0, false)
	if turn != 3 || meta.StartTurn != 3 {
		t.Fatalf("turn = %d, StartTurn = %d, want 3 and 3", turn, meta.StartTurn)
	}
}

// An auto compact on the next prompt, after the turn went idle, is not part of
// the context of that turn's last call.
func TestCompactionAfterTurnEnds(t *testing.T) {
	testHome(t)
	now := 1_700_000_000.0
	path := writeRows(t, filepath.Join(projects(), "-x", "late-compact.jsonl"),
		userRec(now, "first prompt"),
		assistantRec(now+1, "m1", 1_000, 0, ""),
		userRec(now+10, "second prompt"),
		assistantRec(now+11, "m2", 1_000, 1_000, ""),
		obj("type", "system", "subtype", "compact_boundary", "timestamp", iso(now+3600)),
		obj("type", "user", "timestamp", iso(now+3601), "isCompactSummary", true,
			"message", obj("role", "user", "content", "summary of the earlier conversation")),
		userRec(now+3602, "third prompt"),
		assistantRec(now+3603, "m3", 500, 0, ""),
	)
	at := now + 10
	items, _, turn, meta := ItemsForTest(path, &at, 0, false)
	if turn != 2 || meta.StartTurn != 1 || meta.Compacts != 0 {
		t.Fatalf("turn = %d, StartTurn = %d, Compacts = %d, want 2, 1, 0", turn, meta.StartTurn, meta.Compacts)
	}
	for _, it := range items {
		if it.Cat == "summary" {
			t.Fatal("the later compaction's summary is in the turn's context")
		}
	}
	at = now + 3602
	if _, _, turn, meta = ItemsForTest(path, &at, 0, false); turn != 3 || meta.StartTurn != 3 || meta.Compacts != 1 {
		t.Fatalf("turn = %d, StartTurn = %d, Compacts = %d, want 3, 3, 1", turn, meta.StartTurn, meta.Compacts)
	}
}

// The chart shows what the API reported: each column is the turn's largest
// context, each layer the growth over the turn before, restarting after a compaction.
func TestTurnChartUsesReportedSizes(t *testing.T) {
	meta := &Meta{CompactMarks: []CompactMark{{After: 2}}, PromptAt: make([]*float64, 6)}
	peaks := map[int]int64{1: 45_000, 2: 263_000, 3: 69_000, 4: 0, 5: 222_000, 6: 200_000}
	svg := turnChart(meta, 6, "s", peaks)
	for _, want := range []string{
		"#1 開始時已有 45,000 token", "#2 比上一個回合多 218,000 token",
		"#3 壓縮後已有 69,000 token", "#5 比上一個回合多 153,000 token",
		"#4 沒有回報用量（呼叫失敗）", "自動壓縮", "200,000 token</text>", "這個回合 200k",
		"#6 context 最大 200,000 token",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("chart lacks %q", want)
		}
	}
	if strings.Count(svg, "#1 開始時已有") != 2 { // columns #1 and #2 only, not past the compaction
		t.Errorf("#1's layer appears %d times, want 2", strings.Count(svg, "#1 開始時已有"))
	}
	// #6 shrank by 22,000 without a compaction: it comes off #5's layer.
	if !strings.Contains(svg, "#5 比上一個回合多 131,000 token") {
		t.Error("a shrink without a compaction should come off the newest layer")
	}
}
