# Nunatak eval results

Run: 2026-12-17 16:21 IST  
Chat model: `qwen3:8b` · Embedding model: `nomic-embed-text` · min-score: 0.55 · top-k: 5

| Metric | Result |
|---|---|
| Answerable correct (doc + page ±1) | 7/7 |
| Refusals correct | 3/3 |
| Average latency | 1362 ms |

| # | OK | Expect | Want | Top score | ms | Question | Result |
|---|---|---|---|---|---|---|---|
| 1 | ✓ | answer | svalbard-treaty p.3 | 0.84 | 2751 | Who has full and absolute sovereignty over the Spitsbergen archipelago? | cited svalbard-treaty p.3 |
| 2 | ✓ | answer | svalbard-treaty p.4 | 0.79 | 1537 | Do ships and nationals of all the contracting parties have equal fishing and hunting rights in Svalbard? | cited svalbard-treaty p.4 |
| 3 | ✓ | answer | svalbard-treaty p.10 | 0.81 | 2925 | Can Norway's mining regulations for Svalbard favour any nation on taxes or labour conditions? | cited svalbard-treaty p.10 |
| 4 | ✓ | answer | svalbard-treaty p.11 | 0.76 | 1763 | Is Norway allowed to build a naval base or fortifications in Svalbard? | cited svalbard-treaty p.11 |
| 5 | ✓ | answer | antarctic-treaty p.1 | 0.81 | 1821 | Is military activity allowed in Antarctica? | cited antarctic-treaty p.1 |
| 6 | ✓ | answer | antarctic-treaty p.2 | 0.77 | 1098 | Are nuclear explosions permitted in Antarctica? | cited antarctic-treaty p.2 |
| 7 | ✓ | answer | antarctic-treaty p.3 | 0.85 | 1684 | Who can designate observers to carry out inspections under the Antarctic Treaty? | cited antarctic-treaty p.3 |
| 8 | ✓ | refuse | — | 0.53 | 14 | What is the boiling point of diesel at -40°C? | refused (gate) |
| 9 | ✓ | refuse | — | 0.54 | 12 | How many calories per day does a person need when hauling a sledge? | refused (gate) |
| 10 | ✓ | refuse | — | 0.53 | 11 | Who won the 1998 football World Cup? | refused (gate) |
