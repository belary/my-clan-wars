# E1 uses only the already-owned D6 environment. It never starts dependencies,
# installs applications, changes identities, drops data, or touches 3308/6379.
[CmdletBinding()]
param([ValidateSet('Prepare','Run','Audit')][string]$Action,
 [Parameter(Mandatory)][string]$Directory,
 [ValidateRange(1,10000)][int]$ReadRate=50,
 [ValidateRange(1,40)][int]$WriteRate=5)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Directory=[IO.Path]::GetFullPath($Directory)
if(!$Directory.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'E1 directory outside owned workspace'}
$d=Get-Content (Join-Path $work 'database.json') -Raw|ConvertFrom-Json
if($d.port -ne 13326 -or $d.run -notmatch '^[a-f0-9]{32}$' -or $d.database -ne ('slg_test_'+$d.run.Substring(0,16)) -or [IO.Path]::GetFullPath($d.directory) -ne (Join-Path $work ('mysql-'+$d.run))){throw 'MySQL receipt mismatch'}
$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($d.processId)"
if($p.ExecutablePath -ne (Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysqld.exe') -or $p.CommandLine -notlike ('*'+$d.directory+'*')){throw 'MySQL process ownership mismatch'}
$b=Get-Content (Join-Path $work 'broker.json') -Raw|ConvertFrom-Json
$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($b.processId)"
if($b.instance -ne '5807a1151ad74b2b9a9ee4e3ea768348' -or $b.metadataUrl -ne 'zk:127.0.0.1:12181' -or $p.CommandLine -notlike ('*'+$b.config+'*')){throw 'Broker ownership mismatch'}
$stats=Invoke-RestMethod "http://$($b.host):$($b.adminPort)/admin/v2/persistent/$($b.topic.Substring(13))/stats" -TimeoutSec 5
$sub=$stats.subscriptions.PSObject.Properties[$b.subscription].Value
if(!$sub -or @($sub.consumers).Count -ne 2 -or $sub.msgBacklog -ne 0 -or $sub.unackedMessages -ne 0){throw 'Original durable subscription not in expected baseline'}
foreach($role in 'api','worker'){
 $receipt=Get-Content (Join-Path $work "host-$role.json") -Raw|ConvertFrom-Json
 $p=Get-CimInstance Win32_Process -Filter "ProcessId=$($receipt.processId)"
 if($p.ExecutablePath -ne $receipt.executable -or $p.CommandLine -notlike ('*'+$receipt.config+'*') -or $receipt.faults){throw 'Host role ownership mismatch'}
}
Push-Location $repo
$previous=$env:SLG_D6_ADMIN_DSN
try{
 New-Item -ItemType Directory -Path $Directory -Force|Out-Null
 $env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
 $exe=Join-Path $Directory 'e1-driver.exe'
 if($Action -eq 'Prepare'){
  & go build -trimpath -buildvcs=false -o $exe ./scripts/d6-mixed
  if($LASTEXITCODE){throw 'E1 driver build failed'}
  & $exe -config (Join-Path $work 'entry.json') -e1-prepare $Directory -e1-reads $ReadRate -e1-writes $WriteRate
 }elseif($Action -eq 'Run'){
  if(!(Test-Path -LiteralPath $exe)){throw 'Prepared driver missing'}
  & $exe -config (Join-Path $work 'entry.json') -e1-run (Join-Path $Directory 'dataset-private.json')
 }else{
  $auditExe=Join-Path $Directory ('e1-audit-'+[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ')+'.exe')
  & go build -trimpath -buildvcs=false -o $auditExe ./scripts/d6-mixed
  if($LASTEXITCODE){throw 'Read-only audit build failed'}
  & $auditExe -config (Join-Path $work 'entry.json') -e1-audit (Join-Path $Directory 'dataset-private.json')
 }
 if($LASTEXITCODE){throw "E1 $Action failed; retain all evidence and data"}
}finally{$env:SLG_D6_ADMIN_DSN=$previous;Pop-Location}
