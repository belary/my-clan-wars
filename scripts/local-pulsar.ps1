# Disposable standalone broker for Windows development. No system Java, service or shared PID.
param(
    [ValidateSet('Start','Stop','Status')][string]$Action = 'Status'
)
$ErrorActionPreference = 'Stop'
$local = Join-Path (Split-Path -Parent $PSScriptRoot) '.local'
$homeDir = Join-Path $local 'apache-pulsar-4.0.14'
$java = Join-Path $local 'jdk-21.0.13.1+2-jre\bin\java.exe'
$state = Join-Path $local 'mist-pulsar.json'
$stdout = Join-Path $local 'mist-pulsar.stdout.log'
$stderr = Join-Path $local 'mist-pulsar.stderr.log'
$health = 'http://127.0.0.1:8080/admin/v2/brokers/health'

function Get-MistBroker {
    if (-not (Test-Path -LiteralPath $state)) { return }
    $record = Get-Content -LiteralPath $state -Raw | ConvertFrom-Json
    $proc = Get-CimInstance Win32_Process -Filter ("ProcessId = {0}" -f [int]$record.processId)
    if ($proc -and $proc.ExecutablePath -eq $java -and
        $proc.CommandLine.Contains('org.apache.pulsar.PulsarStandaloneStarter') -and
        $proc.CommandLine.Contains("--metadata-url=memory:mist-$($record.instance)")) {
        return Get-Process -Id $proc.ProcessId -ErrorAction SilentlyContinue
    }
}

function Test-MistBrokerReady([int]$processId) {
    $ports = @(Get-NetTCPConnection -State Listen -OwningProcess $processId -ErrorAction SilentlyContinue |
        Where-Object { $_.LocalAddress -eq '127.0.0.1' } | Select-Object -ExpandProperty LocalPort)
    if (6650 -notin $ports -or 8080 -notin $ports) { return $false }
    try {
        $result = Invoke-WebRequest -UseBasicParsing -Uri $health -TimeoutSec 3
        return $result.StatusCode -eq 200
    } catch { return $false }
}

$broker = Get-MistBroker
if ($Action -eq 'Stop') {
    if (-not $broker) { Write-Output 'No project broker to stop.'; return }
    Stop-Process -InputObject $broker
    if (-not $broker.WaitForExit(10000)) { throw 'Broker shutdown timed out.' }
    Write-Output 'Project broker stopped.'
    return
}
if (-not $broker -and $Action -eq 'Status') {
    Write-Output 'Project broker is not running.'
    return
}
if (-not $broker) {
    foreach ($path in @($java, "$homeDir\conf\standalone.conf", "$homeDir\conf\log4j2.yaml", "$homeDir\lib")) {
        if (-not (Test-Path -LiteralPath $path)) { throw "Missing $path. See docs/STARTUP_AND_UPGRADE.md." }
    }
    if (Get-NetTCPConnection -State Listen -LocalPort 6650,8080 -ErrorAction SilentlyContinue) {
        throw 'Port 6650 or 8080 is busy. Check the existing process first.'
    }
    $id = [guid]::NewGuid().ToString('N')
    $conf = Get-Content -LiteralPath "$homeDir\conf\standalone.conf" -Encoding utf8 |
        Where-Object { $_ -notmatch '^(bindAddress|advertisedAddress|listeningInterface|delayedDeliveryTickTimeMillis|delayedDeliveryDeliverAtTimeStrict)=' }
    $conf += @('bindAddress=127.0.0.1','advertisedAddress=127.0.0.1','listeningInterface=loopback_0',
        'delayedDeliveryTickTimeMillis=100','delayedDeliveryDeliverAtTimeStrict=true')
    [IO.File]::WriteAllLines("$homeDir\conf\mist-dev.conf", [string[]]$conf, [Text.UTF8Encoding]::new($false))
    "127.0.0.1 localhost $env:COMPUTERNAME" | Set-Content -LiteralPath "$homeDir\conf\mist-hosts" -Encoding ascii
    $arguments = @(
        '-Xms256m','-Xmx768m','-XX:MaxDirectMemorySize=768m','-XX:ActiveProcessorCount=4',
        '-Djava.net.preferIPv4Stack=true','-Djdk.net.hosts.file=conf/mist-hosts',
        '-Dlog4j.configurationFile=conf/log4j2.yaml','-Dpulsar.log.dir=logs','-Dpulsar.log.file=mist-dev.log',
        '--add-opens=java.base/java.nio=ALL-UNNAMED','--add-opens=java.base/sun.nio.ch=ALL-UNNAMED',
        '-cp','lib/*','org.apache.pulsar.PulsarStandaloneStarter','-c','conf/mist-dev.conf','-nfw','-nss',
        "--metadata-url=memory:mist-$id","--bookkeeper-dir=data/mist-$id",'-a','127.0.0.1'
    )
    $broker = Start-Process -FilePath $java -ArgumentList $arguments -WorkingDirectory $homeDir -WindowStyle Hidden -PassThru -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    @{processId=$broker.Id;instance=$id} | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding ascii
}

$until = (Get-Date).AddSeconds(45)
do {
    if ($broker.HasExited) { break }
    if (Test-MistBrokerReady $broker.Id) {
        Write-Output "Pulsar ready at pulsar://127.0.0.1:6650 (PID $($broker.Id))"
        return
    }
    if ($Action -eq 'Status') { break }
    Start-Sleep -Milliseconds 500
} while ((Get-Date) -lt $until)
throw "Pulsar not ready. Check $stdout and $stderr."
