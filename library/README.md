# Library

Put the PDFs Nunatak should answer from in this folder, then run `nunatak ingest`. Any text PDF works. Each file's name without `.pdf` becomes the document name in citations, so prefer short names like `antarctic-treaty.pdf`.

PDFs are not committed (see `.gitignore`). To download the starter library while online:

```powershell
.\scripts\fetch-library.ps1        # Windows
```
```sh
sh scripts/fetch-library.sh        # macOS / Linux / Git Bash
```

| File | Document | Source |
|---|---|---|
| `antarctic-treaty.pdf` | The Antarctic Treaty (1959) | Antarctic Treaty Secretariat, https://documents.ats.aq/keydocs/vol_1/vol1_2_AT_Antarctic_Treaty_e.pdf |
| `environmental-protocol.pdf` | Protocol on Environmental Protection to the Antarctic Treaty (1991) | Antarctic Treaty Secretariat, https://documents.ats.aq/keydocs/vol_1/vol1_4_AT_Protocol_on_EP_e.pdf |
| `svalbard-treaty.pdf` | Svalbard (Spitsbergen) Treaty (1920) | TÜBİTAK Polar Research Institute, https://mam.tubitak.gov.tr/wp-content/uploads/sites/129/Svalbard-Treaty-Svalbard-Antlasmasi.pdf |

All three URLs were checked on 2026-12-17 and returned complete PDFs.

**About the Svalbard copy.** We did not find a stable, English-only PDF with a text layer from an official source. The TÜBİTAK copy prints each article in Turkish and then in English on the same page, which works for retrieval and citations (the English text is all there). Its last page is a scanned map with no text and is skipped at ingest. The Swedish government's copy (regeringen.se) is a French/English/Swedish scan with OCR errors and is not used. Replace the file with a cleaner English copy when one is available; nothing else needs to change.

Not included yet: a field safety manual. Safety mode works, but it can only quote what is in the library.
