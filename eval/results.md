# Nunatak eval results

Run: 2026-12-17 21:07 IST  
Chat model: `qwen3:8b` · Embedding model: `nomic-embed-text` · vector index: hnsw · gate floor 0.58 / pass 0.68 / bm25 1.5 · expansion: true (band 0.10) · top-k: 5  
cold model load (excluded from latency): embeddings 111 ms, chat 14786 ms.

| Metric | Result |
|---|---|
| Answerable correct (doc + page ±1) | 18/18 |
| Refusals correct | 7/7 |
| Citation accuracy | 84% (32/38) |
| Average latency (warm model) | 1869 ms |

| # | OK | Expect | Want | Top score | ms | Question | Result |
|---|---|---|---|---|---|---|---|
| 1 | ✓ | answer | svalbard-treaty p.3 | 0.83 | 4550 | Who has full and absolute sovereignty over the Spitsbergen archipelago? | cited svalbard-treaty p.3 |
| 2 | ✓ | answer | svalbard-treaty p.10 | 0.81 | 2570 | Can Norway's mining regulations for Svalbard favour any nation on taxes or labour conditions? | cited svalbard-treaty p.10, svalbard-treaty p.10 |
| 3 | ✓ | answer | svalbard-treaty p.11 | 0.76 | 1654 | Is Norway allowed to build a naval base or fortifications in Svalbard? | cited svalbard-treaty p.11 |
| 4 | ✓ | answer | antarctic-treaty p.1 | 0.81 | 2413 | Is military activity allowed in Antarctica? | cited antarctic-treaty p.1, antarctic-treaty p.2, antarctic-treaty p.5 |
| 5 | ✓ | answer | antarctic-treaty p.2 | 0.76 | 1317 | Are nuclear explosions permitted in Antarctica? | cited antarctic-treaty p.2, antarctic-treaty p.3 |
| 6 | ✓ | answer | antarctic-treaty p.3 | 0.85 | 2656 | Who can designate observers to carry out inspections under the Antarctic Treaty? | cited environmental-protocol p.9, antarctic-treaty p.3, antarctic-treaty p.3 |
| 7 | ✓ | answer | environmental-protocol p.2 | 0.81 | 1522 | How does the Environmental Protocol designate Antarctica? | cited environmental-protocol p.2, environmental-protocol p.2 |
| 8 | ✓ | answer | environmental-protocol p.5 | 0.79 | 1420 | Are mineral resource activities allowed in Antarctica? | cited environmental-protocol p.5, environmental-protocol p.14 |
| 9 | ✓ | answer | environmental-protocol p.7 | 0.75 | 1376 | Which committee does the Environmental Protocol establish? | cited environmental-protocol p.7, environmental-protocol p.8 |
| 10 | ✓ | answer | environmental-protocol p.10 | 0.87 | 2528 | What contingency plans must parties prepare for incidents that could harm the Antarctic environment? | cited environmental-protocol p.10, environmental-protocol p.10, environmental-protocol p.11 |
| 11 | ✓ | answer | environmental-protocol p.6 | 0.80 | 3398 | When does an activity in Antarctica need a full environmental impact assessment? | cited environmental-protocol p.6, environmental-protocol p.6, environmental-protocol p.6, environmental-protocol p.3 |
| 12 | ✓ | answer | environmental-protocol p.5 | 0.73 | 2540 | Is mining allowed in Antarctica? | cited environmental-protocol p.14, environmental-protocol p.5 |
| 13 | ✓ | answer | antarctic-treaty p.1 | 0.73 | 2286 | Can the army set up camp in Antarctica? | cited antarctic-treaty p.1, antarctic-treaty p.3 |
| 14 | ✓ | answer | svalbard-treaty p.4 | 0.64 | 3013 | Can anyone go fishing around Svalbard? | cited svalbard-treaty p.4, svalbard-treaty p.4 |
| 15 | ✓ | answer | antarctic-treaty p.2 | 0.71 | 1950 | Can we set off a nuke down in Antarctica? | cited antarctic-treaty p.2, antarctic-treaty p.3 |
| 16 | ✓ | answer | svalbard-treaty p.11 | 0.78 | 1730 | Do both the Svalbard Treaty and the Antarctic Treaty restrict military use of the territory? | cited antarctic-treaty p.1, svalbard-treaty p.11 |
| 17 | ✓ | answer | alaska-cold-stress p.5 | 0.83 | 2213 | What water temperature should be used to rewarm a frostbitten hand or foot? | cited alaska-cold-stress p.5, montana-hypothermia p.5 |
| 18 | ✓ | answer | montana-hypothermia p.3 | 0.86 | 2360 | What are the stages of hypothermia and their body temperatures? | cited montana-hypothermia p.3 |
| 19 | ✓ | refuse | — | 0.67 | 1434 | What is the boiling point of diesel at -40°C? | refused (gate) |
| 20 | ✓ | refuse | — | 0.54 | 55 | How many calories per day does a person need when hauling a sledge? | refused (gate) |
| 21 | ✓ | refuse | — | 0.54 | 58 | What is the population of Longyearbyen today? | refused (gate) |
| 22 | ✓ | refuse | — | 0.70 | 1538 | How many research stations does India operate in Antarctica? | refused (gate) |
| 23 | ✓ | refuse | — | 0.52 | 46 | How fast can an emperor penguin swim? | refused (gate) |
| 24 | ✓ | refuse | — | 0.70 | 2052 | How do I fix a snowmobile carburettor that ices up? | refused (model) |
| 25 | ✓ | refuse | — | 0.56 | 56 | Who is the current Secretary-General of the United Nations? | refused (gate) |
