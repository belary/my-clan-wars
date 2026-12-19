# Temporary instrumentation for this owned isolated D6 environment only.
[CmdletBinding()]
param([ValidateSet('Build','Enable','Restore')][string]$Action='Build')
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$key=Join-Path $work 'ssh\id_ed25519'
$known=Join-Path $work 'ssh\known_hosts'
$sshArgs=@('-i',$key,'-o',"UserKnownHostsFile=$known",'-o','StrictHostKeyChecking=yes','-o','BatchMode=yes','-o','ConnectTimeout=5')
$target='d6@172.20.178.134'
function Remote([string]$command){
 & ssh @sshArgs $target $command
 if($LASTEXITCODE){throw 'Owned VM command failed'}
}
if($Action -eq 'Build'){
 Push-Location $repo
 $oldOS=$env:GOOS;$oldArch=$env:GOARCH
 try{
 $env:GOARCH='amd64';$env:GOOS='windows'
 & go build -tags d6fault -trimpath -buildvcs=false -ldflags '-s -w -X main.version=2026.12.19-d6-fault -X main.release=yes' -o (Join-Path $work 'slg-fault.exe') .
 if($LASTEXITCODE){throw 'Windows test build failed'}
 $env:GOOS='linux'
 & go build -tags d6fault -trimpath -buildvcs=false -ldflags '-s -w -X main.version=2026.12.19-d6-fault -X main.release=yes' -o (Join-Path $work 'slg-linux-fault') .
 if($LASTEXITCODE){throw 'Linux test build failed'}
 }finally{$env:GOOS=$oldOS;$env:GOARCH=$oldArch;Pop-Location}
 if(!(Test-Path (Join-Path $work 'fault.key'))){
 [IO.File]::WriteAllText((Join-Path $work 'fault.key'),([guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')))
 }
 & scp @sshArgs (Join-Path $work 'slg-linux-fault') (Join-Path $work 'fault.key') ($target+':/home/d6/')
 if($LASTEXITCODE){throw 'Test files upload failed'}
 Remote 'sudo install -o root -g d6 -m 750 /home/d6/slg-linux-fault /opt/slg/slg-fault; sudo install -o root -g d6 -m 640 /home/d6/fault.key /etc/slg/fault.key; rm -f /home/d6/fault.key'
 Write-Output 'Test builds prepared; ordinary processes unchanged.'
 return
}
& (Join-Path $PSScriptRoot 'd6-fault-host.ps1') -Action Drain
Remote 'sudo systemctl stop slg-api slg-worker'
if($Action -eq 'Enable'){
 $lines=@('#!/bin/sh','set -eu','for role in api worker; do','port=19701; [ "$role" != worker ] || port=19702','sudo mkdir -p /run/systemd/system/slg-$role.service.d',
 'printf "[Service]\nExecStart=\nExecStart=/opt/slg/slg-fault -config /etc/slg/$role.yaml -action $role\nEnvironment=SLG_D6_FAULT_ENABLE=1\nEnvironment=SLG_D6_FAULT_ADDR=127.0.0.1:$port\nEnvironment=SLG_D6_FAULT_TOKEN_FILE=/etc/slg/fault.key\n" | sudo tee /run/systemd/system/slg-$role.service.d/fault-build.conf >/dev/null',
 'done','sudo systemctl daemon-reload','sudo systemctl start slg-worker slg-api')
 [IO.File]::WriteAllText((Join-Path $work 'enable-fault.sh'),(($lines -join [char]10)+[char]10),[Text.UTF8Encoding]::new($false))
 & scp @sshArgs (Join-Path $work 'enable-fault.sh') ($target+':/home/d6/')
 if($LASTEXITCODE){throw 'Control script upload failed'}
 Remote 'sh /home/d6/enable-fault.sh'
 foreach($role in @('worker','api')){& (Join-Path $PSScriptRoot 'd6-vm-host-start.ps1') -Role $role -ResumeExited -Faults}
}else{
 Remote 'sudo rm -f /run/systemd/system/slg-api.service.d/fault-build.conf /run/systemd/system/slg-worker.service.d/fault-build.conf; sudo systemctl daemon-reload; sudo systemctl start slg-worker slg-api'
 foreach($role in @('worker','api')){& (Join-Path $PSScriptRoot 'd6-vm-host-start.ps1') -Role $role -ResumeExited}
}
Write-Output "Owned test build action complete $Action; verify both nodes separately."
