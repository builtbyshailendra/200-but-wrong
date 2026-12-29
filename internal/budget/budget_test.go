package budget

import (
	"math"
	"math/rand/v2"
	"testing"
)

// traffic says how often each version is right on the next conversation. It may look at everything that has happened.
type traffic func(b *Book, n int) (old, new float64)

var evening = func(n int) float64 { return 0.5 + 0.45*math.Sin(float64(n)/300) }

var nasty = map[string]traffic{
	"the same all day":              func(b *Book, n int) (old, new float64) { return 0.9, 0.9 },
	"nearly always right":           func(b *Book, n int) (old, new float64) { return 0.99, 0.99 },
	"harder at night":               func(b *Book, n int) (old, new float64) { return evening(n), evening(n) },
	"harder when the share is high": func(b *Book, n int) (old, new float64) { return 1 - b.Share(), 1 - b.Share() },
	"better by day, worse at night": func(b *Book, n int) (old, new float64) { return 0.5, evening(n) },
	"turns bad after a good start": func(b *Book, n int) (old, new float64) {
		if n > 400 {
			return 0.9, 0.5
		}
		return 0.7, 0.95
	},
	"does what the book doesn't expect": func(b *Book, n int) (old, new float64) {
		if b.Best() > 0 {
			return 0.2, 0.9
		}
		return 0.9, 0.2
	},
	"as good, until it looks good": func(b *Book, n int) (old, new float64) {
		if b.High < b.Margin*b.Sent+3 {
			return 1, 0
		}
		return 0.8, 0.8
	},
}

// play runs a release and tells how it went. The verdict doesn't stop it, so that the range has every chance to be wrong.
func play(say traffic, r Rules, rng *rand.Rand, length int) (b *Book, low, high, overrun bool) {
	b = New(r)
	harm := 0.0
	for n := range length {
		old, new := say(b, n)
		harm += b.Share() * (old - new)
		id, toNew := b.Next(rng.Float64(), "")
		right := old
		if toNew {
			right = new
		}
		score := 0.0
		if rng.Float64() < right {
			score = 1
		}
		b.Score(id, score)
		low, high, overrun = low || harm < b.Low-1e-9, high || harm > b.High+1e-9, overrun || harm > b.Budget+1e-9
		b.Verdict = "" // go on
	}
	return
}

func TestTheRangeIsRightAtEveryMoment(t *testing.T) {
	const runs = 300
	for name, say := range nasty {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(1, 2))
			var tooHigh, tooLow, overruns int
			for range runs {
				_, low, high, overrun := play(say, Rules{Budget: 60}, rng, 2000)
				if low {
					tooHigh++
				}
				if high {
					tooLow++
				}
				if overrun {
					overruns++
				}
			}
			t.Logf("the truth was below the range in %d of %d releases, above it in %d, and above the budget in %d", tooHigh, runs, tooLow, overruns)
			if most := int(0.05*runs + 3*math.Sqrt(0.05*0.95*runs)); tooHigh > most || tooLow > most || overruns > most {
				t.Errorf("that is more than 1 in 20")
			}
		})
	}
}

func TestAnswersWithoutAScoreCountAsWrong(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	b := New(Rules{Budget: 30})
	var open []int
	for range 50000 {
		if rng.IntN(3) > 0 {
			id, _ := b.Next(rng.Float64(), "")
			open = append(open, id)
		} else if len(open) > 0 && b.Settled < 60 {
			i := rng.IntN(len(open))
			b.Score(open[i], float64(rng.IntN(2)))
			open[i] = open[len(open)-1]
			open = open[:len(open)-1]
		}
		if b.AtRisk() > b.Budget+1e-9 {
			t.Fatalf("%.2f wrong answers are possible, with a budget of %v", b.AtRisk(), b.Budget)
		}
	}
	if b.Verdict == "" && b.Share() != 0 {
		t.Errorf("nobody scores any more, and still %.0f%% of the conversations go to the new version", 100*b.Share())
	}
}

func TestTheOrderOfTheScoresDoesntMatter(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for range 200 {
		var books [2]*Book
		scores := make([]float64, 60)
		for i := range scores {
			scores[i] = rng.Float64()
		}
		coins := rand.New(rand.NewPCG(rng.Uint64(), 1))
		throw := make([]float64, len(scores))
		for i := range throw {
			throw[i] = coins.Float64()
		}
		for k := range books {
			b := New(Rules{})
			for i := range scores {
				b.Next(throw[i], "")
			}
			order := rng.Perm(len(scores))
			for _, i := range order {
				if i%7 == 0 {
					b.Lost(i)
				} else {
					b.Score(i, scores[i])
				}
			}
			books[k] = b
		}
		if a, b := books[0], books[1]; a.Low != b.Low || a.High != b.High || a.Verdict != b.Verdict || a.Settled != b.Settled {
			t.Fatalf("one order says %v to %v, another says %v to %v", a.Low, a.High, b.Low, b.High)
		}
	}
}

func TestLostScoresMakeTheRangeWider(t *testing.T) {
	run := func(lost bool) *Book {
		rng := rand.New(rand.NewPCG(7, 8))
		b := New(Rules{})
		for i := range 300 {
			id, _ := b.Next(rng.Float64(), "")
			if score := float64(rng.IntN(2)); lost && i%10 == 0 {
				b.Lost(id)
			} else {
				b.Score(id, score)
			}
			b.Verdict = "" // go on
		}
		return b
	}
	if all, some := run(false), run(true); some.Low >= all.Low || some.High <= all.High {
		t.Errorf("with all scores: %.1f to %.1f. With some lost: %.1f to %.1f", all.Low, all.High, some.Low, some.High)
	}
}

func TestVerdicts(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for _, c := range []struct {
		old, new float64
		want     string
		atLeast  int // of 200
	}{
		{0.90, 0.95, Ship, 199},
		{0.90, 0.90, Ship, 180},
		{0.90, 0.70, Worse, 180},
		{0.90, 0.10, Worse, 199},
		{0.50, 0.00, Worse, 199},
	} {
		got, long := 0, 0
		for range 200 {
			b := New(Rules{})
			for b.Verdict == "" {
				id, toNew := b.Next(rng.Float64(), "")
				right := c.old
				if toNew {
					right = c.new
				}
				score := 0.0
				if rng.Float64() < right {
					score = 1
				}
				b.Score(id, score)
				long++
			}
			if b.Verdict == c.want {
				got++
			}
		}
		t.Logf("old %.2f, new %.2f: %s in %d of 200 releases, after %d conversations on average", c.old, c.new, c.want, got, long/200)
		if got < c.atLeast {
			t.Errorf("old %.2f, new %.2f: %s in only %d of 200 releases", c.old, c.new, c.want, got)
		}
	}
}

func TestEveryReleaseEnds(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	for range 3000 {
		b := New(Rules{Budget: math.Exp(rng.Float64() * 6), Margin: 0.01 + 0.2*rng.Float64(), MinShare: 0.05 + 0.4*rng.Float64()})
		old, new, n := rng.Float64(), rng.Float64(), 0
		for ; b.Verdict == ""; n++ {
			id, toNew := b.Next(rng.Float64(), "")
			right := old
			if toNew {
				right = new
			}
			score := 0.0
			if rng.Float64() < right {
				score = 1
			}
			b.Score(id, score)
			if n > 2e6 {
				t.Fatalf("still no verdict after %d conversations: old %.2f, new %.2f, %+v", n, old, new, b.Rules)
			}
		}
	}
}

func TestNonsenseIsIgnored(t *testing.T) {
	b := New(Rules{})
	id, _ := b.Next(0.5, "")
	b.Score(id+1, 1)
	b.Score(-1, 1)
	b.Score(id, 2)
	b.Score(id, math.NaN())
	if b.Settled != 0 || b.Waiting() != 1 {
		t.Fatal("a score that makes no sense was written into the book")
	}
	b.Score(id, 1)
	b.Score(id, 0)
	if b.Settled != 1 || b.all.sum != 1 {
		t.Fatal("the first score counts, and only once")
	}
}
