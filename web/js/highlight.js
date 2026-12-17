// Term-overlap highlighting: find the sentence in a passage that shares the
// most content words with a claim, and wrap it in <mark>.
import { h } from "./dom.js";

const STOP = new Set(("the of and to in a is be shall by for with as on that this or any which are from at it all " +
  "their such its an have has not other may will these those under between each can do does what how who when " +
  "where why there if into than then them they you your was were been being also only").split(" "));

export function words(s) {
  return (String(s || "").toLowerCase().match(/[a-z0-9]+/g) || []).filter((w) => w.length > 2 && !STOP.has(w));
}

export function sentencesOf(text) {
  return String(text).match(/[^.!?;]+[.!?;]*\s*/g) || [String(text)];
}

// overlap scores how many content words of b appear in a.
export function overlap(a, b) {
  const want = new Set(words(b));
  let n = 0;
  for (const w of new Set(words(a))) if (want.has(w)) n++;
  return n;
}

export function bestSentence(sents, claim) {
  let best = -1, score = 0;
  sents.forEach((s, i) => {
    const n = overlap(s, claim);
    if (n > score) { best = i; score = n; }
  });
  return best;
}

// highlighted returns a fragment of text with the best-matching sentence marked.
export function highlighted(text, claim) {
  const frag = document.createDocumentFragment();
  const sents = sentencesOf(text);
  const hit = claim ? bestSentence(sents, claim) : -1;
  sents.forEach((s, i) => frag.append(i === hit ? h("mark", {}, s) : document.createTextNode(s)));
  return frag;
}
