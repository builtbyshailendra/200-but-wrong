package study

import (
	"math"
	"testing"

	"github.com/builtbyshailendra/200-but-wrong/answers"
	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

func TestTheTableIsWhole(t *testing.T) {
	models, kinds := answers.All()
	if len(models) != 109 || len(kinds) != 4441 {
		t.Fatalf("%d models and %d questions", len(models), len(kinds))
	}
	for _, m := range models {
		if len(m.Right) != len(kinds) || !(m.Share > 0 && m.Share < 1) {
			t.Errorf("%s has %d answers, and %v of them are right", m.Name, len(m.Right), m.Share)
		}
	}
	// One number that everybody can look up: on the leaderboard, Claude Opus 4.5 got 191 of the 200 questions called "multiple" right.
	for _, m := range models {
		if m.Name == "claude-opus-4-5-20251101-FC" {
			right := 0
			for i, kind := range kinds {
				if kind == "multiple" && m.Right[i] == '1' {
					right++
				}
			}
			if right != 191 {
				t.Errorf("it has %d", right)
			}
		}
	}
}

func TestTheBudgetKeepsItsPromises(t *testing.T) {
	r := budget.Rules{Budget: 100, Margin: 0.05}
	for _, x := range Run([]Method{Budget("without kinds", r, false), Budget("with kinds", r, true)}, 0.05, 100, 1, 7, 99) {
		good, bad := float64(x.Good.Shipped)/float64(x.Good.Releases), float64(x.Bad.Shipped)/float64(x.Bad.Releases)
		over := float64(x.Good.Over+x.Close.Over+x.Bad.Over) / float64(x.Good.Releases+x.Close.Releases+x.Bad.Releases)
		t.Logf("%s: %.1f%% of the good ones and %.1f%% of the bad ones were shipped, %.1f%% cost more than the budget", x.Method, 100*good, 100*bad, 100*over)
		if good < 0.95 || bad > 0.05 || over > 0.05 {
			t.Error("that isn't what the package says")
		}
	}
}

func TestGuessKnowsTheEasyCases(t *testing.T) {
	r := budget.Rules{}
	if g := Guess(r, 0.9, 0.95, 200); g.Shipped < 198 || g.Extra > 0 {
		t.Errorf("a better version: %+v", g)
	}
	if g := Guess(r, 0.9, 0.5, 200); g.Shipped > 0 || g.Extra < 1 || math.IsNaN(g.Extra) {
		t.Errorf("a terrible version: %+v", g)
	}
}
