// The same rules as in internal/budget, for the page. A test checks that both say the same.

const steps = Array.from({ length: 8 }, (_, i) => 0.7 * 0.65 ** i);
const costs = steps.map((s) => -Math.log1p(-s) - s);

// How far the truth can be from the sum, if the squares add up to v. See internal/budget/bound.go.
export function reach(v, sure = 0.95) {
  const want = -Math.log(1 - sure);
  let d = Math.min(...steps.map((s, i) => (want + Math.log(steps.length) + costs[i] * v) / s));
  for (let round = 0; round < 50; round++) {
    let top = -Infinity, sum = 0, slope = 0;
    for (let i = 0; i < steps.length; i++) top = Math.max(top, steps[i] * d - costs[i] * v);
    for (let i = 0; i < steps.length; i++) {
      const e = Math.exp(steps[i] * d - costs[i] * v - top);
      sum += e;
      slope += steps[i] * e;
    }
    const next = d - ((top + Math.log(sum / steps.length) - want) * sum) / slope;
    if (!(next < d - 1e-9 * d)) break;
    d = next;
  }
  return d;
}

const HURRY = 1, GIVE_UP = -1.28, EARLY = 100, EVERY = 10;

export class Book {
  constructor({ budget = 100, margin = 0.05, sure = 0.95, minShare = 0.2, maxShare = 0.5 } = {}) {
    Object.assign(this, { budget, margin, sure, minShare, maxShare });
    Object.assign(this, { verdict: "", settled: 0, sent: 0, low: 0, high: 0, first: 0, open: [], waiting: 0 });
    Object.assign(this, { least: 0, leastSq: 0, most: 0, mostSq: 0, noise: 0, sum: 0, kinds: new Map(), pace: 0 });
    this.think();
  }

  // Sends one more conversation to one of the versions. The coin is a random number from 0 up to 1.
  next(coin, kind = "") {
    const share = this.share();
    const entry = { share, kind, guess: this.guess(kind), toNew: coin < share };
    this.open.push(entry);
    this.waiting += share;
    return [this.first + this.open.length - 1, entry.toNew];
  }

  score(id, score) { this.settle(id, score, score); }
  lost(id) { this.settle(id, 0, 1); }

  settle(id, low, high) {
    const entry = this.open[id - this.first];
    if (!entry || entry.done || !(low >= 0 && high <= 1)) return;
    Object.assign(entry, { low, high, done: true });
    while (this.open[0]?.done && this.verdict === "") {
      this.write(this.open.shift());
      this.first++;
    }
  }

  guess(kind) {
    const all = (this.sum + 0.5) / (this.settled + 1);
    const [sum, n] = this.kinds.get(kind) ?? [0, 0];
    return (sum + 5 * all) / (n + 5);
  }

  write({ share, guess, kind, toNew, low, high }) {
    const h = (ifNew, ifOld) => (toNew ? guess - ifNew : ((ifOld - guess) * share) / (1 - share));
    const most = h(low, high), least = h(high, low);
    this.most += most;
    this.mostSq += most * most;
    this.least += least;
    this.leastSq += least * least;
    this.settled++;
    this.sent += share;
    this.waiting -= share;
    const up = reach(this.mostSq, this.sure);
    const down = this.leastSq === this.mostSq ? up : reach(this.leastSq, this.sure);
    this.high = Math.min(this.high + share, this.most + up);
    this.low = Math.max(this.low - share, this.least - down);
    const score = (low + high) / 2;
    this.noise += (score - guess) ** 2;
    this.sum += score;
    const [sum, n] = this.kinds.get(kind) ?? [0, 0];
    this.kinds.set(kind, [sum + score, n + 1]);
    if (this.high <= this.margin * this.sent && this.sent > 0) this.verdict = "ship";
    else if (this.low > 0) this.verdict = "worse";
    else if (this.budget - this.high < this.minShare / 2 && this.waiting < 1e-6) this.verdict = "spent";
    else if (this.settled % EVERY === 0) this.think();
  }

  share() {
    if (this.verdict) return this.verdict === "ship" ? 1 : 0;
    const left = this.budget - this.high - this.waiting;
    return left < this.minShare / 2 ? 0 : Math.min(this.pace, left);
  }

  think() {
    const low = this.luck(this.minShare);
    if (low < GIVE_UP && this.settled >= EARLY) this.verdict = "spent";
    else if (low <= HURRY) this.pace = this.minShare;
    else if (this.luck(this.maxShare) >= HURRY) this.pace = this.maxShare;
    else {
      let lo = this.minShare, hi = this.maxShare;
      for (let i = 0; i < 12; i++) {
        const mid = (lo + hi) / 2;
        if (this.luck(mid) >= HURRY) lo = mid;
        else hi = mid;
      }
      this.pace = lo;
    }
  }

  luck(share) {
    const rest = this.budget / this.margin - this.sent;
    if (rest <= 0) return -Infinity;
    const more = (((this.noise + 2.5) / (this.settled + 10)) * rest) / (1 - share);
    return (this.budget - this.most - reach(this.mostSq + more, this.sure)) / Math.sqrt(more);
  }

  // The best single guess at how many extra wrong answers there are so far.
  best() { return (this.most + this.least) / 2; }
}
