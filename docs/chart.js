// The chart of a release, on squared paper. Across: conversations that the new version got. Up: extra wrong answers.

const NS = "http://www.w3.org/2000/svg";
const LEFT = 46, RIGHT = 14, TOP = 12, BOTTOM = 46;

const nice = (range, count) => {
  const raw = range / count, ten = 10 ** Math.floor(Math.log10(raw));
  return [1, 2, 5, 10].find((m) => m * ten >= raw) * ten;
};
const number = (x) => (x < 0 ? "−" : "") + Math.abs(x).toLocaleString("en-US", { maximumFractionDigits: 0 });

export const extra = (x) => `${number(Math.abs(x))} ${x < -0.5 ? "fewer" : "extra"}`;

// range puts the two ends of the band in words.
export const range = (low, high) =>
  low > -0.5 ? `from ${number(low)} to ${number(high)}` : high < 0.5 ? `from ${number(-high)} to ${number(-low)} fewer` : `from ${extra(low)} to ${extra(high)}`;

export class Chart {
  constructor(host, { budget, margin }) {
    this.budget = budget;
    this.margin = margin;
    this.svg = document.createElementNS(NS, "svg");
    this.svg.setAttribute("role", "img");
    host.querySelector("svg")?.remove();
    host.prepend(this.svg);
    this.host = host;
    new ResizeObserver(() => this.last && this.svg.isConnected && this.draw(...this.last)).observe(host);
  }

  // The path is a list of { sent, low, best, high }. If somebody knows it, the truth is a list of [sent, extra]. For many
  // releases at once, there is no path, and the dots are a list of { sent, extra, ship }.
  draw(path, truth, dots) {
    this.last = [path, truth, dots];
    const W = Math.max(280, Math.round(this.host.clientWidth)), H = W < 560 ? 330 : 470;
    this.svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
    const now = path.at(-1), most = Math.max(now.sent, ...(dots ?? []).map((d) => d.sent));
    const top = this.budget * 1.12, bottom = -this.budget * 0.52, right = Math.max(60, most * (dots ? 1.05 : 1.14));
    const x = (v) => LEFT + (v / right) * (W - LEFT - RIGHT);
    const y = (v) => TOP + ((top - Math.max(bottom, Math.min(top, v))) / (top - bottom)) * (H - TOP - BOTTOM);
    const out = [], floor = y(bottom), end = x(right);
    const line = (x1, y1, x2, y2, style) => out.push(`<line x1="${x1.toFixed(1)}" y1="${y1.toFixed(1)}" x2="${x2.toFixed(1)}" y2="${y2.toFixed(1)}" style="${style}"/>`);

    // Where the whole range has to be to ship: under the line of the margin.
    const leaves = Math.min(right, top / this.margin);
    if (!dots) out.push(`<path d="M${x(0)} ${y(0)}L${x(leaves)} ${y(leaves * this.margin)}${leaves < right ? `L${end} ${y(top)}` : ""}L${end} ${floor}L${x(0)} ${floor}Z" style="fill:var(--ship)"/>`);

    const dx = nice(right, W / 130), dy = nice(top - bottom, 7);
    for (let i = 0; i * dx / 5 <= right; i++) line(x((i * dx) / 5), y(top), x((i * dx) / 5), floor, `stroke:var(${i % 5 ? "--grid" : "--lines"})`);
    for (let i = Math.ceil((bottom * 5) / dy); (i * dy) / 5 <= top; i++) line(LEFT, y((i * dy) / 5), end, y((i * dy) / 5), `stroke:var(${i % 5 ? "--grid" : "--lines"})`);
    for (let v = 0; v <= right; v += dx) if (x(v) < end - 12) out.push(`<text x="${x(v)}" y="${floor + 18}" text-anchor="middle">${number(v)}</text>`);
    for (let v = Math.ceil(bottom / dy) * dy; v <= top; v += dy) out.push(`<text x="${LEFT - 8}" y="${y(v) + 5}" text-anchor="end">${number(v)}</text>`);
    out.push(`<text x="${end}" y="${H - 6}" text-anchor="end">conversations with the new version</text>`);

    line(LEFT, y(0), end, y(0), "stroke:var(--ink);stroke-width:1.5");
    line(LEFT, y(this.budget), end, y(this.budget), "stroke:var(--red);stroke-width:2.5");
    if (!dots) line(x(0), y(0), x(leaves), y(leaves * this.margin), "stroke:var(--good);stroke-width:2");

    const along = (key) => path.map((p) => `${x(p.sent).toFixed(1)} ${y(p[key]).toFixed(1)}`);
    out.push(`<path d="M${along("high").join("L")}L${along("low").reverse().join("L")}Z" style="fill:var(--band)"/>`);
    out.push(`<path d="M${along("high").join("L")}M${along("low").join("L")}" style="fill:none;stroke:var(--ink);stroke-width:1.5"/>`);
    out.push(`<path d="M${along("best").join("L")}" style="fill:none;stroke:var(--ink);stroke-width:3;stroke-linejoin:round"/>`);
    for (const d of dots ?? []) out.push(`<circle cx="${x(d.sent).toFixed(1)}" cy="${y(d.extra).toFixed(1)}" r="4.5" style="${d.ship ? "fill:var(--good);stroke:var(--sheet)" : "fill:none;stroke:var(--red);stroke-width:2"}"/>`);
    if (truth) out.push(`<path d="M${truth.map(([s, e]) => `${x(s).toFixed(1)} ${y(e).toFixed(1)}`).join("L")}" style="fill:none;stroke:var(--red);stroke-width:2.5;stroke-dasharray:2 5;stroke-linecap:round"/>`);

    out.push(`<text class="label" x="${end - 8}" y="${y(this.budget) - 9}" text-anchor="end">The budget: ${number(this.budget)} extra wrong answers</text>`);
    this.svg.innerHTML = out.join("");
    this.svg.setAttribute("aria-label", dots ? `${dots.length} releases. None of them caused more than ${Math.max(0, ...dots.map((d) => d.extra))} extra wrong answers. The budget is ${this.budget}.`
      : `After ${number(now.sent)} conversations with the new version, it has caused ${range(now.low, now.high)} wrong answers. The budget is ${this.budget}.`);
  }
}

// thin keeps a path short enough to draw.
export function thin(path) {
  if (path.length <= 900) return path;
  const step = Math.ceil(path.length / 450);
  return path.filter((_, i) => i % step === 0 || i === path.length - 1);
}
