# Library

Put the PDFs Nunatak should answer from in this folder, then run `nunatak ingest --lang en`. Any text PDF works. Each file's name without `.pdf` becomes the document name in citations, so prefer short names like `antarctic-treaty.pdf`.

PDFs are not committed (see `.gitignore`). To download the starter library while online:

```powershell
.\scripts\fetch-library.ps1        # Windows
```
```sh
sh scripts/fetch-library.sh        # macOS / Linux / Git Bash
```

| File | Document | Tags | Source |
|---|---|---|---|
| `antarctic-treaty.pdf` | The Antarctic Treaty (1959) | treaty | Antarctic Treaty Secretariat, https://documents.ats.aq/keydocs/vol_1/vol1_2_AT_Antarctic_Treaty_e.pdf |
| `environmental-protocol.pdf` | Protocol on Environmental Protection to the Antarctic Treaty (1991) | treaty | Antarctic Treaty Secretariat, https://documents.ats.aq/keydocs/vol_1/vol1_4_AT_Protocol_on_EP_e.pdf |
| `svalbard-treaty.pdf` | Svalbard (Spitsbergen) Treaty (1920) | treaty | TÜBİTAK Polar Research Institute, https://mam.tubitak.gov.tr/wp-content/uploads/sites/129/Svalbard-Treaty-Svalbard-Antlasmasi.pdf |
| `alaska-cold-stress.pdf` | Physical Agent Data Sheet: Cold Stress | safety | Alaska Dept. of Labor and Workforce Development, https://labor.alaska.gov/lss/pads/Cold_Stress.pdf |
| `montana-hypothermia.pdf` | Hypothermia and Cold Related Injuries | safety | Montana Dept. of Public Health and Human Services, https://dphhs.mt.gov/assets/BHDD/DDP/MedicalDirector/Hypothermia.pdf |

All five URLs were checked on 2026-12-17: each returned a complete PDF with a text layer.

## manifest.json

`manifest.json` tags documents. Safety mode quotes only documents tagged `safety`. Add an entry when you add a safety manual:

```json
{"documents": {"my-field-manual": {"title": "...", "source": "...", "tags": ["safety"]}}}
```

## About the sources

**Svalbard Treaty.** No stable English-only PDF with a text layer was found. The TÜBİTAK copy prints each article in Turkish and then in English on the same page. `ingest --lang en` drops the Turkish sentences, so only the English text is indexed and cited. Its last page is a scanned map with no text and is skipped. Other copies checked and not used:
- spitzbergen.de English PDF (https://www.spitzbergen.de/wp-content/uploads/2020/01/Spitsbergen-treaty_English.pdf): a scan with no text layer, and the 1988 revised wording.
- Swedish government copy (regeringen.se): a French/English/Swedish scan with OCR errors.

**Safety documents.** These are general cold-injury guidance from US state agencies, not a polar field manual. Two better-known sources could not be scripted: OSHA's Cold Stress card and NIOSH's cold stress publications both answer automated downloads with HTTP 403. The Alaska EMS *Cold Injuries Guidelines* and *Acute Frostbite Management Guidelines* (health.alaska.gov) did the same. You can download those in a browser, drop them here and tag them `safety` in `manifest.json`.

If you want to add a polar programme's field manual by hand, these search terms find candidates: `"field manual" antarctic programme pdf cold injuries`, `"field training" handbook "crevasse" pdf antarctic`, `COMNAP "medical" guidelines pdf`.

**Text quality.** Some PDFs encode ligatures (fi, fl, Th) unusually. The Antarctic Treaty Secretariat PDFs put them on control codes, which ingest maps back using the font's glyph names. The Alaska PDF drops them entirely ("re" for "fire", "ow" for "flow"); that cannot be repaired from the file.
