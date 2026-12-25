# Run in pwsh from backend. All state is disposable and isolated from play.
param(
    [ValidateSet('Base','Preflight','Multi','Broker','Mix','Sustained','All')]
    [string]$Phase='Base',
    [string]$RedisServer=$env:SLG_CITY_TEST_SERVER,
    [string]$DedicatedRedisRunId
)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location -LiteralPath $repo
$run = Join-Path $repo ('.local/hc03-' + [guid]::NewGuid().ToString('N'))
$bin = (Resolve-Path '.local/mysql/mysql-8.4.7-winx64/bin').Path
$data = Join-Path $run 'mysql-data'
New-Item -ItemType Directory $run | Out-Null
Write-Output "Evidence directory $run"
$env:HC03_REDIS_RUN_ID = $null
if ($DedicatedRedisRunId) {
    if ($DedicatedRedisRunId -notmatch '^[0-9a-f]{40}$') {throw 'Invalid Redis run ID'}
    $env:HC03_REDIS_RUN_ID = $DedicatedRedisRunId
} elseif ($Phase -in 'All','Mix','Preflight') {
    if (!$RedisServer -or !(Test-Path -LiteralPath $RedisServer -PathType Leaf)) {
        throw 'Specify -RedisServer with a Redis executable supporting ACLs'
    }
    $env:SLG_CITY_TEST_SERVER = (Resolve-Path -LiteralPath $RedisServer).Path
}
$env:HC03_BIN = Join-Path $run 'hcnode.exe'
if ($Phase -ne 'Base') {
    go test -tags hc03 -c -o $env:HC03_BIN ./worker
    if ($LASTEXITCODE) { throw 'Could not compile HC03 node' }
}
function Invoke-HC03Test([string]$Name, [string]$Pattern) {
    $env:HC03_OUT = Join-Path $run $Name
    New-Item -ItemType Directory $env:HC03_OUT | Out-Null
    go test -tags hc03 -count=1 -failfast -timeout 60m -v ./services -run $Pattern 2>&1 |
        Tee-Object -FilePath "$run/$Name.log"
    if ($LASTEXITCODE -ne 0) { throw "HC03 failed in $Name" }
}
function Invoke-HC03Broker([string]$Name,[string]$Pattern) {
    $brokerRoot=Join-Path $run ("broker-"+[guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory $brokerRoot |Out-Null
    $java=(Resolve-Path '.local/jdk-21.0.13.1+2-jre/bin/java.exe').Path
    $libs=(Resolve-Path '.local/apache-pulsar-4.0.14/lib').Path
    $lines=Get-Content '.local/apache-pulsar-4.0.14/conf/standalone.conf' -Encoding utf8 |Where-Object {$_ -notmatch '^(brokerServicePort|webServicePort|bindAddress|advertisedAddress|listeningInterface|delayedDeliveryTickTimeMillis|delayedDeliveryDeliverAtTimeStrict)='}
    $lines+=@('brokerServicePort=26691','webServicePort=28091','bindAddress=127.0.0.1','advertisedAddress=127.0.0.1','listeningInterface=loopback_0','delayedDeliveryTickTimeMillis=100','delayedDeliveryDeliverAtTimeStrict=true')
    [IO.File]::WriteAllLines("$brokerRoot/standalone.conf",[string[]]$lines,[Text.UTF8Encoding]::new($false))
    foreach($port in 26691,28091,23191){
     $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$port)
     try{$listener.Start()}finally{$listener.Stop()}
    }
    # Keep BookKeeper host resolution on loopback without changing system DNS.
    "127.0.0.1 localhost $env:COMPUTERNAME" | Set-Content -LiteralPath "$brokerRoot/hosts" -Encoding ascii
    $arguments = @(
        '-Xms256m', '-Xmx512m', '-XX:ActiveProcessorCount=4',
        '-Djava.net.preferIPv4Stack=true', "-Djdk.net.hosts.file=$brokerRoot/hosts", '-cp', "$libs/*",
        'org.apache.pulsar.PulsarStandaloneStarter', '-c', "$brokerRoot/standalone.conf",
        '-nfw', '-nss', '--metadata-url', ("memory:hc03-" + [guid]::NewGuid().ToString("N")),
        '--bookkeeper-port', '23191', '--bookkeeper-dir', "$brokerRoot/bk"
    )
    $b = Start-Process -FilePath $java -WorkingDirectory $brokerRoot -WindowStyle Hidden -PassThru -ArgumentList $arguments -RedirectStandardOutput "$brokerRoot/out.log" -RedirectStandardError "$brokerRoot/err.log"
    try {
        $ready = $false
        for ($i = 0; $i -lt 55 -and !$b.HasExited; $i++) {
            Start-Sleep -Milliseconds 500
            try {
                $health = Invoke-WebRequest http://127.0.0.1:28091/admin/v2/brokers/health -NoProxy -TimeoutSec 3
                $ns = Invoke-WebRequest http://127.0.0.1:28091/admin/v2/namespaces/public/default -NoProxy -TimeoutSec 3
                if ($health.StatusCode -eq 200 -and $ns.StatusCode -eq 200 -and !$b.HasExited) {
                    $ready = $true
                    break
                }
            } catch { continue }
        }
        if (!$ready) {
            Get-Content "$brokerRoot/err.log" -Tail 6
            throw 'dedicated Pulsar failed'
        }
        Write-Output "HC03 broker ready on 26691"
        Invoke-HC03Test $Name $Pattern
    } finally {
        if (!$b.HasExited) {
            Stop-Process -InputObject $b
            if (!$b.WaitForExit(10000)) { throw 'Pulsar shutdown timeout' }
        }
    }
}

$listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,23491)
try { $listener.Start() } finally { $listener.Stop() }
& "$bin/mysqld.exe" --no-defaults --initialize-insecure "--datadir=$data" --console > "$run/init.log" 2>&1
if ($LASTEXITCODE -ne 0) { throw 'MySQL initialization failed' }
$id = ((Get-Content "$data/auto.cnf" | Where-Object {$_ -match '^server-uuid='}) -split '=')[1]
if ($id -notmatch '^[0-9a-f-]{36}$') {throw 'Missing new server UUID'}
$env:HC03_UUID = $id
$mysqlArguments = @(
    '--no-defaults', "--datadir=$data", '--bind-address=127.0.0.1', '--port=23491',
    '--mysqlx=OFF', "--log-error=$run\hc03.err", '--innodb-buffer-pool-size=384M', '--performance-schema=ON'
)
$client = @('--no-defaults','--connect-timeout=2','--protocol=tcp','-h127.0.0.1','-P23491','-uroot')
$ok = $false
$p = Start-Process -WindowStyle Hidden -PassThru -FilePath "$bin/mysqld.exe" -ArgumentList $mysqlArguments
try {
    Start-Sleep -Milliseconds 1400
    for ($i = 0; $i -lt 45; $i++) {
        if ($p.HasExited) {
            Get-Content "$run/hc03.err" -Tail 4
            throw 'MySQL startup failed'
        }
        Start-Sleep -Milliseconds 250
        $v = & "$bin/mysql.exe" @client -N -B --raw -e "SELECT @@server_uuid,@@port,@@datadir,@@version,@@bind_address" 2>$null
        if ($LASTEXITCODE -eq 0) { break }
    }
    if (!$v -or $p.HasExited) { throw 'MySQL not ready' }
    $items = $v.Split([char]9)
    if ($items[0] -ne $id -or $items[1] -ne '23491' -or $items[2].TrimEnd('\') -ne $data -or
        $items[3] -ne '8.4.7' -or $items[4] -ne '127.0.0.1') { throw "wrong instance $v" }
    $ok = $true
    $v | Tee-Object -FilePath "$run/instance.txt" -Append
    $env:SLG_TEST_DSN = 'root@tcp(127.0.0.1:23491)/?parseTime=true&loc=UTC'
    if ($Phase -in 'All','Base') {Invoke-HC03Test base '^TestHC03(Smoke|Base)$'}
    if ($Phase -eq 'Preflight') {Invoke-HC03Broker preflight '^TestHC03Preflight$'}
    if ($Phase -in 'All','Multi') {Invoke-HC03Test multi '^TestHC03Matrix$/^multi-'}
    if ($Phase -in 'All','Broker') {Invoke-HC03Broker broker '^TestHC03Matrix$/^broker'}
    if ($Phase -in 'All','Mix') {Invoke-HC03Test mix '^TestHC03Matrix$/^mix$'}
    if ($Phase -in 'All','Sustained') {Invoke-HC03Test sustained '^TestHC03Matrix$/^sustained'}
} finally {
    if (!$ok -and !$p.HasExited) { Stop-Process -InputObject $p }
    if ($ok -and !$p.HasExited) {
        & "$bin/mysql.exe" @client -N -B -e "SHOW DATABASES"
        & "$bin/mysqladmin.exe" @client shutdown
        if (!$p.WaitForExit(20000)) { throw 'MySQL shutdown timeout' }
        Get-Content "$run/hc03.err" -Tail 2
    }
}
