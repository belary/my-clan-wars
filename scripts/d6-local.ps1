# Local rehearsal only. No caller-provided database, cleanup directory or remote host.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Archive,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$SHA256,
    [Parameter(Mandatory)][string]$Nginx,
    [switch]$WithLocalBroker
)
$ErrorActionPreference = 'Stop'
$zip = (Resolve-Path -LiteralPath $Archive).Path
$nginxPath = (Resolve-Path -LiteralPath $Nginx).Path
if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $SHA256) {
    throw 'Unexpected release archive digest'
}
$repo = Split-Path -Parent $PSScriptRoot
$previous = @{}
foreach ($name in 'SLG_TEST_DSN','SLG_TEST_RELEASE_DIR','SLG_TEST_NGINX','SLG_TEST_PULSAR_URL') {
    $previous[$name] = [Environment]::GetEnvironmentVariable($name,'Process')
}
Push-Location -LiteralPath $repo
try {
    $work = Join-Path $repo ('.local/d6/' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work | Out-Null
    $release = Join-Path $work 'release'
    Expand-Archive -LiteralPath $zip -DestinationPath $release
    $expected = @('api.yaml','worker.yaml','migrate.yaml','nginx.conf','slg.exe','START.md')
    foreach ($row in Get-Content -LiteralPath (Join-Path $release 'SHA256SUMS.txt')) {
        if ($row -cnotmatch '^([0-9a-f]{64})  ([A-Za-z.]+)$') { throw 'Invalid manifest line' }
        $hash, $name = $Matches[1], $Matches[2]
        if ($name -cnotin $expected) { throw 'Unexpected or duplicate package entry' }
        if ((Get-FileHash -LiteralPath (Join-Path $release $name) -Algorithm SHA256).Hash -ne $hash) {
            throw "Digest mismatch for $name"
        }
        $expected = @($expected | Where-Object { $_ -cne $name })
    }
    if ($expected.Count) { throw 'Incomplete manifest' }
    $version = & (Join-Path $release 'slg.exe') -version
    if ($LASTEXITCODE -ne 0 -or $version -notmatch '^my-clan-wars [A-Za-z0-9._-]+ windows/amd64$') {
        throw 'Unexpected binary version'
    }

    # Leave the script-managed MySQL service available for the full regression.
    & (Join-Path $PSScriptRoot 'local-mysql.ps1') -Action Start
    if ($LASTEXITCODE -ne 0) { throw 'Local MySQL unavailable' }
    $env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:13316)/'
    $env:SLG_TEST_RELEASE_DIR = $release
    $env:SLG_TEST_NGINX = $nginxPath
    $required = @('TestD6Ownership','TestD6Local','TestReleaseRoles','TestReleaseRoles/https',
                  'TestReconciliation','TestReconciliation/duplicate','TestReconciliation/event',
                  'TestReconciliation/missing','TestReconciliation/difference','TestReconciliation/order')
    if ($WithLocalBroker) {
        $env:SLG_TEST_PULSAR_URL = 'pulsar://127.0.0.1:6650'
        $required += 'TestD6LocalBroker','TestClockBrokerUTC'
    }
    $pattern = '^(' + (($required | Where-Object { $_ -notmatch '/' }) -join '|') + ')$'
    $events = & go test ./internal/baseline -count=1 -json -run $pattern
    $exitCode = $LASTEXITCODE
    $rows = @($events | ForEach-Object { $_ | ConvertFrom-Json })
    $summary = @($rows | Where-Object { $_.Test -and $_.Action -in 'pass','fail','skip' } |
        Select-Object Test,Action,Elapsed)
    $line = $rows | Where-Object { $_.Test -eq 'TestD6Local' -and $_.Output -match 'run=d6-' } | Select-Object -First 1
    $clean = $false
    $run = $null
    if ($line.Output -cmatch 'run=d6-([0-9a-f]{16}) ') {
        $suffix = $Matches[1]
        $run = "d6-$suffix"
        $client = Join-Path $repo '.local/mysql/mysql-8.4.7-winx64/bin/mysql.exe'
        $query = "SELECT (SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name='slg_test_$suffix')+(SELECT COUNT(*) FROM mysql.user WHERE user='d6_$suffix')"
        $left = & $client --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root -N -B "--execute=$query"
        $clean = $LASTEXITCODE -eq 0 -and $left -eq '0'
    }
    # Only fixed fields go to disk. Never persist raw stdout, credentials or DSNs.
    $report = Join-Path $work 'result.json'
    [ordered]@{run=$run;version=$version;archive_sha256=$SHA256;utc=[DateTime]::UtcNow.ToString('o')
        cleaned=$clean;exit_code=$exitCode;tests=$summary} | ConvertTo-Json -Depth 4 |
        Set-Content -LiteralPath $report -Encoding utf8
    Write-Output $report
    $summary | Format-Table -AutoSize
    $passed = @($summary | Where-Object Action -eq 'pass' | ForEach-Object Test)
    if ($exitCode -ne 0 -or !$clean -or ($required | Where-Object { $_ -notin $passed }) -or $passed.Count -ne $summary.Count) {
        throw 'Local checks failed, were skipped or cleanup could not be confirmed'
    }
} finally {
    foreach ($name in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($name,$previous[$name],'Process')
    }
    Pop-Location
}
