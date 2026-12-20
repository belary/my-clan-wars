# Read-only D6.5 audit. Never starts, initializes, drains or cleans an environment.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$OriginalManifest,
 [Parameter(Mandatory)][string]$FaultManifest,[string]$Directory)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.run -notmatch '^[a-f0-9]{32}$' -or $d.database -cne ('slg_test_'+$d.run.Substring(0,16)) -or $d.port -ne 13326 -or [IO.Path]::GetFullPath($d.directory) -ne (Join-Path $work ('mysql-'+$d.run))){throw 'Database ownership mismatch'}
$mysql=Get-CimInstance Win32_Process -Filter "ProcessId=$($d.processId)"
if($mysql.ExecutablePath -ne (Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysqld.exe') -or $mysql.CommandLine -notlike ('*'+$d.directory+'*')){throw 'Recorded MySQL process ownership mismatch'}
foreach($role in 'api','worker'){
 $receipt=Get-Content -LiteralPath (Join-Path $work "host-$role.json") -Raw | ConvertFrom-Json
 $p=Get-CimInstance Win32_Process -Filter "ProcessId=$($receipt.processId)"
 if($p.ExecutablePath -ne $receipt.executable -or $p.CommandLine -notlike ('*'+$receipt.config+'*') -or $receipt.faults){throw 'Host application ownership mismatch'}
}
if(!$Directory){$Directory=Join-Path $work ('closure-'+[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))}
$Directory=[IO.Path]::GetFullPath($Directory)
if(!$Directory.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Closure output must stay under owned D6 directory'}
New-Item -ItemType Directory -Path $Directory -Force | Out-Null
$planFile=Join-Path $Directory ('plan-'+[guid]::NewGuid().ToString('N')+'.json')
@{OriginalManifest=(Resolve-Path -LiteralPath $OriginalManifest).Path;FaultManifest=(Resolve-Path -LiteralPath $FaultManifest).Path;FirstOrder=(Join-Path $work 'order-first.json')} | ConvertTo-Json | Set-Content -LiteralPath $planFile -Encoding UTF8
function SampleBroker {
 $b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw | ConvertFrom-Json
 if($b.host -ne $d.host -or $b.adminPort -ne 18080 -or $b.topic -notmatch '^persistent://public/default/d6-[a-f0-9]{32}$'){throw 'Unexpected broker receipt'}
 $s=Invoke-RestMethod -Uri "http://$($b.host):18080/admin/v2/persistent/$($b.topic.Substring(13))/stats" -TimeoutSec 3
 $subscription=$s.subscriptions.PSObject.Properties[$b.subscription].Value
 if(!$subscription){throw 'Owned subscription missing'}
 return @{utc=[DateTime]::UtcNow.ToString('o');consumers=@($subscription.consumers).Count;backlog=$subscription.msgBacklog;unacked=$subscription.unackedMessages;redeliveryRatePerSecond=$subscription.msgRateRedeliver;topicMessagesInCurrentBrokerLifetime=$s.msgInCounter;topicMessagesOutCurrentBrokerLifetime=$s.msgOutCounter;historicalDuplicateWakeups='unverified; current broker counters cannot reconstruct pre-recovery history'}
}
$samples=@(SampleBroker)
$previous=$env:SLG_D6_ADMIN_DSN
Push-Location $repo
try{
 $env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
 & go run ./scripts/d6-mixed -config (Join-Path $work 'entry.json') -closure-plan $planFile
 $code=$LASTEXITCODE
 $samples+=SampleBroker
 $observationFile=Join-Path $Directory 'broker-observations.json'
 if(Test-Path -LiteralPath $observationFile){Copy-Item -LiteralPath $observationFile -Destination (Join-Path $Directory ('broker-observations-history-'+[guid]::NewGuid().ToString('N')+'.json'))}
 $samples | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $observationFile
 if($code){throw 'Read-only D6.5 audit failed; preserve results and environment'}
 foreach($sample in $samples){if($sample.consumers -ne 2 -or $sample.backlog -ne 0 -or $sample.unacked -ne 0){throw 'Broker has unresolved observations; report separately'}}
 @{directory=$Directory;plan=$planFile} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $work 'closure-current.json')
 Write-Output "Read-only closure completed; broker samples=$($samples.Count); evidence=$Directory"
}finally{$env:SLG_D6_ADMIN_DSN=$previous;Pop-Location}
