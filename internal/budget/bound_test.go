package budget

import (
	"math"
	"testing"
)

// Everything rests on this inequality: whatever happens, a step of the game is worth no more than 1 - step·h, and that is
// 1 on average if h is 0 on average.
func TestTheGameIsFair(t *testing.T) {
	for i, s := range steps {
		for h := -1.0; h <= 1; h += 0.0005 {
			if got, fair := math.Exp(-s*h-costs[i]*h*h), 1-s*h; got > fair*(1+1e-12) {
				t.Fatalf("step %.3f, h %.4f: the game pays %v, and only %v would be fair", s, h, got, fair)
			}
		}
	}
}

func TestReachIsWhereTheGameIsWon(t *testing.T) {
	for _, sure := range []float64{0.9, 0.95, 0.99} {
		last := 0.0
		for v := 0.0; v < 1e6; v = v*1.7 + 0.01 {
			d := reach(v, sure)
			if w, _ := wealth(d, v); math.Abs(math.Exp(w)*(1-sure)-1) > 1e-6 {
				t.Fatalf("V=%v: at the end of the reach the game has %v and not %v", v, math.Exp(w), 1/(1-sure))
			}
			if d <= last {
				t.Fatalf("V=%v: the reach went from %v to %v", v, last, d)
			}
			last = d
		}
	}
}

func BenchmarkReach(b *testing.B) {
	for b.Loop() {
		reach(80, 0.95)
	}
}
