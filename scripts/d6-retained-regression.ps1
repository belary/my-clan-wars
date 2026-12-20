# Creates one NEW retained test database on the already owned 13326 instance.
# Never points application roles at it; never drops databases or rewrites old receipts.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Directory)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Directory=(Resolve-Path -LiteralPath $Directory).Path
if(!$Directory.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Retained result directory outside owned D6 root'}
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.run -notmatch '^[a-f0-9]{32}$' -or $d.database -cne ('slg_test_'+$d.run.Substring(0,16)) -or $d.port -ne 13326){throw 'Original database receipt mismatch'}
$process=Get-CimInstance Win32_Process -Filter "ProcessId=$($d.processId)"
if($process.CommandLine -notlike ('*'+$d.directory+'*') -or $process.ExecutablePath -ne (Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysqld.exe')){throw 'Original MySQL process mismatch'}
$client=Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysql.exe'
$run=[guid]::NewGuid().ToString('N')
$database='slg_test_'+$run.Substring(0,16)
$receipt=Join-Path $Directory ("retained-$run.json")
$report=Join-Path $Directory ("retained-$run-result.json")
$previous=@{};foreach($name in 'MYSQL_PWD','SLG_D65_RETAIN_DSN','SLG_D65_RETAIN_RECEIPT'){$previous[$name]=[Environment]::GetEnvironmentVariable($name,'Process')}
Push-Location $repo
try{
 $env:MYSQL_PWD=$d.rootPassword
 $server=(& $client --no-defaults --protocol=TCP --host=127.0.0.1 --port=13326 -u root -N -B --execute='SELECT @@server_uuid;') -join ''
 if($LASTEXITCODE -or $server -notmatch '^[a-f0-9-]{36}$'){throw 'Owned MySQL identity read failed'}
 @{run=$run;database=$database;originalDatabase=$d.database;serverUUID=$server;output=$report;stage='creating';retained=$true;cleanup='not authorized'} | ConvertTo-Json | Set-Content -LiteralPath $receipt -Encoding UTF8
 & $client --no-defaults --protocol=TCP --host=127.0.0.1 --port=13326 -u root --execute="CREATE DATABASE $database CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
 if($LASTEXITCODE){throw 'Fresh retained database creation failed; preserve receipt'}
 $record=Get-Content -LiteralPath $receipt -Raw | ConvertFrom-Json;$record.stage='created-empty';$record | ConvertTo-Json | Set-Content -LiteralPath $receipt -Encoding UTF8
 $env:SLG_D65_RETAIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$database"
 $env:SLG_D65_RETAIN_RECEIPT=$receipt
 & go test ./services -run '^TestD65RetainedCompatibility$' -count=1 -json | Set-Content -LiteralPath (Join-Path $Directory "retained-$run-tests.jsonl")
 $testExit=$LASTEXITCODE
 $record.stage='failed-retained';if(!$testExit){$record.stage='passed-retained'}
 $record | ConvertTo-Json | Set-Content -LiteralPath $receipt -Encoding UTF8
 $events=Get-Content -LiteralPath (Join-Path $Directory "retained-$run-tests.jsonl") | ForEach-Object {$_ | ConvertFrom-Json}
 $events | Where-Object {$_.Test -and $_.Action -in 'pass','fail','skip'} | Group-Object Action | Select-Object Name,Count
 if($testExit){$events | Where-Object Action -eq 'output' | ForEach-Object {Write-Host $_.Output -NoNewline};throw 'Retained compatibility regression failed; no cleanup performed'}
 Write-Output "Retained local compatibility regression passed; receipt=$receipt"
}finally{foreach($name in $previous.Keys){[Environment]::SetEnvironmentVariable($name,$previous[$name],'Process')};Pop-Location}
