package prices

import (
	"math"
	"testing"
)

// Each cache write is charged at the rate of its own TTL; an unsplit write keeps the 1-hour rate.
func TestCallChargesEachWriteAtItsOwnTTL(t *testing.T) {
	current.Store(builtin)
	m := "claude-opus-5-5" // in 4, out 20, read 0.2, 1h write 8, 5m write 5 per million
	cases := []struct {
		name          string
		cw, cw5, want float64
	}{
		{"all 5m", 1_000_000, 1_000_000, 5},
		{"all 1h", 1_000_000, 0, 8},
		{"mixed", 1_000_000, 400_000, 0.4*5 + 0.6*8},
		{"5m larger than total is capped", 1_000_000, 2_000_000, 5},
	}
	for _, c := range cases {
		if got := Call(m, 0, 0, 0, c.cw, c.cw5); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if got, want := Call(m, 10, 20, 30, 40, 0), Price(m, 10, 20, 30, 40, false); got != want {
		t.Errorf("no 5m part: %v, want the old 1-hour price %v", got, want)
	}
}
