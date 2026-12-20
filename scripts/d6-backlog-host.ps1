# Fault actions limited to the recorded owned broker/metadata and Worker roles.
[CmdletBinding()]
param([Parameter(Mandatory)][ValidateSet('PauseWorkers','CrashBroker','StartBroker','ResumeWorkers')][string]$Action,
 [Parameter(Mandatory)][string]$Evidence)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Evidence=(Resolve-Path -LiteralPath $Evidence).Path
if(!$Evidence.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Evidence outside owned D6 directory'}
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.port -ne 13326 -or $d.guest -ne '172.20.178.134'){throw 'Unexpected D6 environment'}
$sshOptions=@('-i',(Join-Path $work 'ssh\id_ed25519'),'-o',('UserKnownHostsFile='+(Join-Path $work 'ssh\known_hosts')),'-o','StrictHostKeyChecking=yes','-o','BatchMode=yes','-o','ConnectTimeout=5')
function Guest([string]$Command){
 $output=& ssh @sshOptions "d6@$($d.guest)" ('set -eu; '+$Command)
 if($LASTEXITCODE){throw 'Owned guest action failed'}
 return $output
}
function WorkersStopped {
 $r=Get-Content -LiteralPath (Join-Path $work 'host-worker.json') -Raw | ConvertFrom-Json
 $p=Get-CimInstance Win32_Process -Filter "ProcessId=$($r.processId)"
 if(($p -and $p.ExecutablePath -eq $r.executable) -or (Get-NetTCPConnection -State Listen -LocalPort 18082 -ErrorAction SilentlyContinue)){throw 'Host Worker still running'}
 $state=(Guest 'systemctl is-active slg-worker || true') -join ''
 if($state.Trim() -ne 'inactive'){throw 'Guest Worker not inactive'}
}
switch($Action){
 'PauseWorkers' {
  $worker=Get-Content -LiteralPath (Join-Path $work 'host-worker.json') -Raw | ConvertFrom-Json
  $p=Get-CimInstance Win32_Process -Filter "ProcessId=$($worker.processId)"
  if($p.ExecutablePath -ne $worker.executable -or $p.CommandLine -notlike ('*'+$worker.config+'*')){throw 'Host Worker ownership mismatch'}
  $guestHash=(Guest 'pid=$(systemctl show slg-worker -p MainPID --value); sudo sha256sum /proc/$pid/exe') -join ''
  if(!$guestHash.StartsWith('ad0f887b773c4d277623a9c3313a39184c13178041d8ec75b14c3367fd2cf9ea')){throw 'Guest Worker is not recorded ordinary V1'}
  Copy-Item -LiteralPath (Join-Path $work 'host-worker.json') -Destination (Join-Path $Evidence 'host-worker.before.json')
  & (Join-Path $PSScriptRoot 'd6-fault-host.ps1') -Action Drain -TargetRole worker
  Guest 'sudo systemctl stop slg-worker' | Out-Null
  WorkersStopped
 }
 'CrashBroker' {
  WorkersStopped
  $b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw | ConvertFrom-Json
  if($b.metadataUrl -ne 'zk:127.0.0.1:12181' -or $b.host -ne $d.host -or $b.topic -notmatch '^persistent://public/default/d6-[a-f0-9]{32}$'){throw 'Unexpected persistent broker receipt'}
  $root=$work+'\'
  foreach($path in @($b.directory,$b.metadataDirectory)){if(![IO.Path]::GetFullPath($path).StartsWith($root,[StringComparison]::OrdinalIgnoreCase)){throw 'Broker storage ownership mismatch'}}
  $zk=Get-Content -LiteralPath (Join-Path $b.metadataDirectory 'process.json') -Raw | ConvertFrom-Json
  $java=Join-Path $repo '.local\jdk-21.0.13.1+2-jre\bin\java.exe'
  $targets=@(@{pid=$b.processId;marker=$b.directory},@{pid=$zk.processId;marker=$zk.config})
  foreach($target in $targets){$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($target.pid)";if($p.ExecutablePath -ne $java -or $p.CommandLine -notlike ('*'+$target.marker+'*')){throw 'Owned Java PID/path/arguments mismatch'}}
  $stamp=[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ')
  Copy-Item -LiteralPath (Join-Path $work 'broker.json') -Destination (Join-Path $Evidence "broker-before-crash-$stamp.json")
  foreach($target in $targets){Stop-Process -Id $target.pid -Force}
  @{utc=[DateTime]::UtcNow.ToString('o');brokerPID=$b.processId;metadataPID=$zk.processId;scope='force-exit owned broker and ZooKeeper; storage retained';workersStopped=$true} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $Evidence "crash-$stamp.json")
 }
 'StartBroker' {
  WorkersStopped
  & (Join-Path $PSScriptRoot 'd6-vm-broker-resume.ps1') -Action Start
 }
 'ResumeWorkers' {
  WorkersStopped
  $r=Get-Content -LiteralPath (Join-Path $Evidence 'host-worker.before.json') -Raw | ConvertFrom-Json
  & (Join-Path $PSScriptRoot 'd6-vm-host-start.ps1') -Role worker -ResumeExited -Binary $r.executable -InstanceId ('worker-a-v1-backlog-'+[DateTime]::UtcNow.ToString('HHmmssfff'))
  Guest 'sudo systemctl start slg-worker' | Out-Null
 }
}
Write-Output "Owned backlog action completed: $Action"
