param(
    [string]$PulsarUrl = 'pulsar://127.0.0.1:6650',
    [ValidateRange(1, 10)][int]$Repeat = 1
)
# Compare real single-worker modes on the isolated local MySQL. The broker
# must already be running. The Go test enforces loopback and a fresh topic.
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$previousDsn = $env:SLG_TEST_DSN
$previousBroker = $env:SLG_TEST_PULSAR_URL
$previousMode = $env:GIN_MODE
Push-Location -LiteralPath $repo
try {
    if ([string]::IsNullOrWhiteSpace($PulsarUrl)) { throw 'Local broker URL required for the comparison.' }
    & (Join-Path $PSScriptRoot 'local-mysql.ps1') -Action Start
    $env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
    $env:SLG_TEST_PULSAR_URL = $PulsarUrl
    $env:GIN_MODE = 'release'
    $result = Join-Path '.local' ('baseline-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
    $log = $result + '.jsonl'
    Write-Output "Raw events: $log"
    & go test ./internal/baseline -run '^TestSingleInstance$' "-count=$Repeat" -json |
        Set-Content -LiteralPath $log -Encoding utf8
    $code = $LASTEXITCODE
    $events = Get-Content -LiteralPath $log | ForEach-Object { ConvertFrom-Json -InputObject $_ }
    if ($code -ne 0 -or ($events | Where-Object Action -eq 'skip')) {
        $events | Where-Object Action -eq 'output' | ForEach-Object { Write-Host $_.Output -NoNewline }
        throw 'Incomplete comparison. Check the local broker and MySQL.'
    }
    # go test -json may split one log line into several Output events.
    $rows = @(foreach ($group in ($events | Where-Object Action -eq 'output' | Group-Object Test)) {
        $output = $group.Group.Output -join ''
        foreach ($item in [regex]::Matches($output, 'BASELINE (\{[^\r\n]+\})')) {
            ConvertFrom-Json -InputObject $item.Groups[1].Value
        }
    })
    foreach ($mode in 'mysql','pulsar') {
        if (@($rows | Where-Object mode -eq $mode).Count -ne $Repeat) { throw "Missing $mode results." }
    }
    $summary = $result + '.json'
    ConvertTo-Json -InputObject $rows -Depth 8 | Set-Content -LiteralPath $summary -Encoding utf8
    Write-Output "Summary: $summary"
    $rows | ForEach-Object {
        $source = if ($_.mode -eq 'mysql') { 'completion_scan' } else { 'completion_consumer' }
        [pscustomobject]@{
            Mode = $_.mode
            Orders = $_.orders_reconciled
            ReadP95ms = $_.latency.read_e2e.p95_ms
            BuildP95ms = $_.latency.build_service.p95_ms
            LagP95ms = $_.latency.$source.p95_ms
            LagP99ms = $_.latency.$source.p99_ms
            HTTPFailures = $_.counts.http_error
            SendFailures = $_.counts.publish_failed
        }
    } | Format-Table
} finally {
    $env:SLG_TEST_DSN = $previousDsn
    $env:SLG_TEST_PULSAR_URL = $previousBroker
    $env:GIN_MODE = $previousMode
    Pop-Location
}
