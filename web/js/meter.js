// Evidence meter (the signature gauge) and pipeline trace.
import { $, h, clear, fmtMs } from "./dom.js";

const LO = 0.40, HI = 1.00;
const pct = (v) => Math.max(0, Math.min(100, ((v - LO) / (HI - LO)) * 100));

let gate = { floor: 0.58, pass: 0.68 };

export function setGate(floor, pass) {
  if (floor) gate.floor = floor;
  if (pass) gate.pass = pass;
  const f = pct(gate.floor), p = pct(gate.pass);
  $("zone-low").style.width = f + "%";
  $("zone-band").style.left = f + "%";
  $("zone-band").style.width = (p - f) + "%";
  $("zone-high").style.left = p + "%";
  $("zone-high").style.width = (100 - p) + "%";
  $("tick-floor").style.left = f + "%";
  $("tick-pass").style.left = p + "%";
  $("tick-floor").firstChild.textContent = "floor " + gate.floor.toFixed(2);
  $("tick-pass").firstChild.textContent = "gate " + gate.pass.toFixed(2);
  $("meter-gate").textContent = `gate ${gate.pass.toFixed(2)} · floor ${gate.floor.toFixed(2)}`;
}

export function meterLoading(on) {
  $("gauge").classList.toggle("loading", on);
  if (on) {
    $("marker").classList.remove("on");
    $("meter-val").textContent = "…";
    $("meter-val").className = "val";
  }
}

// meterShow places the marker. passed is the gate's decision.
export function meterShow(score, passed) {
  const m = $("marker");
  m.classList.add("on");
  m.classList.toggle("pass", passed);
  m.classList.toggle("fail", !passed);
  // Restart from the left so the move is visible on every answer.
  m.style.transition = "none";
  m.style.left = "0%";
  void m.offsetWidth;
  m.style.transition = "";
  requestAnimationFrame(() => { m.style.left = pct(score) + "%"; });
  const v = $("meter-val");
  v.textContent = score.toFixed(2);
  v.className = "val " + (passed ? "pass" : "fail");
  $("gauge").setAttribute("aria-label",
    `Evidence ${score.toFixed(2)}; gate ${gate.pass.toFixed(2)}; ${passed ? "passed" : "refused"}`);
}

export function meterReset() {
  $("marker").classList.remove("on");
  $("meter-val").textContent = "—";
  $("meter-val").className = "val";
}

// --- pipeline trace ---

const LABEL = { search: "search", expand: "rewrite", gate: "gate", safety: "safety", llm: "LLM", citation_check: "citations" };
let timers = [];

function step(text, cls) {
  return h("li", {}, h("span", { class: "step " + (cls || "") }, ...text));
}

// traceLoading lights the steps in sequence while waiting.
export function traceLoading() {
  const ol = clear($("trace"));
  const names = ["search", "gate", "LLM", "citations"];
  const els = names.map((n) => { const li = step([n]); ol.append(li); return li.firstChild; });
  timers.forEach(clearTimeout);
  timers = [];
  [0, 350, 700, 1600].forEach((d, i) => {
    timers.push(setTimeout(() => {
      els.forEach((e, j) => e.classList.toggle("lit", j === i));
    }, d));
  });
}

export function traceStop() { timers.forEach(clearTimeout); timers = []; }

// traceShow renders the stages from /api/ask.
export function traceShow(stages) {
  traceStop();
  const ol = clear($("trace"));
  for (const s of stages || []) {
    const name = LABEL[s.name] || s.name;
    let parts, cls = s.status;
    switch (s.name) {
      case "gate":
        parts = [name, " ", s.status === "pass" ? "✓" : s.status === "fail" ? "✕" : "–", s.detail ? h("b", {}, " (" + s.detail + ")") : null];
        break;
      case "llm":
        parts = s.status === "skipped" ? [name, " skipped"] :
          s.status === "refused" ? [name, " ", h("b", {}, fmtMs(s.ms)), " · declined"] : [name, " ", h("b", {}, fmtMs(s.ms))];
        if (s.status === "refused") cls = "fail";
        break;
      case "citation_check":
        parts = s.status === "skipped" ? [name, " –"] : [name, " ", s.status === "pass" ? "✓" : "✕", s.detail ? h("b", {}, " " + s.detail) : null];
        break;
      case "safety":
        parts = [name, " ", s.status === "pass" ? "✓" : "none"];
        break;
      default:
        parts = [name, " ", h("b", {}, fmtMs(s.ms))];
    }
    ol.append(step(parts, cls));
  }
}
