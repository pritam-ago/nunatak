#!/usr/bin/env sh
# Download the public-domain treaty PDFs into ./library.
# Run once while online; Nunatak itself never touches the network.
set -eu

DIR="$(cd "$(dirname "$0")/.." && pwd)/library"
mkdir -p "$DIR"

# name|url  (URLs checked 2026-12-17; safety documents checked 2026-12-17)
LIST='
antarctic-treaty|https://documents.ats.aq/keydocs/vol_1/vol1_2_AT_Antarctic_Treaty_e.pdf
environmental-protocol|https://documents.ats.aq/keydocs/vol_1/vol1_4_AT_Protocol_on_EP_e.pdf
svalbard-treaty|https://mam.tubitak.gov.tr/wp-content/uploads/sites/129/Svalbard-Treaty-Svalbard-Antlasmasi.pdf
alaska-cold-stress|https://labor.alaska.gov/lss/pads/Cold_Stress.pdf
montana-hypothermia|https://dphhs.mt.gov/assets/BHDD/DDP/MedicalDirector/Hypothermia.pdf
'

fail=0
while IFS="|" read -r name url; do
  [ -z "$name" ] && continue
  out="$DIR/$name.pdf"
  if [ -s "$out" ] && tail -c 1024 "$out" | grep -q '%%EOF'; then
    echo "ok    $name.pdf (already present)"
    continue
  fi
  echo "get   $name.pdf <- $url"
  tmp="$out.part"
  if ! curl -fsSL --retry 3 --retry-delay 2 --max-time 300 -o "$tmp" "$url"; then
    echo "FAIL  $name.pdf: download failed" >&2; rm -f "$tmp"; fail=1; continue
  fi
  # A complete PDF starts with %PDF and has %%EOF near the end.
  if [ "$(head -c 4 "$tmp")" != "%PDF" ] || ! tail -c 1024 "$tmp" | grep -q '%%EOF'; then
    echo "FAIL  $name.pdf: not a complete PDF (truncated download?)" >&2; rm -f "$tmp"; fail=1; continue
  fi
  mv "$tmp" "$out"
  echo "ok    $name.pdf ($(wc -c < "$out") bytes)"
done <<EOF_LIST
$LIST
EOF_LIST

echo "Done. Next: nunatak ingest --library ./library --lang en"
exit "$fail"
