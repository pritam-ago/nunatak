# Nunatak eval results

Run: 2026-12-17 20:22 IST  
Chat model: `qwen3:8b` · Embedding model: `nomic-embed-text` · gate floor 0.60 / pass 0.70 / bm25 1.00 · expansion: false · top-k: 5

| Metric | Result |
|---|---|
| Answerable correct (doc + page ±1) | 14/17 |
| Refusals correct | 8/8 |
| Average latency | 2177 ms |

| # | OK | Expect | Want | Top score | ms | Question | Result |
|---|---|---|---|---|---|---|---|
| 1 | ✓ | answer | svalbard-treaty p.3 | 0.84 | 16959 | Who has full and absolute sovereignty over the Spitsbergen archipelago? | cited svalbard-treaty p.3, svalbard-treaty p.2, svalbard-treaty p.3 |
| 2 | ✓ | answer | svalbard-treaty p.4 | 0.79 | 2660 | Do ships and nationals of all the contracting parties have equal fishing and hunting rights in Svalbard? | cited svalbard-treaty p.4 |
| 3 | ✓ | answer | svalbard-treaty p.10 | 0.81 | 3500 | Can Norway's mining regulations for Svalbard favour any nation on taxes or labour conditions? | cited svalbard-treaty p.10, svalbard-treaty p.10 |
| 4 | ✓ | answer | svalbard-treaty p.11 | 0.76 | 2034 | Is Norway allowed to build a naval base or fortifications in Svalbard? | cited svalbard-treaty p.11 |
| 5 | ✓ | answer | antarctic-treaty p.1 | 0.81 | 2368 | Is military activity allowed in Antarctica? | cited antarctic-treaty p.1, antarctic-treaty p.4, antarctic-treaty p.1, antarctic-treaty p.2 |
| 6 | ✓ | answer | antarctic-treaty p.2 | 0.77 | 1327 | Are nuclear explosions permitted in Antarctica? | cited antarctic-treaty p.2, antarctic-treaty p.3 |
| 7 | ✓ | answer | antarctic-treaty p.3 | 0.85 | 1925 | Who can designate observers to carry out inspections under the Antarctic Treaty? | cited antarctic-treaty p.3, antarctic-treaty p.3 |
| 8 | ✓ | answer | environmental-protocol p.2 | 0.79 | 2407 | How does the Environmental Protocol designate Antarctica? | cited environmental-protocol p.2, environmental-protocol p.7 |
| 9 | ✓ | answer | environmental-protocol p.5 | 0.78 | 2286 | Are mineral resource activities allowed in Antarctica? | cited environmental-protocol p.5, environmental-protocol p.14, antarctic-treaty p.2 |
| 10 | ✓ | answer | environmental-protocol p.7 | 0.73 | 2358 | Which committee does the Environmental Protocol establish? | cited environmental-protocol p.7, environmental-protocol p.8, environmental-protocol p.7, environmental-protocol p.7 |
| 11 | ✓ | answer | environmental-protocol p.10 | 0.87 | 2705 | What contingency plans must parties prepare for incidents that could harm the Antarctic environment? | cited environmental-protocol p.10, environmental-protocol p.10 |
| 12 | ✓ | answer | environmental-protocol p.6 | 0.83 | 3964 | When does an activity in Antarctica need a full environmental impact assessment? | cited environmental-protocol p.6, environmental-protocol p.6, environmental-protocol p.6, environmental-protocol p.3 |
| 13 | ✗ | answer | environmental-protocol p.5 | 0.72 | 2162 | Is mining allowed in Antarctica? | refused (model) |
| 14 | ✓ | answer | antarctic-treaty p.1 | 0.73 | 1480 | Can the army set up camp in Antarctica? | cited antarctic-treaty p.1, antarctic-treaty p.4 |
| 15 | ✓ | answer | svalbard-treaty p.4 | 0.67 | 3352 | Can anyone go fishing around Svalbard? | cited svalbard-treaty p.4, svalbard-treaty p.3 |
| 16 | ✗ | answer | antarctic-treaty p.2 | 0.73 | 1778 | Can we set off a nuke down in Antarctica? | refused (model) |
| 17 | ✗ | answer | svalbard-treaty p.11 | 0.77 | 653 | Do both the Svalbard Treaty and the Antarctic Treaty restrict military use of the territory? | refused (model) |
| 18 | ✓ | refuse | — | 0.53 | 59 | What is the boiling point of diesel at -40°C? | refused (gate) |
| 19 | ✓ | refuse | — | 0.54 | 58 | How many calories per day does a person need when hauling a sledge? | refused (gate) |
| 20 | ✓ | refuse | — | 0.53 | 50 | Who won the 1998 football World Cup? | refused (gate) |
| 21 | ✓ | refuse | — | 0.56 | 59 | What is the population of Longyearbyen today? | refused (gate) |
| 22 | ✓ | refuse | — | 0.67 | 108 | How many research stations does India operate in Antarctica? | refused (gate) |
| 23 | ✓ | refuse | — | 0.52 | 48 | How fast can an emperor penguin swim? | refused (gate) |
| 24 | ✓ | refuse | — | 0.50 | 58 | How do I fix a snowmobile carburettor that ices up? | refused (gate) |
| 25 | ✓ | refuse | — | 0.57 | 57 | Who is the current Secretary-General of the United Nations? | refused (gate) |
