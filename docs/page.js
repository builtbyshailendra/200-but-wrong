import { Book } from "./book.js";
import { Chart, extra, range, thin } from "./chart.js";
import { RELEASES } from "./releases.js";
import { STUDY } from "./study.js";

const $ = (id) => document.getElementById(id);
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
const count = (n) => Math.round(n).toLocaleString("en-US");

// The real answers: for each model a row of 1 (right) and 0 (wrong), one for each question.
const models = new Map();
const kinds = [];
const ready = fetch("answers.txt").then((r) => r.text()).then((text) => {
  for (const line of text.trim().split("\n")) {
    const [name, ...rest] = line.split(" ");
    if (name === "kinds") for (const field of rest) kinds.push(...Array(+field.split(":")[1]).fill(field.split(":")[0]));
    else if (name !== "#") models.set(name, rest[0]);
  }
});
const right = (row) => [...row].filter((c) => c === "1").length / row.length;

// One release, question by question.
class Release {
  constructor({ old, new: next }, rules) {
    this.old = models.get(old);
    this.new = models.get(next);
    this.book = new Book(rules);
    this.path = [{ sent: 0, low: 0, best: 0, high: 0 }];
    this.truth = [[0, 0]];
    this.extra = 0;
    this.arms = [[0, 0], [0, 0]];
  }
  ask() {
    const q = Math.floor(Math.random() * this.old.length), b = this.book;
    const [id, toNew] = b.next(Math.random(), kinds[q]);
    const score = +(toNew ? this.new : this.old)[q];
    if (toNew) this.extra += this.old[q] - this.new[q];
    this.arms[+toNew][0]++;
    this.arms[+toNew][1] += score;
    b.score(id, score);
  }
  note() {
    const b = this.book;
    this.path.push({ sent: b.sent, low: b.low, best: b.best(), high: b.high });
    this.truth.push([b.sent, this.extra]);
  }
}

let chosen = RELEASES[0], running = 0;
const versions = () => (chosen.own ? { old: $("old").value, new: $("new").value } : chosen);
const rules = () => ({ budget: +$("budget").value, margin: +$("margin").value });

function show(release, done) {
  const b = release.book, [[n0, r0], [n1, r1]] = release.arms, rate = (r, n) => (n ? `${Math.round((100 * r) / n)}%` : "–");
  $("codes").textContent = `${count(n0 + n1)} × 200 OK`;
  $("right").innerHTML = `${rate(r0, n0)} → ${rate(r1, n1)} <small>old version → new version</small>`;
  $("cost").innerHTML = b.settled ? `${extra(b.best())} <small>wrong answers. It could be ${range(b.low, b.high)}</small>` : "nothing yet";
  $("share").innerHTML = `${Math.round(100 * b.share())}% <small>of the conversations</small>`;
  chart.draw(thin(release.path), done && thin(release.truth));
}

const REASON = {
  ship: (b) => `it's clear that the new version makes less than ${Math.round(100 * b.margin)} more mistakes in 100 than the old one`,
  worse: () => "it's clear that the new version is worse",
  spent: () => "the rest of the budget won't be enough to prove that the new version is fine",
};

function finish(release) {
  const b = release.book, ship = b.verdict === "ship";
  show(release, true);
  const stamp = Object.assign(document.createElement("div"), { className: `stamp ${ship ? "ship" : "back"}`, textContent: ship ? "SHIP IT" : "GO BACK" });
  document.querySelector(".sheet").append(stamp);
  const truth = 100 * (right(release.new) - right(release.old)), n = Math.abs(truth).toFixed(1);
  $("verdict").innerHTML = `After ${count(b.settled)} conversations, ${REASON[b.verdict](b)}. It really caused ${extra(release.extra)} wrong answers: that is the dotted line. ` +
    `On all ${count(kinds.length)} questions of the test, it is ${n === "0.0" ? "as good as the old one" : `${n} in 100 ${truth > 0 ? "better" : "worse"}`}.`;
}

let chart;
function clear() {
  running++;
  document.querySelector(".stamp")?.remove();
  $("verdict").textContent = "";
  chart = new Chart(document.querySelector(".sheet"), rules());
  $("go").disabled = $("many").disabled = false;
  keys(false);
}

function keys(dots) {
  const [band, dot] = document.querySelectorAll(".chart figcaption");
  band.hidden = dots;
  dot.hidden = !dots;
}

async function play() {
  await ready;
  clear();
  const me = running, release = new Release(versions(), rules()), b = release.book;
  $("go").textContent = "Release it again";
  if (still) {
    while (!b.verdict) { release.ask(); release.note(); }
    return finish(release);
  }
  // Slowly at first, and then faster and faster.
  let start, due = 0;
  requestAnimationFrame(function frame(now) {
    if (me !== running) return;
    start ??= now;
    const t = (now - start) / 1000;
    due = 13 * (Math.exp(0.62 * t) - 1) + 14 * t;
    for (let until = performance.now() + 12; b.settled < due && !b.verdict && performance.now() < until; ) { release.ask(); release.note(); }
    if (b.verdict) return finish(release);
    show(release);
    requestAnimationFrame(frame);
  });
}

async function many() {
  await ready;
  clear();
  keys(true);
  const me = running, v = versions(), r = rules(), dots = [], sizes = [], empty = new Release(v, r);
  const all = (list) => list.reduce((a, b) => a + b, 0), percent = (x) => `${Math.round(100 * x)}%`;
  $("right").innerHTML = `${percent(right(empty.old))} → ${percent(right(empty.new))} <small>old version → new version, on all questions</small>`;
  $("go").disabled = $("many").disabled = true;
  while (dots.length < 200) {
    for (const until = performance.now() + 30; performance.now() < until && dots.length < 200; ) {
      const release = new Release(v, r);
      while (!release.book.verdict) release.ask();
      dots.push({ sent: release.book.sent, extra: release.extra, ship: release.book.verdict === "ship" });
      sizes.push(release.book.settled);
    }
    const ships = dots.filter((d) => d.ship).length, costs = dots.map((d) => d.extra);
    const middle = sizes.toSorted((a, b) => a - b)[sizes.length >> 1];
    chart.draw(empty.path, null, dots);
    const mean = all(costs) / dots.length;
    $("codes").textContent = `${count(all(sizes))} × 200 OK`;
    $("cost").innerHTML = `${extra(mean)} <small>wrong answers per release</small>`;
    $("share").innerHTML = `${percent(all(dots.map((d) => d.sent)) / all(sizes))} <small>of the conversations</small>`;
    $("verdict").innerHTML = `Of ${dots.length} releases with different coins and questions, <b>${ships} were shipped</b> and <b>${dots.length - ships} went back</b>. ` +
      `The most expensive one caused ${Math.max(0, ...costs)} extra wrong answers. The one in the middle took ${count(middle)} conversations.`;
    await new Promise(requestAnimationFrame);
    if (me !== running) return;
  }
  $("go").disabled = $("many").disabled = false;
}

// The choices, and what went wrong in each of them.
const box = document.querySelector(".versions");
for (const [i, r] of [...RELEASES, { own: true, title: "Your choice", text: "Any two of 109 models" }].entries()) {
  const label = document.createElement("label");
  label.innerHTML = `<input type="radio" name="release" ${i ? "" : "checked"}><b>${r.title}</b>${r.text}`;
  label.firstChild.addEventListener("change", () => choose(r));
  box.append(label);
}

function choose(r) {
  chosen = r;
  document.querySelector(".own").hidden = !r.own;
  $("mistakes").innerHTML = r.own ? "" : `<h3 class="only">Two answers that only the new version got wrong</h3><ul class="mistakes">` + r.examples.map((e) => `<li><h3>“${e.q}”</h3><pre><span>old</span> ${e.old}\n<span>new</span> ${e.new}</pre><p class="why">${e.why}</p></li>`).join("") + "</ul>";
  $("go").textContent = "Release it";
  reset();
}

async function reset() {
  clear();
  await ready;
  if ($("old").options.length === 0) {
    const names = [...models].map(([name, row]) => [name, right(row)]).sort((a, b) => b[1] - a[1]);
    for (const id of ["old", "new"]) $(id).replaceChildren(...names.map(([name, r]) => new Option(`${name} (${(100 * r).toFixed(1)}%)`, name)));
    $("old").value = "gpt-4.1-2025-04-14-FC";
    $("new").value = "gemini-3-pro-preview";
  }
  show(new Release(versions(), rules()));
}

for (const id of ["budget", "margin", "old", "new"]) $(id).addEventListener("change", () => { $("go").textContent = "Release it"; reset(); });
$("go").addEventListener("click", play);
$("many").addEventListener("click", many);
choose(RELEASES[0]);

// The study
const part = (n, of) => `<b>${((100 * n) / of).toFixed(1)}%</b><i style="width:${(100 * n) / of / 0.16}%"></i>`;
const NAMES = {
  2: "Steps of 5%, 25% and 50%, with 500 conversations each. Stop if the new version is 5 in 100 worse in a step",
  3: "The same steps, with 1,000 conversations each",
  4: "Half and half, with a t-test after every answer. Stop as soon as p is below 5%",
  5: "Half and half, with one t-test at the end, planned with 90% power",
  1: "This program, with a budget of 100",
};
const rows = [2, 3, 4, 5, 1].map((i) => [NAMES[i], STUDY[i]]).map(([name, s]) => `<tr><th scope="row">${name}</th><td>${part(s.Good.releases - s.Good.shipped, s.Good.releases)}</td><td>${part(s.Bad.shipped, s.Bad.releases)}</td>
  <td><b>${Math.round(s.Bad.extra)}</b><small>${s.Bad.most} in the worst case</small><i style="width:${s.Bad.extra / 1.3}%"></i></td><td><b>${count(s.Good.conversations)}</b><small>${count(s.Bad.conversations)} until a bad one goes back</small></td></tr>`);
document.querySelector("#study tbody").innerHTML = rows.join("");
