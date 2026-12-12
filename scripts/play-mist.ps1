# Local, single-player development world. Never reuse an ambient DSN or token.
[CmdletBinding(DefaultParameterSetName='Portable')]
param(
    [Parameter(ParameterSetName='Portable')]
    [ValidatePattern('^(slg_mist_play|slg_test_[a-f0-9]{32})$')]
    [string]$Database='slg_mist_play',
    [Parameter(ParameterSetName='Local', Mandatory)]
    [switch]$Local3308
)
$ErrorActionPreference = 'Stop'
$previousDsn = $env:SLG_DSN
$previousToken = $env:SLG_DEV_TOKEN
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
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
        $env:SLG_DSN = "root@tcp(127.0.0.1:13316)/$Database"
        & $mysql --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root "--execute=CREATE DATABASE IF NOT EXISTS $Database CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"
        if ($LASTEXITCODE) { throw 'Could not prepare the local play database.' }
    }
    $env:SLG_DEV_TOKEN = [guid]::NewGuid().ToString('N')
    & .\.local\mist-play.exe -action migrate-mist
    if ($LASTEXITCODE) { throw 'Migration failed. Inspect the local play database before retrying.' }
    $ids = & .\.local\mist-play.exe -action init-mist -world mist-play -player mist-player
    if ($LASTEXITCODE) { throw 'Mist world initialization failed.' }
    $ids = $ids | ConvertFrom-Json
    Write-Host "http://127.0.0.1:8081/play/?world=$($ids.world_id)&faction=$($ids.faction_id)"
    Write-Host "Local development token (private, this session only): $env:SLG_DEV_TOKEN"
    & .\.local\mist-play.exe -action serve -player-id $ids.player_id
} finally {
    $env:SLG_DSN = $previousDsn
    $env:SLG_DEV_TOKEN = $previousToken
    Pop-Location
}
