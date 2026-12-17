// Topographic contour background: closed, irregular rings around a few
// peaks (a nunatak is a peak rising through an ice sheet). Deterministic.
const NS = "http://www.w3.org/2000/svg";

function rng(seed) {
  return () => { seed = (seed * 1664525 + 1013904223) % 4294967296; return seed / 4294967296; };
}

export function drawTopo(svg) {
  const W = 1600, H = 1000;
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("preserveAspectRatio", "xMidYMid slice");
  const rand = rng(20261218);
  const peaks = [
    { x: 1240, y: 300, rings: 16, step: 26 },
    { x: 300, y: 820, rings: 13, step: 30 },
    { x: 820, y: 640, rings: 7, step: 22 },
  ];
  for (const p of peaks) {
    const waves = Array.from({ length: 4 }, (_, i) => ({ n: i + 2, a: 0.06 + rand() * 0.08, ph: rand() * Math.PI * 2 }));
    for (let k = 1; k <= p.rings; k++) {
      const base = k * p.step;
      let d = "";
      const N = 120;
      for (let i = 0; i <= N; i++) {
        const t = (i / N) * Math.PI * 2;
        let m = 1;
        for (const w of waves) m += w.a * Math.sin(w.n * t + w.ph + k * 0.18);
        const r = base * m * (1 + k * 0.012);
        const x = p.x + Math.cos(t) * r * 1.25, y = p.y + Math.sin(t) * r * 0.85;
        d += (i === 0 ? "M" : "L") + x.toFixed(1) + " " + y.toFixed(1);
      }
      const path = document.createElementNS(NS, "path");
      path.setAttribute("d", d + "Z");
      if (k % 4 === 0) path.setAttribute("style", "stroke-width:2");
      svg.append(path);
    }
  }
}
