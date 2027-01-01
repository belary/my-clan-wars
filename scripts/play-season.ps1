# Four loopback-only development identities in a dedicated MySQL instance.
param(
    [ValidateSet('Start','Stop','Status')][string]$Action = 'Start',
    [ValidateRange(24,8760)][int]$Hours = 168,
    [switch]$EnableSpeedAndGold
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$session = Join-Path $repo '.local\season-play'
$data = Join-Path $session 'mysql-data'
$mysqlRoot = Join-Path $repo '.local\mysql\mysql-8.4.7-winx64'
$mysqld = Join-Path $mysqlRoot 'bin\mysqld.exe'
$mysql = Join-Path $mysqlRoot 'bin\mysql.exe'
$game = Join-Path $session 'mist-season.exe'
$accountsPath = Join-Path $session 'accounts.json'
$dbPort = 13319
$database = 'slg_season_play'
$dbArgs = @('--no-defaults','--protocol=TCP','-h127.0.0.1',"-P$dbPort",'-uroot','--batch','--skip-column-names')

function Get-SeasonProcess($Port, $Executable, $Marker) {
    $listener = Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue
    if (!$listener) { return }
    $proc = Get-CimInstance Win32_Process -Filter "ProcessId=$($listener[0].OwningProcess)"
    $cmdLine = ([string]$proc.CommandLine).Replace('\','/')
    if ($proc.ExecutablePath -ne $Executable -or !$cmdLine.Contains($Marker.Replace('\','/'))) {
        throw "Port $Port belongs to a different process."
    }
    return $proc
}

$ports = 18018..18021
if ($Action -ne 'Start') {
    foreach ($port in $ports) {
        $proc = Get-SeasonProcess $port $game (Join-Path $session "account-$port.yaml")
        if ($proc) {
            if ($Action -eq 'Stop') { Stop-Process -Id $proc.ProcessId }
            else { Write-Output "Game $port running." }
        }
    }
    $proc = Get-SeasonProcess $dbPort $mysqld $data
    if ($proc -and $Action -eq 'Stop') {
        & (Join-Path $mysqlRoot 'bin\mysqladmin.exe') --no-defaults --protocol=TCP --host=127.0.0.1 "--port=$dbPort" --user=root shutdown
        if ($LASTEXITCODE) { throw 'Season MySQL shutdown failed.' }
    }
    if ($proc -and $Action -eq 'Status') { Write-Output "Season MySQL $dbPort running." }
    if (Test-Path -LiteralPath $accountsPath) { Write-Output "Local credentials file $accountsPath" }
    return
}

if (!(Test-Path -LiteralPath $mysqld -PathType Leaf)) { throw 'MySQL 8.4.7 binaries required in .local/mysql. See the startup guide.' }
if (Test-Path -LiteralPath $accountsPath) {
    $accounts = @(Get-Content -LiteralPath $accountsPath -Raw | ConvertFrom-Json)
    if ($accounts.Count -ne 4) { throw 'Expected four saved season identities.' }
    Write-Output 'Resuming saved season. The original duration is retained.'
}

New-Item -ItemType Directory -Force $session | Out-Null
$running = @($ports | Where-Object { Get-SeasonProcess $_ $game (Join-Path $session "account-$_.yaml") })
if ($running.Count -gt 0 -and !$accounts) { throw 'Running session has no accounts file.' }
if ($EnableSpeedAndGold -and $running.Count -gt 0) { throw 'Stop the season processes before enabling the shared play clock.' }
if (!(Get-SeasonProcess $dbPort $mysqld $data)) {
    $serverArgs = @('--no-defaults',"--basedir=$($mysqlRoot.Replace('\','/'))","--datadir=$($data.Replace('\','/'))")
    if (!(Test-Path -LiteralPath (Join-Path $data 'mysql'))) {
        & $mysqld @serverArgs --initialize-insecure --console
        if ($LASTEXITCODE) { throw 'Season MySQL initialization failed.' }
    }
    $serverArgs += @('--bind-address=127.0.0.1',"--port=$dbPort",'--mysqlx=OFF',"--log-error=$session\mysql.log")
    Start-Process $mysqld -ArgumentList ($serverArgs | ForEach-Object { '"' + $_ + '"' }) -WindowStyle Hidden
}
$ready = $false
for ($i=0; $i -lt 30; $i++) {
    & $mysql @dbArgs -e 'SELECT 1' 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { $ready = $true; break }
    Start-Sleep -Seconds 1
}
if (!$ready -or !(Get-SeasonProcess $dbPort $mysqld $data)) { throw 'Season MySQL is unavailable.' }

$keys = @('SLG_DSN','SLG_DEV_TOKEN','SLG_PULSAR_URL','SLG_REDIS_ADDR','SLG_CITY_CACHE_FILE','SLG_FAULT_FILE','SLG_WORLD_NOTICE_KEY','GIN_MODE')
$previous = @{}
foreach ($key in $keys) { $previous[$key] = [Environment]::GetEnvironmentVariable($key); [Environment]::SetEnvironmentVariable($key,$null) }
Push-Location $repo
try {
    $env:GIN_MODE = 'release'
    $env:SLG_DSN = "root@tcp(127.0.0.1:$dbPort)/$database"
    $noticeKey = [byte[]]::new(32)
    $random = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $random.GetBytes($noticeKey) } finally { $random.Dispose() }
    $env:SLG_WORLD_NOTICE_KEY = ([BitConverter]::ToString($noticeKey)).Replace('-','').ToLowerInvariant()
    if (!$running.Count) {
        & go build -o $game .
        if ($LASTEXITCODE) { throw 'Could not build the local season server.' }
        & $mysql @dbArgs -e "CREATE DATABASE IF NOT EXISTS $database CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"
        if ($LASTEXITCODE) { throw 'Could not prepare season database.' }
        & $game -action migrate
        if ($LASTEXITCODE) { throw 'Season database migration failed.' }
    }
    if (!$accounts) {
        $accounts = @()
        for ($i=0; $i -lt $ports.Count; $i++) {
            $name = @('A','B','C','D')[$i]
            $json = & $game -action init-mist -world 'season-play' -player "season-$name" -season-hours $Hours
            if ($LASTEXITCODE) { throw "Could not prepare account $name." }
            $id = $json | ConvertFrom-Json
            if ($id.world_id -notmatch '^[1-9][0-9]*$' -or $id.player_id -notmatch '^[1-9][0-9]*$') { throw 'Invalid season IDs.' }
            $accounts += [pscustomobject]@{
                name=$name
                player_id=$id.player_id
                url="http://127.0.0.1:$($ports[$i])/play/?world=$($id.world_id)&faction=$($id.faction_id)"
                token=[guid]::NewGuid().ToString('N')
            }
        }
        & $mysql @dbArgs $database -e "UPDATE game_world SET training_enabled=1,march_enabled=1 WHERE name='season-play'"
        if ($LASTEXITCODE) { throw 'Could not open season gameplay.' }
        $accounts | ConvertTo-Json | Set-Content -LiteralPath $accountsPath -Encoding utf8
    }
    if ($EnableSpeedAndGold) {
        $world = & $mysql @dbArgs "--database=$database" --execute="SELECT id FROM game_world WHERE name='season-play' AND status=1 AND cache_mode='DB_ONLY' AND speed_multiplier=1 AND end_at IS NULL AND (SELECT COUNT(*) FROM game_world)=1"
        if ($LASTEXITCODE -or @($world).Count -ne 1 -or $world -notmatch '^[1-9][0-9]*$') { throw 'Expected the isolated season world.' }
        $preview = & $game -action gold-preview -world-id $world
        if ($LASTEXITCODE) { throw 'Season gold preview failed.' }
        $policy = $preview | ConvertFrom-Json
        if ($policy.revision -eq '0') {
            $publish = "INSERT INTO world_gold_policy(world_id,revision,grant_enabled,spend_enabled,grant_batch,quote_version) SELECT $world,1,1,0,'mist-season-welcome-v1','mist-finish-v1' WHERE NOT EXISTS(SELECT 1 FROM gold_wallet WHERE world_id=$world) AND NOT EXISTS(SELECT 1 FROM gold_ledger WHERE world_id=$world)"
            & $mysql @dbArgs "--database=$database" "--execute=$publish"
            if ($LASTEXITCODE) { throw 'Season grant policy setup failed.' }
            $preview = & $game -action gold-preview -world-id $world
            if ($LASTEXITCODE) { throw 'Season gold preview failed.' }
            $policy = $preview | ConvertFrom-Json
        }
        if ($policy.batch -ne 'mist-season-welcome-v1' -or !$policy.grant_enabled) { throw 'Unexpected season gold policy.' }
        if (!$policy.spend_enabled) {
            & $game -action gold-backfill -world-id $world -gold-revision $policy.revision
            if ($LASTEXITCODE) { throw 'Season gold backfill failed.' }
            & $game -action gold-enable-spend -world-id $world -gold-revision $policy.revision
            if ($LASTEXITCODE) { throw 'Could not enable season gold spending.' }
        }
        & $game -action gold-audit -world-id $world
        if ($LASTEXITCODE) { throw 'Season gold audit failed.' }
        $clock = & $mysql @dbArgs "--database=$database" --execute="SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='dev_play_clock'"
        if ($LASTEXITCODE) { throw 'Could not check the season clock.' }
        if ($clock -eq '0') {
            Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'local-play-clock.sql') | & $mysql @dbArgs "--database=$database"
            if ($LASTEXITCODE) { throw 'Could not initialize the season clock.' }
        }
    }
    for ($i=0; $i -lt $ports.Count; $i++) {
        $port = $ports[$i]
        $config = Join-Path $session "account-$port.yaml"
        if ($port -notin $running) {
            $worker = if ($i -eq 0) { 'true' } else { 'false' }
            @("addr: 127.0.0.1:$port","worker: $worker",'city_actors: true','world_notices_enabled: true','encyclopedia_enabled: true') |
                Set-Content -LiteralPath $config -Encoding ascii
            $env:SLG_DEV_TOKEN = $accounts[$i].token
            $arguments = @('-action','serve','-config',"`"$config`"",'-player-id',$accounts[$i].player_id)
            Start-Process $game -ArgumentList $arguments -WorkingDirectory $repo -WindowStyle Hidden `
                -RedirectStandardOutput (Join-Path $session "game-$port.out.log") -RedirectStandardError (Join-Path $session "game-$port.err.log")
        }
    }
    foreach ($port in $ports) {
        $healthy = $false
        for ($i=0; $i -lt 20; $i++) {
            try { $healthy = (Invoke-WebRequest "http://127.0.0.1:$port/healthCheck" -TimeoutSec 2).StatusCode -eq 200 } catch {}
            if ($healthy) { break }
            Start-Sleep -Seconds 1
        }
        if (!$healthy) { throw "Account server on port $port did not become ready. See .local/season-play logs." }
    }
    $accounts | Select-Object name,url
    Write-Output "Tokens are in $accountsPath"
} finally {
    Pop-Location
    foreach ($key in $keys) { [Environment]::SetEnvironmentVariable($key,$previous[$key]) }
}
