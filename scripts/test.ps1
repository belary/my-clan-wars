param([switch]$Integration)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $repo
$previousDsn = $env:SLG_TEST_DSN
try {
    if ($Integration) {
        & (Join-Path $PSScriptRoot 'local-mysql.ps1') -Action Start
        $env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
    } else {
        $env:SLG_TEST_DSN = ''
    }
    New-Item -ItemType Directory -Force .local | Out-Null
    & go test ./... -count=1 -json | Set-Content -LiteralPath .local/test-results.jsonl -Encoding utf8
    $testExit = $LASTEXITCODE
    $events = Get-Content -LiteralPath .local/test-results.jsonl | ForEach-Object { $_ | ConvertFrom-Json }
    $events | Where-Object { $_.Test -and $_.Action -in @('pass','fail','skip') } | Group-Object Action | Select-Object Name,Count
    if ($testExit -ne 0) {
        $events | Where-Object Action -eq 'output' | ForEach-Object { Write-Host $_.Output -NoNewline }
        throw 'Tests failed.'
    }
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed.' }
    & go build ./...
    if ($LASTEXITCODE -ne 0) { throw 'go build failed.' }
    Write-Output 'Tests, vet and build succeeded.'
} finally {
    $env:SLG_TEST_DSN = $previousDsn
    Pop-Location
}
