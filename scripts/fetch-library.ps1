# Download the public-domain treaty PDFs into .\library.
# Run once while online; Nunatak itself never touches the network.
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$dir = Join-Path (Split-Path -Parent $PSScriptRoot) 'library'
New-Item -ItemType Directory -Force -Path $dir | Out-Null

# URLs checked 2026-12-17
$docs = [ordered]@{
  'antarctic-treaty'       = 'https://documents.ats.aq/keydocs/vol_1/vol1_2_AT_Antarctic_Treaty_e.pdf'
  'environmental-protocol' = 'https://documents.ats.aq/keydocs/vol_1/vol1_4_AT_Protocol_on_EP_e.pdf'
  'svalbard-treaty'        = 'https://mam.tubitak.gov.tr/wp-content/uploads/sites/129/Svalbard-Treaty-Svalbard-Antlasmasi.pdf'
  'alaska-cold-stress'     = 'https://labor.alaska.gov/lss/pads/Cold_Stress.pdf'
  'montana-hypothermia'    = 'https://dphhs.mt.gov/assets/BHDD/DDP/MedicalDirector/Hypothermia.pdf'
}

function Test-CompletePdf([string]$path) {
  if (-not (Test-Path $path) -or (Get-Item $path).Length -lt 1024) { return $false }
  $bytes = [IO.File]::ReadAllBytes($path)
  $head = [Text.Encoding]::ASCII.GetString($bytes, 0, 4)
  $tailLen = [Math]::Min(1024, $bytes.Length)
  $tail = [Text.Encoding]::ASCII.GetString($bytes, $bytes.Length - $tailLen, $tailLen)
  return ($head -eq '%PDF') -and $tail.Contains('%%EOF')
}

$failed = 0
foreach ($name in $docs.Keys) {
  $out = Join-Path $dir "$name.pdf"
  if (Test-CompletePdf $out) { Write-Host "ok    $name.pdf (already present)"; continue }
  $url = $docs[$name]
  $tmp = "$out.part"
  Write-Host "get   $name.pdf <- $url"
  $done = $false
  for ($try = 1; $try -le 3 -and -not $done; $try++) {
    try {
      Invoke-WebRequest -Uri $url -OutFile $tmp -UseBasicParsing -TimeoutSec 300
      if (Test-CompletePdf $tmp) { $done = $true } else { Write-Warning "attempt ${try}: incomplete PDF" }
    } catch { Write-Warning "attempt ${try}: $($_.Exception.Message)" }
  }
  if ($done) {
    Move-Item -Force $tmp $out
    Write-Host "ok    $name.pdf ($((Get-Item $out).Length) bytes)"
  } else {
    Remove-Item -ErrorAction SilentlyContinue $tmp
    Write-Host "FAIL  $name.pdf" -ForegroundColor Red
    $failed++
  }
}

Write-Host "Done. Next: .\nunatak.exe ingest --library .\library --lang en"
if ($failed -gt 0) { exit 1 }
