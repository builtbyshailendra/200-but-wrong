// The page of a running release. It asks the server every two seconds.
import { Chart, extra, range, thin } from "./chart.js";

const $ = (id) => document.getElementById(id);
const count = (n) => Math.round(n).toLocaleString("en-US");
const average = (v) => (v.scored ? (100 * v.scores / v.scored).toFixed(1) + "%" : "–");
let chart, before = "";

function show(r) {
  chart ??= new Chart(document.querySelector(".sheet"), { budget: r.rules.budget, margin: r.rules.margin });
  chart.draw(thin(r.path));
  $("verdict").textContent = r.text;
  $("talks").innerHTML = `${count(r.old.conversations + r.new.conversations)} <small>${count(r.new.conversations)} with the new version, ${count(r.waiting)} without a score so far</small>`;
  $("right").innerHTML = `${average(r.old)} → ${average(r.new)} <small>old version → new version</small>`;
  $("cost").innerHTML = r.settled ? `${extra(r.best)} <small>wrong answers. It could be ${range(r.low, r.high)}</small>` : "nothing yet";
  $("share").innerHTML = `${Math.round(100 * r.share)}% <small>of the conversations</small>`;
  $("wrong").replaceChildren(...r.wrong.toReversed().slice(0, 20).map((w) => {
    const row = document.createElement("tr");
    for (const text of [new Date(w.at).toLocaleTimeString(), w.new ? "new" : "old", w.kind ?? "", w.why]) row.insertCell().textContent = text;
    return row;
  }));
  if (r.verdict && r.verdict !== before) {
    const ship = r.verdict === "ship", stamp = document.createElement("div");
    stamp.className = `stamp ${ship ? "ship" : "back"}`;
    stamp.textContent = ship ? "SHIP IT" : "GO BACK";
    document.querySelector(".sheet").append(stamp);
    document.title = $("title").textContent = ship ? "Ship it" : "Go back";
  } else if (!r.verdict) document.title = `${count(r.settled)} conversations`;
  before = r.verdict;
}

for (;;) {
  try {
    const res = await fetch("release");
    show(await res.json());
  } catch {
    $("verdict").textContent = "The server doesn't answer. Trying again…";
  }
  await new Promise((done) => setTimeout(done, before ? 15000 : 2000));
}
