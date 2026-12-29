// Package budget rolls out a new version of something that answers questions, and keeps count of the wrong answers this costs.
//
// Every conversation goes to the old or to the new version by the toss of a coin. Later, somebody says how good the answer
// was: 1 is right, 0 is wrong, and anything between is allowed. From that, the book works out how many extra wrong answers
// the new version has caused so far, as a range that is right with 95% certainty at every moment. The range decides:
//
//   - Its high end is less than the margin allows: the new version has proven itself. Ship it.
//   - Its low end is above zero: the new version is worse. Go back.
//   - Its high end never goes above the budget, because the new version gets fewer conversations before that can happen.
//
// None of this assumes anything about the conversations. They can get harder at night, depend on each other, or change
// while the new version gets more of them. Only the coin has to be fair, and that one is thrown here.
package budget

import "math"

// Rules are what you decide before the release.
type Rules struct {
	Budget   float64 `json:"budget"`    // how many extra wrong answers the release may cause
	Margin   float64 `json:"margin"`    // ship it once it's clear that it is at most this much worse: 0.05 is 5 in 100
	Sure     float64 `json:"sure"`      // how sure to be of each claim
	MinShare float64 `json:"min_share"` // the new version gets at least this share of the conversations, and
	MaxShare float64 `json:"max_share"` // at most this one, until it has proven itself
}

// Usual fills in what was left open.
func (r Rules) Usual() Rules {
	for _, x := range []struct {
		at    *float64
		usual float64
	}{{&r.Budget, 100}, {&r.Margin, 0.05}, {&r.Sure, 0.95}, {&r.MinShare, 0.2}, {&r.MaxShare, 0.5}} {
		if *x.at == 0 {
			*x.at = x.usual
		}
	}
	return r
}

// The three ways in which a release can end.
const (
	Ship  = "ship"  // the new version is fine
	Worse = "worse" // the new version is worse than the old one
	Spent = "spent" // nobody can say yet, and what is left of the budget won't be enough to find out
)

const (
	hurry  = 1     // a version as good as the old one must be able to have this much bad luck and still make it, in standard deviations: 5 in 6 do
	giveUp = -1.28 // if it needs this much good luck, which 1 in 10 have, it's over
	early  = 100   // but not in the first conversations, when nobody knows yet how much the scores vary
	every  = 10    // conversations between two thoughts about the share
)

type entry struct {
	share, guess float64
	kind         string
	toNew, done  bool
	low, high    float64 // the score, or what it can be
}

type tally struct{ sum, n float64 }

// Book is one release.
type Book struct {
	Rules
	Verdict string

	Settled   int     // how many conversations are in the numbers below
	Taken     int     // how many of them the new version got
	Sent      float64 // and how many it should have got, by their shares
	Low, High float64 // how many extra wrong answers that has caused, at least and at most

	first   int     // number of the oldest conversation that isn't settled
	open    []entry // the ones since then, in the order in which they came
	waiting float64 // their shares

	least, leastSq float64 // the sum of h and of its square, with the best that the lost scores can mean
	most, mostSq   float64 // and with the worst
	noise          float64 // how far the scores were from the guesses, squared
	all            tally
	kinds          map[string]tally

	pace float64 // the share of the next conversation, if the budget allows it
}

// New starts a release.
func New(r Rules) *Book {
	b := &Book{Rules: r.Usual(), kinds: map[string]tally{}}
	b.think()
	return b
}

// Next sends one more conversation to one of the versions. The coin is a random number from 0 up to 1. The kind is
// something that is known before the answer, like the subject. It may be empty, but it saves conversations.
func (b *Book) Next(coin float64, kind string) (id int, toNew bool) {
	e := entry{share: b.Share(), kind: kind, guess: b.guess(kind)}
	e.toNew = coin < e.share
	b.open = append(b.open, e)
	b.waiting += e.share
	return b.first + len(b.open) - 1, e.toNew
}

// Score says how good the answer was, from 0 to 1.
func (b *Book) Score(id int, score float64) { b.settle(id, score, score) }

// Lost says that nobody will ever know. The budget then counts it as wrong.
func (b *Book) Lost(id int) { b.settle(id, 0, 1) }

func (b *Book) settle(id int, low, high float64) {
	i := id - b.first
	if i < 0 || i >= len(b.open) || b.open[i].done || !(low >= 0 && high <= 1) {
		return
	}
	b.open[i].low, b.open[i].high, b.open[i].done = low, high, true
	// In the order in which they came. If wrong answers take longer to be found, the right ones must not count first.
	for len(b.open) > 0 && b.open[0].done && b.Verdict == "" {
		b.write(b.open[0])
		b.open = b.open[1:]
		b.first++
	}
}

// guess is what the score will probably be. The better the guess, the narrower the range. It may be bad, but it must
// not know anything about this conversation that happens after the coin is thrown.
func (b *Book) guess(kind string) float64 {
	all := (b.all.sum + 0.5) / (b.all.n + 1)
	k := b.kinds[kind]
	return (k.sum + 5*all) / (k.n + 5)
}

func (b *Book) write(e entry) {
	// What does it cost that this conversation could go to the new version? On average, share·(old score - new score).
	// Only one of the two scores is known, but h has the same average, whatever the guess is.
	h := func(ifNew, ifOld float64) float64 {
		if e.toNew {
			return e.guess - ifNew
		}
		return (ifOld - e.guess) * e.share / (1 - e.share)
	}
	most, least := h(e.low, e.high), h(e.high, e.low)
	b.most, b.mostSq = b.most+most, b.mostSq+most*most
	b.least, b.leastSq = b.least+least, b.leastSq+least*least
	b.Settled++
	if e.toNew {
		b.Taken++
	}
	b.Sent += e.share
	b.waiting -= e.share
	up := reach(b.mostSq, b.Sure)
	down := up
	if b.leastSq != b.mostSq {
		down = reach(b.leastSq, b.Sure)
	}
	b.High = min(b.High+e.share, b.most+up)
	b.Low = max(b.Low-e.share, b.least-down)

	score := (e.low + e.high) / 2
	b.noise += (score - e.guess) * (score - e.guess)
	b.all = tally{b.all.sum + score, b.all.n + 1}
	b.kinds[e.kind] = tally{b.kinds[e.kind].sum + score, b.kinds[e.kind].n + 1}

	switch {
	case b.High <= b.Margin*b.Sent && b.Sent > 0:
		b.Verdict = Ship
	case b.Low > 0:
		b.Verdict = Worse
	case b.Budget-b.High < b.MinShare/2 && b.waiting < 1e-6:
		b.Verdict = Spent // no room for one more, and no news to come
	case b.Settled%every == 0:
		b.think()
	}
}

// Share is the chance that the next conversation goes to the new version.
func (b *Book) Share() float64 {
	switch b.Verdict {
	case Ship:
		return 1
	case Worse, Spent:
		return 0
	}
	// Answers that nobody has looked at yet could all be wrong.
	left := b.Budget - b.High - b.waiting
	if left < b.MinShare/2 {
		return 0
	}
	return min(b.pace, left)
}

// think looks for the largest share at which a version as good as the old one can still have some bad luck and make it.
func (b *Book) think() {
	switch low := b.luck(b.MinShare); {
	case low < giveUp && b.Settled >= early:
		b.Verdict = Spent
	case low <= hurry:
		b.pace = b.MinShare
	case b.luck(b.MaxShare) >= hurry:
		b.pace = b.MaxShare
	default:
		lo, hi := b.MinShare, b.MaxShare
		for range 12 {
			if mid := (lo + hi) / 2; b.luck(mid) >= hurry {
				lo = mid
			} else {
				hi = mid
			}
		}
		b.pace = lo
	}
}

// luck says how much bad luck a version as good as the old one can have from now on, and still prove itself within the
// budget, if it gets this share. It is counted in standard deviations. If it is negative, it needs good luck.
//
// The proof is there when High is down to Margin·Sent, and High must not go above the budget. So the new version can get
// Budget/Margin conversations in all. Each one makes the range wider, by more if the share is large: then the old version
// gets fewer, and there is less to compare with. A hurry costs wrong answers.
func (b *Book) luck(share float64) float64 {
	rest := b.Budget/b.Margin - b.Sent
	if rest <= 0 {
		return math.Inf(-1)
	}
	noise := (b.noise + 0.25*10) / (float64(b.Settled) + 10) // from 0.25, the most that it can be, to what it is
	more := noise * rest / (1 - share)
	return (b.Budget - b.most - reach(b.mostSq+more, b.Sure)) / math.Sqrt(more)
}

// Waiting is how many conversations have no score yet.
func (b *Book) Waiting() int { return len(b.open) }

// AtRisk is how many extra wrong answers there can be at most, if everything without a score turns out wrong.
func (b *Book) AtRisk() float64 { return b.High + b.waiting }

// Best is the best single guess at how much worse the new version is: 0.05 is 5 more wrong answers in 100.
func (b *Book) Best() float64 {
	if b.Sent == 0 {
		return 0
	}
	return (b.most + b.least) / 2 / b.Sent
}
