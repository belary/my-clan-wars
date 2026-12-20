# One role per call, only the existing owned Windows A / Ubuntu B rehearsal.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Packages,
 [Parameter(Mandatory)][ValidateSet('A','B')][string]$Node,
 [Parameter(Mandatory)][ValidateSet('api','worker')][string]$Role,
 [ValidateSet('v1','v2')][string]$Generation='v2',
 [switch]$RejectCandidate)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Packages=(Resolve-Path -LiteralPath $Packages).Path
if(!$Packages.StartsWith((Join-Path $work 'rolling')+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Package manifest outside owned rolling directory'}
if($RejectCandidate -and ($Node -ne 'B' -or $Role -ne 'api')){throw 'Rejected candidate is limited to B API'}
$manifest=Get-Content -LiteralPath $Packages -Raw | ConvertFrom-Json
$package=$manifest.packages.$Generation
if(!$package.archive -or ![IO.Path]::GetFullPath($package.archive).StartsWith((Split-Path $Packages)+'\',[StringComparison]::OrdinalIgnoreCase) -or (Get-FileHash -LiteralPath $package.archive).Hash.ToLowerInvariant() -cne $package.archiveHash){throw 'Package archive digest mismatch'}
foreach($platform in 'windows','linux'){
 $path=(Resolve-Path -LiteralPath $package.$platform).Path
 if(!$path.StartsWith((Split-Path $Packages)+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Package file escaped manifest directory'}
 if((Get-FileHash $path).Hash.ToLowerInvariant() -cne $package.($platform+'Hash')){throw 'Package digest mismatch'}
}
if(((& $package.windows -version) -join '').Trim() -cne $package.version){throw 'Package version mismatch'}
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.port -ne 13326 -or $d.database -notmatch '^slg_test_[a-f0-9]{16}$' -or $d.guest -ne '172.20.178.134'){throw 'Unexpected rehearsal ownership'}
$sshOptions=@('-i',(Join-Path $work 'ssh\id_ed25519'),'-o',('UserKnownHostsFile='+(Join-Path $work 'ssh\known_hosts')),'-o','StrictHostKeyChecking=yes','-o','BatchMode=yes','-o','ConnectTimeout=5')
function Guest([string]$Command){
 $result=& ssh @sshOptions "d6@$($d.guest)" ('set -eu; '+$Command)
 if($LASTEXITCODE){throw 'Owned guest command failed; inspect local operation evidence'}
 return $result
}
function Status([string]$TargetNode,[string]$TargetRole){
 $port=18081;if($TargetRole -eq 'worker'){$port=18082}
 if($TargetNode -eq 'B' -and $TargetRole -eq 'worker'){return ((Guest "curl -fsS --max-time 3 http://127.0.0.1:$port/status") | ConvertFrom-Json)}
 $hostAddress='127.0.0.1';if($TargetNode -eq 'B'){$hostAddress=$d.guest}
 return Invoke-RestMethod -Uri "http://$($hostAddress):$port/status" -TimeoutSec 3
}
function WaitRoute([string]$Want){
 for($i=0;$i -lt 60;$i++){
  $entry=Invoke-RestMethod http://127.0.0.1:18445/status -TimeoutSec 3
  if($entry.confirmed -and $entry.applied -ceq $Want){return}
  Start-Sleep -Milliseconds 250
 }
 throw 'Entry routing was not confirmed'
}
$other='A';if($Node -eq 'A'){$other='B'}
foreach($requiredRole in 'api','worker'){
 $healthy=Status $other $requiredRole
 if(!$healthy.ready -or $healthy.state -ne 'ready' -or $healthy.node_vs_db.state -ne 'ok' -or ($requiredRole -eq 'worker' -and ($healthy.broker_vs_db.state -ne 'ok' -or $healthy.broker_clock_blocked))){throw 'Surviving role is not fully ready'}
}
$id="$Role-$($Node.ToLowerInvariant())-$Generation-$([DateTime]::UtcNow.ToString('HHmmssfff'))"
$out=Join-Path (Split-Path $Packages) ("operation-$id.json")
$evidence=[ordered]@{started=[DateTime]::UtcNow.ToString('o');node=$Node;role=$Role;generation=$Generation;instance=$id;rejectedCandidate=[bool]$RejectCandidate;state='running';commit=$manifest.commit}
try{
 if($Node -eq 'B'){
  $current=(Guest "pid=`$(systemctl show slg-$Role -p MainPID --value); if [ `"`$pid`" != 0 ]; then exe=`$(sudo readlink -f /proc/`$pid/exe); case `"`$exe`" in /opt/slg/slg|/opt/slg/rolling/slg-*) sudo sha256sum /proc/`$pid/exe;; *) exit 17;; esac; else printf stopped; fi") -join ''
  if($current -ne 'stopped' -and !$current.StartsWith($manifest.packages.v1.linuxHash) -and !$current.StartsWith($manifest.packages.v2.linuxHash)){throw 'Guest running binary is not V1 or V2'}
  $remote="/opt/slg/rolling/slg-$($package.linuxHash)"
  Guest 'mkdir -p /home/d6/stage; chmod 700 /home/d6/stage' | Out-Null
  & scp @sshOptions $package.linux "d6@$($d.guest):/home/d6/stage/rolling-linux"
  if($LASTEXITCODE){throw 'Candidate transfer failed'}
  Guest "test `"`$(sha256sum /home/d6/stage/rolling-linux | cut -d ' ' -f 1)`" = '$($package.linuxHash)' && sudo mkdir -p /opt/slg/rolling && if test -e $remote; then test `"`$(sha256sum $remote | cut -d ' ' -f 1)`" = '$($package.linuxHash)'; else sudo install -o root -g root -m 755 /home/d6/stage/rolling-linux $remote; fi" | Out-Null
 }
 if($Role -eq 'api'){
  & (Join-Path $PSScriptRoot 'd6-entry.ps1') -Action Disable -Node $Node
  WaitRoute $other
  $evidence.excluded=[DateTime]::UtcNow.ToString('o')
 }
 if($Node -eq 'A'){
  & (Join-Path $PSScriptRoot 'd6-fault-host.ps1') -Action Drain -TargetRole $Role
  & (Join-Path $PSScriptRoot 'd6-vm-host-start.ps1') -Role $Role -ResumeExited -Binary $package.windows -InstanceId $id
 }else{
  Guest "sudo systemctl stop slg-$Role" | Out-Null
  # systemd EnvironmentFile overrides Environment; a final file is needed for runtime overrides.
  $lines=@('[Service]','ExecStart=',"ExecStart=$remote -config /etc/slg/$Role.yaml -action $Role","EnvironmentFile=/run/slg/rolling-$Role.env")
  $envLines=@("SLG_INSTANCE_ID=$id")
  if($RejectCandidate){$envLines+='SLG_TEST_IDENTITIES_FILE=/etc/slg/d6-deliberately-missing-identities.txt';$lines+='Restart=no'}
  $localUnit=Join-Path (Split-Path $Packages) "$id.conf"
  $localEnv=Join-Path (Split-Path $Packages) "$id.env"
  [IO.File]::WriteAllText($localUnit,($lines -join [char]10)+[char]10,[Text.UTF8Encoding]::new($false))
  [IO.File]::WriteAllText($localEnv,($envLines -join [char]10)+[char]10,[Text.UTF8Encoding]::new($false))
  & scp @sshOptions $localUnit "d6@$($d.guest):/home/d6/stage/rolling.conf"
  if($LASTEXITCODE){throw 'Role override transfer failed'}
  & scp @sshOptions $localEnv "d6@$($d.guest):/home/d6/stage/rolling.env"
  if($LASTEXITCODE){throw 'Role environment override transfer failed'}
  $start="sudo systemctl start slg-$Role";if($RejectCandidate){$start+=' || true'}
  Guest "sudo mkdir -p /run/slg /run/systemd/system/slg-$Role.service.d; sudo install -o root -g root -m 600 /home/d6/stage/rolling.env /run/slg/rolling-$Role.env; sudo install -o root -g root -m 644 /home/d6/stage/rolling.conf /run/systemd/system/slg-$Role.service.d/rolling.conf; sudo systemctl daemon-reload; sudo systemctl reset-failed slg-$Role; $start" | Out-Null
 }
 if($RejectCandidate){
  for($i=0;$i -lt 10;$i++){
   $entry=Invoke-RestMethod http://127.0.0.1:18445/status -TimeoutSec 3
   if(!$entry.confirmed -or $entry.applied -ne 'A' -or !$entry.nodes.B.Disabled){throw 'Unready candidate entered routing'}
   Start-Sleep -Seconds 1
  }
  $failed=Guest 'systemctl is-failed slg-api || true'
  if(($failed -join '').Trim() -ne 'failed'){throw 'Candidate did not fail as intended'}
  $evidence.state='candidate-rejected'
 }else{
  $good=0
  for($i=0;$i -lt 40;$i++){
   try{$status=Status $Node $Role;if($status.ready -and $status.state -eq 'ready' -and $status.node_vs_db.state -eq 'ok' -and ($Role -eq 'api' -or ($status.broker_vs_db.state -eq 'ok' -and !$status.broker_clock_blocked))){$good++}else{$good=0}}catch{$good=0}
   if($good -ge 3){break};Start-Sleep -Milliseconds 500
  }
  if($good -lt 3){throw 'Replacement readiness did not stabilize; keep target excluded and explicitly roll back'}
  if($Node -eq 'B'){
   $runtimeId=(Guest "pid=`$(systemctl show slg-$Role -p MainPID --value); sudo cat /proc/`$pid/environ | tr '\000' '\n' | sed -n 's/^SLG_INSTANCE_ID=//p'") -join ''
   if($runtimeId.Trim() -cne $id){throw 'Guest runtime instance ID mismatch'}
   $evidence.runtimeInstance=$runtimeId.Trim()
  }else{
   $startup=Get-Content -LiteralPath (Join-Path $work "host-$Role.stderr.log") | Where-Object {$_ -match ('INFO starting .*instance='+[regex]::Escape($id)+'(?: |$)')} | Select-Object -First 1
   if(!$startup){throw 'Host runtime instance ID missing from startup evidence'}
   $evidence.runtimeInstance=$id
   $evidence.startup=$startup
  }
  $evidence.status=$status
  if($Role -eq 'api'){
   & (Join-Path $PSScriptRoot 'd6-entry.ps1') -Action Enable -Node $Node
   WaitRoute 'AB'
  }
  $evidence.state='passed'
 }
}catch{$evidence.state='failed';$evidence.error=$_.Exception.Message;throw}finally{
 $evidence.finished=[DateTime]::UtcNow.ToString('o')
 $evidence | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $out -Encoding UTF8
}
Write-Output "Owned rolling operation $($evidence.state); evidence=$out"
