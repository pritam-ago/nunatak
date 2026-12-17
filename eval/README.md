# Eval

`questions.json` is a list of cases:

```json
{"q": "question text", "expect": "answer" | "refuse", "doc": "file-name-without-.pdf", "page": 3}
```

- `expect: "answer"`: correct if Nunatak answers and cites `doc` within ±1 page of `page`.
- `expect: "refuse"`: correct if Nunatak replies `Not in the library.`

Run it with `nunatak eval --file eval/questions.json`. The table goes to the terminal and the report to `eval/results.md`.

Pages are physical PDF page numbers (1 = first page of the file), the same numbers ingest stores.

## TODO: extend to 25 questions

The starter set has 10 questions (7 answerable from the Svalbard and Antarctic treaties, 3 refusals). Extend it to 25 before the full review:

- [ ] 6+ questions on the Environmental Protocol (`environmental-protocol`): mineral resource ban (Art. 7), environmental impact assessment (Art. 8), Committee for Environmental Protection (Art. 11), emergency response (Art. 15)
- [ ] 2+ more Antarctic Treaty questions: territorial claims (Art. IV, p.2), scientific exchange (Art. III, p.2)
- [ ] 2+ safety-mode questions once a field safety manual is in the library (frostbite, crevasse rescue)
- [ ] 2+ near-miss refusals: questions that sound polar but that no document answers
- [ ] Verify every expected page against the PDF, not against the retriever
