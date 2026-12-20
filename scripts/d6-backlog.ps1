# Existing instance/topic/subscription only. No preparation, deletion or cursor reset.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Directory)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Directory=(Resolve-Path -LiteralPath $Directory).Path
if(!$Directory.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Evidence outside owned D6 directory'}
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.run -notmatch '^[a-f0-9]{32}$' -or $d.database -cne ('slg_test_'+$d.run.Substring(0,16)) -or $d.port -ne 13326){throw 'Owned database receipt mismatch'}
$mysql=Get-CimInstance Win32_Process -Filter "ProcessId=$($d.processId)"
if($mysql.CommandLine -notlike ('*'+$d.directory+'*') -or $mysql.ExecutablePath -ne (Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysqld.exe')){throw 'Owned database process mismatch'}
$b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw | ConvertFrom-Json
if($b.host -ne $d.host -or $b.metadataUrl -ne 'zk:127.0.0.1:12181'){throw 'Persistent broker receipt mismatch'}
$response=Invoke-WebRequest -Uri "http://$($b.host):18080/admin/v2/namespaces/public/default/messageTTL" -TimeoutSec 3
$raw=$response.Content;if($raw -is [byte[]]){$raw=[Text.Encoding]::UTF8.GetString($raw)}
$namespaceTTL=$null
if(![string]::IsNullOrWhiteSpace([string]$raw) -and ([string]$raw).Trim() -ne 'null'){$namespaceTTL=[int]($raw | ConvertFrom-Json)}
$defaultLine=@(Get-Content -LiteralPath $b.config | Where-Object {$_ -match '^ttlDurationDefaultInSeconds=\d+$'})
if($defaultLine.Count -ne 1){throw 'Broker default TTL not explicitly recorded'}
$defaultTTL=[int]($defaultLine[0] -split '=')[1]
$ttl=$defaultTTL;if($null -ne $namespaceTTL){$ttl=$namespaceTTL}
if($ttl -ne 0 -and $ttl -lt 600){throw 'Effective TTL too short for this recovery test; do not change policy automatically'}
$strict=@(Get-Content -LiteralPath $b.config | Where-Object {$_ -eq 'delayedDeliveryDeliverAtTimeStrict=true'})
if(!$strict.Count){throw 'Strict delayed delivery not recorded'}
@{namespaceMessageTTLSeconds=$namespaceTTL;brokerDefaultTTLSeconds=$defaultTTL;effectiveTTLSeconds=$ttl;strictDelayedDelivery=$true;utc=[DateTime]::UtcNow.ToString('o')} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $Directory 'delivery-policy.json')
$previous=$env:SLG_D6_ADMIN_DSN
Push-Location $repo
try{
 $env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
 & go run ./scripts/d6-mixed -config (Join-Path $work 'entry.json') -backlog-directory $Directory
 if($LASTEXITCODE){throw 'Backlog recovery failed; preserve storage and result; inspect Worker state before restoration'}
}finally{$env:SLG_D6_ADMIN_DSN=$previous;Pop-Location}
