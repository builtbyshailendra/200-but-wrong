package budget

import "math"

// The range around an estimate, for somebody who looks at it after every answer and may stop at any moment.
//
// Take numbers h between -1 and 1, one after the other, where each may depend on everything before it. Let H be the sum
// of what each of them was on average, given the past, and V the sum of their squares. For any step between 0 and 1,
//
//	exp(step·(H - Σh) - cost(step)·V)    with cost(step) = -ln(1-step) - step
//
// is a fair game at best: nobody who starts with 1 can expect to have more than 1 later (Fan, Grama and Liu, 2015).
// So is the average over several steps. A fair game that starts with 1 ever reaches 20 with a chance of at most 1 in 20
// (Ville, 1939). So with 95% certainty, H stays under Σh + reach(V) at every moment, however long it goes on.
// The same is true the other way round.
var steps, costs = func() (s, c [8]float64) {
	for i := range s {
		s[i] = 0.7 * math.Pow(0.65, float64(i))
		c[i] = -math.Log1p(-s[i]) - s[i]
	}
	return
}()

// wealth is the logarithm of what the game has made if H is d above Σh, and how fast that grows with d.
func wealth(d, v float64) (w, slope float64) {
	top := math.Inf(-1)
	for i, s := range steps {
		top = max(top, s*d-costs[i]*v)
	}
	sum := 0.0
	for i, s := range steps {
		e := math.Exp(s*d - costs[i]*v - top)
		sum, slope = sum+e, slope+s*e
	}
	return top + math.Log(sum/float64(len(steps))), slope / sum
}

// reach is how far H can be from Σh.
func reach(v, sure float64) float64 {
	want := -math.Log(1 - sure)
	d := math.Inf(1) // the game gets there at the latest when its best step alone does
	for i, s := range steps {
		d = min(d, (want+math.Log(float64(len(steps)))+costs[i]*v)/s)
	}
	for range 50 { // the wealth is convex, so this comes from above and never goes too far
		w, slope := wealth(d, v)
		next := d - (w-want)/slope
		if !(next < d-1e-9*d) {
			break
		}
		d = next
	}
	return d
}
