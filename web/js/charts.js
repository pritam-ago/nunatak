// Hand-made inline SVG charts. No libraries. Colours come from CSS tokens.
const NS = "http://www.w3.org/2000/svg";
const css = (name) => `var(${name})`;

function s(tag, attrs = {}, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) if (v !== undefined && v !== null) el.setAttribute(k, v);
  for (const k of kids.flat()) if (k !== null && k !== undefined) el.append(k.nodeType ? k : document.createTextNode(String(k)));
  return el;
}
const text = (x, y, str, attrs = {}) => s("text", { x, y, ...attrs }, str);

function niceMax(v) {
  if (v <= 0) return 1;
  const p = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
  return 10 * p;
}

function frame(W, H) {
  return s("svg", { viewBox: `0 0 ${W} ${H}`, role: "img" });
}

// barsH: horizontal bars with labels and values.
export function barsH(items, { color = "--glacier", fmt = (v) => v, width = 640 } = {}) {
  const row = 30, labelW = 250, H = items.length * row + 24;
  const svg = frame(width, H);
  const max = niceMax(Math.max(1, ...items.map((i) => i.value)));
  const x0 = labelW, x1 = width - 60;
  items.forEach((it, i) => {
    const y = 8 + i * row;
    const w = ((x1 - x0) * it.value) / max;
    svg.append(
      text(x0 - 10, y + 15, it.label.length > 34 ? it.label.slice(0, 33) + "…" : it.label, { "text-anchor": "end", style: "fill:var(--ice)" }),
      s("rect", { x: x0, y: y + 3, width: Math.max(1, w), height: 16, rx: 2, fill: css(color) }),
      text(x0 + w + 8, y + 15, fmt(it.value), { style: "fill:var(--ice)" }));
  });
  svg.append(s("line", { class: "axis", x1: x0, x2: x0, y1: 4, y2: H - 18 }));
  svg.setAttribute("aria-label", items.map((i) => `${i.label}: ${fmt(i.value)}`).join("; "));
  return svg;
}

// histogram: stacked bins. bins: [{label, values:[...]}]; series: [{name, color}].
// vlines: [{at, label, color}] where at is a fractional bin position.
export function histogram(bins, series, { xLabel = "", yLabel = "", vlines = [], width = 640, height = 260, tickEvery = 1 } = {}) {
  const m = { l: 48, r: 16, t: 24, b: 44 };
  const svg = frame(width, height);
  const iw = width - m.l - m.r, ih = height - m.t - m.b;
  const totals = bins.map((b) => b.values.reduce((a, c) => a + c, 0));
  // Counts are integers: use whole-number gridlines (no repeated labels).
  const top = Math.max(1, ...totals);
  const ticks = Math.min(4, top);
  const max = top <= 4 ? top : Math.ceil(niceMax(top) / ticks) * ticks;
  const bw = iw / bins.length;
  for (let g = 0; g <= ticks; g++) {
    const y = m.t + ih - (ih * g) / ticks;
    svg.append(s("line", { class: "grid", x1: m.l, x2: m.l + iw, y1: y, y2: y }),
      text(m.l - 8, y + 4, Math.round((max * g) / ticks), { "text-anchor": "end" }));
  }
  bins.forEach((b, i) => {
    let acc = 0;
    b.values.forEach((v, j) => {
      if (!v) return;
      const hgt = (ih * v) / max;
      svg.append(s("rect", { x: m.l + i * bw + 1, y: m.t + ih - ((acc + v) * ih) / max, width: Math.max(1, bw - 2), height: hgt, fill: css(series[j].color) },
        s("title", {}, `${b.label}: ${v} ${series[j].name}`)));
      acc += v;
    });
    if (i % tickEvery === 0) svg.append(text(m.l + i * bw, m.t + ih + 16, b.label, { "text-anchor": "middle" }));
  });
  for (const v of vlines) {
    const x = m.l + v.at * bw;
    svg.append(s("line", { x1: x, x2: x, y1: m.t - 6, y2: m.t + ih, stroke: css(v.color || "--ice"), "stroke-width": 1.5, "stroke-dasharray": v.dash ? "4 3" : null }),
      text(x + 4, m.t - 10, v.label, { style: `fill:var(${v.color || "--ice"})` }));
  }
  svg.append(s("line", { class: "axis", x1: m.l, x2: m.l + iw, y1: m.t + ih, y2: m.t + ih }),
    text(m.l + iw / 2, height - 6, xLabel, { "text-anchor": "middle" }),
    text(12, m.t + ih / 2, yLabel, { "text-anchor": "middle", transform: `rotate(-90 12 ${m.t + ih / 2})` }));
  return svg;
}

// lines: series [{name, color, values:[number|null], dash}] over a shared x.
export function lines(series, { xLabel = "", yLabel = "", fmt = (v) => v, width = 640, height = 260 } = {}) {
  const m = { l: 56, r: 16, t: 16, b: 44 };
  const svg = frame(width, height);
  const iw = width - m.l - m.r, ih = height - m.t - m.b;
  const n = Math.max(...series.map((x) => x.values.length), 1);
  const max = niceMax(Math.max(1, ...series.flatMap((x) => x.values.filter((v) => v != null))));
  const X = (i) => m.l + (n === 1 ? iw / 2 : (iw * i) / (n - 1));
  const Y = (v) => m.t + ih - (ih * v) / max;
  for (let g = 0; g <= 4; g++) {
    const y = m.t + ih - (ih * g) / 4;
    svg.append(s("line", { class: "grid", x1: m.l, x2: m.l + iw, y1: y, y2: y }),
      text(m.l - 8, y + 4, fmt((max * g) / 4), { "text-anchor": "end" }));
  }
  for (const se of series) {
    let d = "";
    se.values.forEach((v, i) => { if (v != null) d += (d ? "L" : "M") + X(i).toFixed(1) + " " + Y(v).toFixed(1); });
    if (d) svg.append(s("path", { d, fill: "none", stroke: css(se.color), "stroke-width": 2, "stroke-dasharray": se.dash ? "5 4" : null, "stroke-linejoin": "round" }));
    se.values.forEach((v, i) => { if (v != null) svg.append(s("circle", { cx: X(i), cy: Y(v), r: 2.5, fill: css(se.color) }, s("title", {}, `${se.name}: ${fmt(v)}`))); });
  }
  svg.append(s("line", { class: "axis", x1: m.l, x2: m.l + iw, y1: m.t + ih, y2: m.t + ih }),
    text(m.l, m.t + ih + 16, "oldest", {}), text(m.l + iw, m.t + ih + 16, "latest", { "text-anchor": "end" }),
    text(m.l + iw / 2, height - 6, xLabel, { "text-anchor": "middle" }),
    text(12, m.t + ih / 2, yLabel, { "text-anchor": "middle", transform: `rotate(-90 12 ${m.t + ih / 2})` }));
  return svg;
}

// stacked: one horizontal bar split into segments [{name, value, color}].
// Values are shown in a legend by the caller.
export function stacked(segs, { width = 1200 } = {}) {
  const H = 36;
  const total = segs.reduce((a, c) => a + c.value, 0) || 1;
  const svg = frame(width, H);
  let x = 0;
  for (const sg of segs) {
    const w = (width * sg.value) / total;
    if (w > 0) svg.append(s("rect", { x, y: 4, width: Math.max(1, w - 2), height: 28, rx: 2, fill: css(sg.color) }, s("title", {}, sg.name)));
    x += w;
  }
  return svg;
}
