# Operates only the application PIDs or VM recorded by this owned D6 run.
[CmdletBinding()]
param([ValidateSet('Start','Drain','Kill','VMStop','VMStart')][string]$Action,
 [ValidateSet('all','api','worker')][string]$TargetRole='all',[switch]$Faults)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
if($Action -in 'VMStop','VMStart'){
 $task=Join-Path $work 'vm-fault-action.ps1'
 $operation='Start-VM -Name slg-d6-app-b'
 if($Action -eq 'VMStop'){$operation='Stop-VM -Name slg-d6-app-b -TurnOff -Force'}
 $source=@(
 '$ErrorActionPreference="Stop"',
 'try {',
 'Import-Module Hyper-V',
 '$record=Get-Content (Join-Path $PSScriptRoot "hyperv-created.json") -Raw | ConvertFrom-Json',
 '$disks=@(Get-VMHardDiskDrive -VMName slg-d6-app-b | ForEach-Object Path)',
 'if($record.vm -ne "slg-d6-app-b" -or $disks.Count -ne 1){throw "VM ownership mismatch"}',
 '$current=$disks[0]; $chain=@(); $verified=$false',
 'for($i=0;$i -lt 16;$i++){ $chain+=$current; if([IO.Path]::GetFullPath($current) -eq [IO.Path]::GetFullPath($record.disk)){$verified=$true;break};$vhd=Get-VHD -Path $current;if(!$vhd.ParentPath){break};$current=$vhd.ParentPath }',
 'if(!$verified){throw "VM disk parent chain ownership mismatch"}',
 '$chain | ConvertTo-Json | Set-Content (Join-Path $PSScriptRoot "vm-fault-disk-chain.json") -Encoding UTF8',
 $operation,
 'Get-VM -Name slg-d6-app-b | Select-Object Name,@{n="State";e={$_.State.ToString()}} | ConvertTo-Json | Set-Content (Join-Path $PSScriptRoot "vm-fault-state.json") -Encoding UTF8',
 '} catch { $_ | Out-String | Set-Content (Join-Path $PSScriptRoot "vm-fault-error.txt"); exit 1 }'
 )
 [IO.File]::WriteAllText($task,($source -join [Environment]::NewLine),[Text.UTF8Encoding]::new($false))
 $p=Start-Process -FilePath "$env:windir\System32\WindowsPowerShell\v1.0\powershell.exe" -Verb RunAs -WindowStyle Hidden -ArgumentList '-NoProfile','-File',$task -Wait -PassThru
 if($p.ExitCode){throw 'Owned VM action failed'}
 return
}
foreach($role in @('api','worker')){
 if($TargetRole -ne 'all' -and $role -ne $TargetRole){continue}
 $file=Join-Path $work "host-$role.json"
 $r=Get-Content -LiteralPath $file -Raw | ConvertFrom-Json
 $process=Get-Process -Id $r.processId -ErrorAction SilentlyContinue
 $expected=Join-Path $work 'slg.exe'
 if($r.PSObject.Properties.Name -contains 'executable'){$expected=$r.executable}
 if($process -and $process.Path -ne $expected){throw 'PID ownership mismatch'}
 if($Action -eq 'Start'){
 if(!$process){
  & (Join-Path $PSScriptRoot 'd6-vm-host-start.ps1') -Role $role -ResumeExited -Faults:$Faults
 }
 }elseif($Action -eq 'Kill'){
 if($process){Stop-Process -Id $process.Id -Force}
 }elseif($Action -eq 'Drain'){
 if(!$process){continue}
 $port=18081;if($role -eq 'worker'){$port=18082}
 Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$port/internal/drain" -Headers @{Authorization="Bearer $($r.controlToken)"} | Out-Null
 if(!$process.WaitForExit(16000)){throw 'Application did not drain within limit'}
 }
}
Write-Output "Owned application action completed $Action"
