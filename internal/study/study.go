// Package study releases real models with real mistakes, thousands of times, and counts what each way of releasing gets wrong.
package study

import (
	"math"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/builtbyshailendra/200-but-wrong/answers"
	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

// Traffic is a stream of questions that two models could answer. Each question is drawn at random from the real ones.
type Traffic struct {
	Old, New answers.Model
	Kinds    []string
	Rand     *rand.Rand

	Sent  int // conversations so far
	Extra int // questions that the new model got and answered worse than the old one would have, minus those it answered better
	arms  [2]arm
}

type arm struct{ n, right float64 }

func (a arm) rate() float64 { return a.right / a.n }

// slip is the variance of the rate.
func (a arm) slip() float64 { p := (a.right + 1) / (a.n + 2); return p * (1 - p) / a.n }

func (t *Traffic) question() int { t.Sent++; return t.Rand.IntN(len(t.Old.Right)) }

func (t *Traffic) ask(question int, toNew bool) float64 {
	old, new := t.Old.Right[question]-'0', t.New.Right[question]-'0'
	score, a := old, &t.arms[0]
	if toNew {
		score, a = new, &t.arms[1]
		t.Extra += int(old) - int(new)
	}
	a.n++
	a.right += float64(score)
	return float64(score)
}

func (t *Traffic) toss(share float64) { t.ask(t.question(), t.Rand.Float64() < share) }

// Method is a way to release a new version. It says whether to ship it.
type Method struct {
	Name string
	Run  func(t *Traffic) (ship bool)
}

// Budget is the method of this repository.
func Budget(name string, r budget.Rules, kinds bool) Method {
	return Method{name, func(t *Traffic) bool {
		b := budget.New(r)
		Release(b, t, kinds)
		return b.Verdict == budget.Ship
	}}
}

// Release sends traffic until there is a verdict. If it may use kinds, the book gets to know what each question is about.
func Release(b *budget.Book, t *Traffic, kinds bool) {
	for b.Verdict == "" {
		q, kind := t.question(), ""
		if kinds {
			kind = t.Kinds[q]
		}
		id, toNew := b.Next(t.Rand.Float64(), kind)
		b.Score(id, t.ask(q, toNew))
	}
}

// Others are the usual ways. All of them look at the same scores, and none of them minds a new version that is less than
// the margin worse.
func Others(margin float64) []Method {
	return []Method{
		{"Steps: 5%, 25% and 50% for 500 conversations each. Stop if the rate is too low in a step", steps(500, margin)},
		{"Steps of 1,000 conversations", steps(1000, margin)},
		{"Half and half, with a t-test after every answer. Stop as soon as p < 5%", live(margin)},
		{"Half and half, with a t-test at the end. Planned for 90% power", planned(margin)},
	}
}

func steps(each int, margin float64) func(*Traffic) bool {
	return func(t *Traffic) bool {
		for _, share := range []float64{0.05, 0.25, 0.5} {
			t.arms = [2]arm{}
			for range each {
				t.toss(share)
			}
			if t.arms[1].n > 0 && t.arms[1].rate() < t.arms[0].rate()-margin {
				return false
			}
		}
		return true
	}
}

const p5 = 1.645 // one side of a normal distribution, 5%

func live(margin float64) func(*Traffic) bool {
	return func(t *Traffic) bool {
		for t.Sent < 100 {
			t.toss(0.5)
		}
		for t.Sent < 20000 {
			t.toss(0.5)
			better, off := t.arms[1].rate()-t.arms[0].rate(), math.Sqrt(t.arms[0].slip()+t.arms[1].slip())
			if better+margin > p5*off {
				return true
			}
			if better < -p5*off {
				return false
			}
		}
		return false
	}
}

func planned(margin float64) func(*Traffic) bool {
	return func(t *Traffic) bool {
		const power90 = 1.282
		p := t.Old.Share // known from the time before
		for range int(math.Ceil(4 * p * (1 - p) * math.Pow((p5+power90)/margin, 2))) {
			t.toss(0.5)
		}
		better, off := t.arms[1].rate()-t.arms[0].rate(), math.Sqrt(t.arms[0].slip()+t.arms[1].slip())
		return better+margin > p5*off
	}
}

// Group is what happened to one kind of new version.
type Group struct {
	Releases      int     `json:"releases"`
	Shipped       int     `json:"shipped"`
	Conversations int     `json:"conversations"` // half of the releases needed fewer
	Extra         float64 `json:"extra"`         // extra wrong answers until the decision, on average
	Most          int     `json:"most"`          // and in the worst case
	Over          int     `json:"over"`          // releases that cost more than the budget

	sent []int
}

// Result says how one method did.
type Result struct {
	Method string `json:"method"`
	// New versions that are at least as good as the old one, those that are worse by less than the margin, and the others.
	Good, Close, Bad Group
}

// Run tries every method on every pair of models that get at least 60% right. Pairs says to use only every n-th pair.
func Run(methods []Method, margin, limit float64, repeat, pairs int, seed uint64) []Result {
	all, kinds := answers.All()
	models := slices.DeleteFunc(all, func(m answers.Model) bool { return m.Share < 0.6 })
	out := make([]Result, len(methods))
	var wg sync.WaitGroup
	for i, m := range methods {
		out[i].Method = m.Name
		wg.Go(func() {
			for j := range len(models) * len(models) {
				old, new := models[j/len(models)], models[j%len(models)]
				if old == new || j%pairs != 0 {
					continue
				}
				for k := range repeat {
					t := &Traffic{Old: old, New: new, Kinds: kinds, Rand: rand.New(rand.NewPCG(seed+uint64(k), uint64(j)))}
					shipped := m.Run(t)
					g := &out[i].Good
					if d := new.Share - old.Share; d < -margin {
						g = &out[i].Bad
					} else if d < 0 {
						g = &out[i].Close
					}
					g.Releases++
					if shipped {
						g.Shipped++
					}
					if float64(t.Extra) > limit {
						g.Over++
					}
					g.Extra += float64(t.Extra)
					g.Most = max(g.Most, t.Extra)
					g.sent = append(g.sent, t.Sent)
				}
			}
			for _, g := range []*Group{&out[i].Good, &out[i].Close, &out[i].Bad} {
				if g.Releases > 0 {
					slices.Sort(g.sent)
					g.Extra /= float64(g.Releases)
					g.Conversations = g.sent[len(g.sent)/2]
				}
			}
		})
	}
	wg.Wait()
	return out
}

// Guess plays releases of a version that is right this often, with conversations that are all alike.
func Guess(r budget.Rules, old, new float64, releases int) Group {
	rng := rand.New(rand.NewPCG(1, 2))
	g := Group{Releases: releases}
	for range releases {
		b, sent, cost := budget.New(r), 0, 0.0
		for ; b.Verdict == ""; sent++ {
			id, toNew := b.Next(rng.Float64(), "")
			right := old
			if toNew {
				right = new
				cost += old - new
			}
			score := 0.0
			if rng.Float64() < right {
				score = 1
			}
			b.Score(id, score)
		}
		if b.Verdict == budget.Ship {
			g.Shipped++
		}
		g.Extra += cost / float64(releases)
		g.Most = max(g.Most, int(math.Ceil(cost)))
		g.sent = append(g.sent, sent)
	}
	slices.Sort(g.sent)
	g.Conversations = g.sent[len(g.sent)/2]
	return g
}
