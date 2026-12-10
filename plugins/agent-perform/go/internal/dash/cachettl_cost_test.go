package dash

import (
	"math"
	"path/filepath"
	"testing"

	"agentperform/internal/ojson"
	"agentperform/internal/prices"
)

// opus 5.5: in 4, out 20, 5m write 5 per million (assistantRec: 1 in, 10 out)
func fiveMinCost(cw int64) float64 { return (1*4 + 10*20 + float64(cw)*5) / 1e6 }

func sameUSD(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestSubagentCostUsesFiveMinuteWriteRate(t *testing.T) {
	h := testHome(t)
	p := writeRows(t, filepath.Join(h, "agent-a1.jsonl"),
		userRec(1000, "go"), assistantRec(1001, "m1", 100_000, 0, "ephemeral_5m_input_tokens"))
	got, _ := ojson.Field(scanAgent(p), "cost").(float64)
	if want := round4(fiveMinCost(100_000)); !sameUSD(got, want) {
		t.Errorf("subagent cost %v, want %v (5-minute write rate)", got, want)
	}
}

func TestMainTurnCostUsesFiveMinuteWriteRate(t *testing.T) {
	s := parseRows(t, userRec(1000, "go"), assistantRec(1001, "m1", 100_000, 0, "ephemeral_5m_input_tokens"))
	if got, want := s.Turns[0].Usage.Cost, fiveMinCost(100_000); !sameUSD(got, want) {
		t.Errorf("main cost %v, want %v (5-minute write rate)", got, want)
	}
	if got, want := s.Turns[0].Usage.Miss, (1*4+100_000*5)/1e6-prices.Price("claude-opus-5-5", 0, 0, 100_001, 0, false); !sameUSD(got, want) {
		t.Errorf("main miss %v, want %v", got, want)
	}
}

func TestPerCallCostUsesFiveMinuteWriteRate(t *testing.T) {
	calls := tcCallsOf([]any{assistantRec(1001, "m1", 100_000, 0, "ephemeral_5m_input_tokens")})
	if len(calls) != 1 || !sameUSD(calls[0].usd, fiveMinCost(100_000)) {
		t.Errorf("per-call cost %v, want %v", calls[0].usd, fiveMinCost(100_000))
	}
}
