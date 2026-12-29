package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/builtbyshailendra/200-but-wrong/internal/budget"
)

// The rules exist three times: in the server, in JavaScript for the page, and in Python for people who don't trust the
// server. Here all three go through the same releases, with late and lost scores.
func TestThreeProgramsAgree(t *testing.T) {
	type act struct {
		Coin  float64 `json:"coin"`
		Kind  string  `json:"kind"`
		ID    int     `json:"id"`
		Score float64 `json:"score"`
		Do    string  `json:"do"`
	}
	type run struct {
		Rules budget.Rules `json:"rules"`
		Acts  []act        `json:"acts"`
	}
	type end struct {
		Verdict        string
		Settled        int
		Low, High, Sum float64
	}
	var runs []run
	var want []end
	var logs []string
	dir := t.TempDir()
	rng := rand.New(rand.NewPCG(20, 26))
	for i := range 40 {
		r := budget.Rules{Budget: 20 + 100*rng.Float64(), Margin: 0.03 + 0.1*rng.Float64()}.Usual()
		b, x := budget.New(r), run{Rules: r}
		var log bytes.Buffer
		out := json.NewEncoder(&log)
		out.Encode(map[string]any{"rules": r})
		old, worse, sum := 0.6+0.4*rng.Float64(), 0.4*rng.Float64()-0.1, 0.0
		toNew, open := map[int]bool{}, []int{}
		for n := 0; b.Verdict == "" && n < 4000; n++ {
			if len(open) < 1+i%12 || rng.IntN(2) == 0 && len(open) < 40 {
				coin, kind, share := rng.Float64(), []string{"", "a", "b"}[rng.IntN(3)], b.Share()
				id, new := b.Next(coin, kind)
				sum += share
				toNew[id], open = new, append(open, id)
				x.Acts = append(x.Acts, act{Do: "next", Coin: coin, Kind: kind})
				out.Encode(map[string]any{"n": id, "coin": coin, "share": share, "new": new, "kind": kind})
				continue
			}
			k := rng.IntN(len(open))
			id := open[k]
			open = append(open[:k], open[k+1:]...)
			right := old
			if toNew[id] {
				right -= worse
			}
			switch score := math.Round(right + rng.Float64() - 0.5); {
			case rng.IntN(50) == 0:
				b.Lost(id)
				x.Acts = append(x.Acts, act{Do: "lost", ID: id})
				out.Encode(map[string]any{"n": id, "score": -1, "lost": true})
			default:
				score = min(1, max(0, score*(1-0.3*rng.Float64())))
				b.Score(id, score)
				x.Acts = append(x.Acts, act{Do: "score", ID: id, Score: score})
				out.Encode(map[string]any{"n": id, "score": score})
			}
		}
		if b.Verdict != "" {
			out.Encode(map[string]any{"verdict": b.Verdict, "settled": b.Settled})
		}
		runs, want = append(runs, x), append(want, end{b.Verdict, b.Settled, b.Low, b.High, sum})
		logs = append(logs, filepath.Join(dir, fmt.Sprint(i)))
		os.WriteFile(logs[i], log.Bytes(), 0o600)
	}
	ends := map[string]int{}
	for _, w := range want {
		ends[w.Verdict]++
	}
	t.Logf("the verdicts: %v", ends)

	t.Run("JavaScript", func(t *testing.T) {
		in, _ := json.Marshal(runs)
		cmd := exec.Command(program(t, "node"), "--input-type=module", "-e", `
			import { Book } from "./docs/book.js";
			let text = ""; for await (const part of process.stdin) text += part;
			console.log(JSON.stringify(JSON.parse(text).map(({ rules: r, acts }) => {
				const b = new Book({ budget: r.budget, margin: r.margin, sure: r.sure, minShare: r.min_share, maxShare: r.max_share });
				let sum = 0;
				for (const a of acts) {
					if (a.do === "next") { sum += b.share(); b.next(a.coin, a.kind); } else if (a.do === "lost") b.lost(a.id); else b.score(a.id, a.score);
				}
				return { Verdict: b.verdict, Settled: b.settled, Low: b.low, High: b.high, Sum: sum };
			})))`)
		cmd.Stdin, cmd.Stderr = bytes.NewReader(in), os.Stderr
		out, err := cmd.Output()
		var got []end
		if err != nil || json.Unmarshal(out, &got) != nil || len(got) != len(want) {
			t.Fatal(err, string(out))
		}
		for i, g := range got {
			if w := want[i]; g.Verdict != w.Verdict || g.Settled != w.Settled || math.Abs(g.Low-w.Low)+math.Abs(g.High-w.High)+math.Abs(g.Sum-w.Sum) > 1e-6 {
				t.Errorf("release %d: JavaScript says %+v, Go says %+v", i, g, w)
			}
		}
	})
	t.Run("Python", func(t *testing.T) {
		python := program(t, "python3")
		if exec.Command(python, "-c", "import scipy").Run() != nil {
			t.Skip("SciPy isn't here")
		}
		out, err := exec.Command(python, append([]string{"check.py"}, logs...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s", out)
		}
		said := strings.Split(string(out), "\n")
		for i, w := range want {
			if start := fmt.Sprintf("%d conversations: from %.6f to %.6f ", w.Settled, w.Low, w.High); i >= len(said) || !strings.HasPrefix(said[i], start) {
				t.Errorf("release %d: Go says %s%s, and Python disagrees\n%s", i, start, w.Verdict, out)
			}
		}
	})
}

func program(t *testing.T, name string) string {
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s isn't here", name)
	}
	return path
}
