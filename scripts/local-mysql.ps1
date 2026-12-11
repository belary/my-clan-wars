param(
    [ValidateSet('Start','Stop','Status')][string]$Action = 'Status'
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$localDir = Join-Path $repo '.local'
$version = '8.4.7'
$mysqlRoot = Join-Path $localDir "mysql\mysql-$version-winx64"
$serverExe = Join-Path $mysqlRoot 'bin\mysqld.exe'
$clientExe = Join-Path $mysqlRoot 'bin\mysql.exe'
$dataDir = Join-Path $localDir 'mysql-data'

if ($Action -eq 'Status') {
    Get-NetTCPConnection -State Listen -LocalPort 13316 -ErrorAction SilentlyContinue
    exit 0
}
if ($Action -eq 'Stop') {
    # Only stop the executable and datadir created by this script, never another MySQL service.
    $processes = Get-CimInstance Win32_Process -Filter "Name='mysqld.exe'" | Where-Object {
        $_.ExecutablePath -eq $serverExe -and $_.CommandLine.Replace('\','/').Contains($dataDir.Replace('\','/'))
    }
    if (-not $processes) { Write-Output 'Task-local MySQL is already stopped.'; exit 0 }
    $adminExe = Join-Path $mysqlRoot 'bin\mysqladmin.exe'
    & $adminExe --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root shutdown
    if ($LASTEXITCODE -ne 0) { throw 'Task-local MySQL shutdown failed.' }
    exit 0
}
if (Get-NetTCPConnection -State Listen -LocalPort 13316 -ErrorAction SilentlyContinue) {
    $processes = Get-CimInstance Win32_Process -Filter "Name='mysqld.exe'" | Where-Object {
        $_.ExecutablePath -eq $serverExe -and $_.CommandLine.Replace('\','/').Contains($dataDir.Replace('\','/'))
    }
    if (-not $processes) { throw 'Port 13316 is occupied by another process; no changes made.' }
    Write-Output 'Task-local MySQL is already running.'
    exit 0
}
New-Item -ItemType Directory -Force (Join-Path $localDir 'downloads') | Out-Null
if (-not (Test-Path -LiteralPath $serverExe)) {
    $archive = Join-Path $localDir "downloads\mysql-$version-winx64.zip"
    if (-not (Test-Path -LiteralPath $archive)) {
        & curl.exe --fail --location --output $archive "https://cdn.mysql.com/archives/mysql-8.4/mysql-$version-winx64.zip"
        if ($LASTEXITCODE -ne 0) { throw 'MySQL download failed.' }
    }
    Expand-Archive -LiteralPath $archive -DestinationPath (Join-Path $localDir 'mysql') -Force
}
if (-not (Test-Path -LiteralPath (Join-Path $dataDir 'mysql'))) {
    & $serverExe --no-defaults --initialize-insecure "--basedir=$($mysqlRoot.Replace('\','/'))" "--datadir=$($dataDir.Replace('\','/'))" --console
    if ($LASTEXITCODE -ne 0) { throw 'MySQL initialization failed; inspect .local before retrying.' }
}
$serverArgs = @('--no-defaults',"--basedir=$($mysqlRoot.Replace('\','/'))", "--datadir=$($dataDir.Replace('\','/'))",'--bind-address=127.0.0.1','--port=13316','--mysqlx=OFF',"--log-error=$($localDir.Replace('\','/'))/mysql-error.log")
Start-Process -FilePath $serverExe -ArgumentList $serverArgs -WindowStyle Hidden | Out-Null
for ($attempt=0; $attempt -lt 30; $attempt++) {
    & $clientExe --no-defaults --protocol=TCP --host=127.0.0.1 --port=13316 -u root --execute='SELECT 1' 2>$null
    if ($LASTEXITCODE -eq 0) { Write-Output 'Local test MySQL ready on 127.0.0.1:13316.'; exit 0 }
    Start-Sleep -Seconds 1
}
throw 'MySQL did not become ready; inspect .local/mysql-error.log.'
