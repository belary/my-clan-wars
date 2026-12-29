# Local, single-player development world. Never reuse an ambient DSN or token.
[CmdletBinding(DefaultParameterSetName='Portable')]
param(
    [Parameter(ParameterSetName='Portable')]
    [ValidatePattern('^(slg_mist_play|slg_test_[a-f0-9]{32})$')]
    [string]$Database='slg_mist_play',
    [Parameter(ParameterSetName='Camps', Mandatory)]
    [switch]$Camps,
    [Parameter(ParameterSetName='Camps')]
    [ValidateRange(1,255)]
    [int]$ScoutLimit,
    [Parameter(ParameterSetName='Camps')]
    [ValidateRange(1,255)]
    [int]$AttackLimit,
    [Parameter(ParameterSetName='Local', Mandatory)]
    [switch]$Local3308
)
$ErrorActionPreference = 'Stop'
$previousDsn = $env:SLG_DSN
$previousToken = $env:SLG_DEV_TOKEN
$previousPulsar = $env:SLG_PULSAR_URL
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $playDatabase = $Database
    $worldName = 'mist-play'
    $playerName = 'mist-player'
    if ($Camps) {
        $playDatabase = 'slg_mist_camps'
        $worldName = 'mist-camps'
        $playerName = 'mist-camps-player'
        $env:SLG_PULSAR_URL = ''
    }
    if (Get-NetTCPConnection -State Listen -LocalPort 8081 -ErrorAction SilentlyContinue) {
        throw 'Port 8081 is busy. Stop the previous local game server first.'
    }
    & go build -o .local/mist-play.exe .
    if ($LASTEXITCODE) { throw 'Could not build the game server.' }
    if ($Local3308) {
        $password = Read-Host 'MySQL root password (127.0.0.1:3308/my_clan_wars)' -AsSecureString
        $env:SLG_DSN = 'root:' + [System.Net.NetworkCredential]::new('', $password).Password + '@tcp(127.0.0.1:3308)/my_clan_wars'
        $password.Dispose()
    } else {
        & .\scripts\local-mysql.ps1 -Action Start
        $mysql = '.\.local\mysql\mysql-8.4.7-winx64\bin\mysql.exe'
        $env:SLG_DSN = "root@tcp(127.0.0.1:13316)/$playDatabase"
        & $mysql --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root "--execute=CREATE DATABASE IF NOT EXISTS $playDatabase CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"
        if ($LASTEXITCODE) { throw 'Could not prepare the local play database.' }
    }
    $env:SLG_DEV_TOKEN = [guid]::NewGuid().ToString('N')
    & .\.local\mist-play.exe -action migrate-mist
    if ($LASTEXITCODE) { throw 'Migration failed. Inspect the local play database before retrying.' }
    $ids = & .\.local\mist-play.exe -action init-mist -world $worldName -player $playerName
    if ($LASTEXITCODE) { throw 'Mist world initialization failed.' }
    $ids = $ids | ConvertFrom-Json
    if ($Camps) {
        if ($ids.world_id -notmatch '^[1-9][0-9]*$') { throw 'Invalid camp world ID.' }
        $mysqlArgs = @('--no-defaults', '--protocol=TCP', '--host=127.0.0.1', '--port=13316', '-u', 'root', $playDatabase)
        # Unspecified limits keep the saved world policy, including on restart.
        $limits = ''
        if ($PSBoundParameters.ContainsKey('ScoutLimit')) { $limits += ",scout_limit=$ScoutLimit" }
        if ($PSBoundParameters.ContainsKey('AttackLimit')) { $limits += ",attack_limit=$AttackLimit" }
        & $mysql @mysqlArgs --execute="UPDATE game_world SET training_enabled=1,march_enabled=1$limits WHERE id=$($ids.world_id) AND name='mist-camps'"
        if ($LASTEXITCODE) { throw 'Could not enable camp play.' }
        $clockReady = & $mysql @mysqlArgs --skip-column-names --execute="SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='dev_play_clock'"
        if ($LASTEXITCODE) { throw 'Could not check the local game clock.' }
        if ($clockReady -eq '0') {
            Get-Content -Raw -LiteralPath .\scripts\local-play-clock.sql | & $mysql @mysqlArgs
            if ($LASTEXITCODE) { throw 'Could not prepare the local game clock.' }
        }
    }
    Write-Host "http://127.0.0.1:8081/play/?world=$($ids.world_id)&faction=$($ids.faction_id)"
    Write-Host "Local development token (private, this session only): $env:SLG_DEV_TOKEN"
    & .\.local\mist-play.exe -action serve -player-id $ids.player_id
} finally {
    $env:SLG_DSN = $previousDsn
    $env:SLG_DEV_TOKEN = $previousToken
    $env:SLG_PULSAR_URL = $previousPulsar
    Pop-Location
}
