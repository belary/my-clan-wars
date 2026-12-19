# Read-only observation of this owned D6 environment; excludes tokens and DSNs.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$OutputPath)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw|ConvertFrom-Json
if($b.topic -notmatch '^persistent://public/default/d6-[a-zA-Z0-9-]+$'){throw 'Unexpected owned topic'}
$topic=$b.topic.Substring('persistent://'.Length)
$stats=Invoke-RestMethod -Uri "http://$($b.host):18080/admin/v2/persistent/$topic/stats" -TimeoutSec 3
$subscription=$stats.subscriptions.PSObject.Properties[$b.subscription].Value
$nodes=@{}
foreach($n in @(@('A','http://127.0.0.1:18081/status'),@('B','http://172.20.178.134:18081/status'))){
 try{$response=Invoke-WebRequest -Uri $n[1] -TimeoutSec 2 -SkipHttpErrorCheck;$nodes[$n[0]]=@{http=[int]$response.StatusCode;status=($response.Content|ConvertFrom-Json)}}
 catch{$nodes[$n[0]]=@{http=0;transport_failure=$true}}
}
$entry=Invoke-RestMethod -Uri 'http://127.0.0.1:18445/status' -TimeoutSec 3
$record=[ordered]@{utc=[DateTime]::UtcNow.ToString('o');nodes=$nodes;entry=$entry;consumers=@($subscription.consumers).Count;backlog=$subscription.msgBacklog;unacked=$subscription.unackedMessages}
$record|ConvertTo-Json -Depth 10|Set-Content -LiteralPath $OutputPath -Encoding UTF8
Write-Output "Owned D6 observation saved; consumers=$($record.consumers) backlog=$($record.backlog) unacked=$($record.unacked)"
