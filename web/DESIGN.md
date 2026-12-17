# Nunatak UI: "polar night instrument"

A precision field instrument at a research station during the polar night: dark, calm, exact. No chat bubbles, no gradients, no emoji. Numbers are mono and aligned; colour carries meaning, never decoration.

## Palette (CSS custom properties)

| Token | Dark (default) | Whiteout | Role |
|---|---|---|---|
| `--night` | `#0A0F14` | `#F3F6F8` | page background |
| `--surface` | `#111921` | `#FFFFFF` | panels |
| `--surface-2` | `#172230` | `#E8EEF2` | raised panels, inputs |
| `--line` | `#233140` | `#C9D3DB` | hairlines, gauge track |
| `--ice` | `#E6EDF2` | `#0E1821` | main text |
| `--frost` | `#8C9BA8` | `#4E5D6A` | secondary text |
| `--glacier` | `#7CCFE6` | `#0B6E8A` | primary accent: focus, links, citations, "answered" in charts |
| `--verified` | `#4FE3A1` | `#0B7A4B` | evidence passed, citations checked |
| `--expedition` | `#FF6B2C` | `#C2410C` | **safety mode only**, nowhere else |
| `--muted-red` | `#E5636B` | `#B3262F` | refused, errors; used sparingly |

Measured contrast (WCAG), dark theme:

| Text | on `--night` | on `--surface` | on `--surface-2` |
|---|---|---|---|
| ice | 16.3 | 15.0 | 13.6 |
| frost | 6.8 | 6.2 | 5.6 |
| glacier | 10.9 | 10.1 | 9.1 |
| verified | 11.8 | 10.8 | 9.8 |
| muted red | 5.8 | 5.3 | 4.8 |
| expedition | 6.8 | 6.2 | 5.7 |

Rules that follow from the measurements:
- **Safety panel.** `--night` text on solid `--expedition` is 6.8:1, but `--ice` on it is only 2.4:1. So the header band is dark-on-orange, and the passage is `--ice` on a deep orange-tinted surface (`#1C0F08`).
- **Whiteout.** Every pair is at least 4.6:1, except `--expedition` on `--surface-2` (4.4), so the whiteout safety panel sits on `--surface`.

## Type

- **Inter** (variable, 100–900): UI and answers.
- **JetBrains Mono** (variable): scores, timings, doc/page references, the status bar, the command line.
- Both are bundled as WOFF2 in `web/fonts/` with their OFL licences. Mono numbers use `font-variant-numeric: tabular-nums`.

| Token | Size / line height | Use |
|---|---|---|
| `--fs-xs` | 13 px / 1.4 | mono labels in charts and pills (uppercase, tracked) |
| `--fs-sm` | 14 px / 1.5 | mono secondary text, captions |
| `--fs-base` | 16 px / 1.6 | body text, the minimum for prose |
| `--fs-answer` | 19 px / 1.65 | answer text and the safety passage |
| `--fs-lg` | 22 px / 1.35 | query input |
| `--fs-xl` | 32 px / 1.2 | "Not in the library", view titles |
| `--fs-num` | 40 px / 1 | big-number tiles |

The projector rule: nothing smaller than 13 px, and nothing that carries meaning is smaller than 14 px.

## Space and shape

- 4 px base grid: `--s-1` 4, `--s-2` 8, `--s-3` 12, `--s-4` 16, `--s-5` 24, `--s-6` 32, `--s-7` 48, `--s-8` 64.
- Radius `--r` 6 px for panels, 3 px for chips. Hairlines are 1 px `--line`. No drop shadows, except a 1-px glacier focus ring plus a 3-px offset.
- Content width 1480 px max. Ask view columns are 60 / 40, stacked below 1100 px.

## Motion

- 150–250 ms `cubic-bezier(.2,.7,.2,1)` (ease-out). The evidence meter marker moves over 600 ms, the only long animation; it is the signature.
- `prefers-reduced-motion`: every transition and the shimmer are disabled.

## Signature elements

- **Evidence meter.** A thin gauge from 0.40 to 1.00 cosine. The marker shows the top evidence score, with ticks at the gate's floor and pass thresholds. Below the floor is tinted muted red; between floor and pass is hatched (the lexical-agreement band, where the gate also requires BM25 evidence); above pass is tinted verified green. Labels: `evidence 0.81 / gate 0.68`.
- **Pipeline trace.** `search 14 ms → gate ✓ → LLM 1.18 s → citations ✓` in mono. Steps light up in sequence while waiting.
- **Topographic background.** Contour rings around two peaks, drawn as inline SVG at 4% opacity.
