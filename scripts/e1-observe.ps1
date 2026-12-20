# Read-only resource observation for one owned E1 run; stop via run-finished.json.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Directory)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$Directory=[IO.Path]::GetFullPath($Directory)
if(!$Directory.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Unexpected E1 evidence directory'}
$ids=@()
foreach($name in 'database','broker','host-api','host-worker'){
 $r=Get-Content (Join-Path $work ($name+'.json')) -Raw|ConvertFrom-Json
 $ids+=[int]$r.processId
}
$b=Get-Content (Join-Path $work 'broker.json') -Raw|ConvertFrom-Json
$meta=Get-Content (Join-Path $b.metadataDirectory 'process.json') -Raw|ConvertFrom-Json
$ids+=[int]$meta.processId
$ids+=@(Get-NetTCPConnection -State Listen|Where-Object LocalPort -in 18443,18444,18445|ForEach-Object OwningProcess)
$ids+=@(Get-NetTCPConnection -State Listen|Where-Object LocalPort -eq 13326|ForEach-Object OwningProcess)
$entry=Get-Content (Join-Path $work 'entry.json') -Raw|ConvertFrom-Json
$entryMasterIds=@(Get-NetTCPConnection -State Listen|Where-Object LocalPort -eq 18443|ForEach-Object OwningProcess|Select-Object -Unique)
$ids+=@(Get-CimInstance Win32_Process -Filter "name='phpts-nginx.exe'"|Where-Object {$_.ExecutablePath -eq $entry.Nginx -and ($_.ProcessId -in $entryMasterIds -or $_.ParentProcessId -in $entryMasterIds)}|ForEach-Object ProcessId)
$output=Join-Path $Directory 'host-resources.jsonl'
$guest=Join-Path $Directory 'guest-resources.jsonl'
$n=0
while(!(Test-Path -LiteralPath (Join-Path $Directory 'run-finished.json'))){
 $row=@{utc=[DateTime]::UtcNow.ToString('o')}
 try{
  $driver=Get-CimInstance Win32_Process -Filter "name='e1-driver.exe'"|Where-Object ExecutablePath -eq (Join-Path $Directory 'e1-driver.exe')
  $allIds=@($ids+@($driver.ProcessId)|Where-Object {$_ -gt 0}|Select-Object -Unique)
  $processes=@(Get-Process -Id $allIds -ErrorAction SilentlyContinue|ForEach-Object {
   @{pid=$_.Id;name=$_.ProcessName;cpuSeconds=$_.CPU;workingSetBytes=$_.WorkingSet64;privateBytes=$_.PrivateMemorySize64;handles=$_.HandleCount;threads=$_.Threads.Count}
  })
  $row.processes=$processes
  $system=Get-CimInstance Win32_OperatingSystem
  $row.freePhysicalBytes=[long]$system.FreePhysicalMemory*1024
  $row.cpu=Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -Filter "Name='_Total'"|Select-Object PercentProcessorTime,PercentPrivilegedTime
  $row.cpuRaw=Get-CimInstance Win32_PerfRawData_PerfOS_Processor -Filter "Name='_Total'"|Select-Object PercentIdleTime,PercentProcessorTime,Timestamp_Sys100NS,Timestamp_PerfTime,Frequency_PerfTime
  $row.disk=Get-CimInstance Win32_PerfFormattedData_PerfDisk_PhysicalDisk -Filter "Name='_Total'"|Select-Object PercentDiskTime,CurrentDiskQueueLength,DiskReadBytesPersec,DiskWriteBytesPersec
  $row.memory=Get-CimInstance Win32_PerfFormattedData_PerfOS_Memory|Select-Object PagesPersec,PagesInputPersec,PageReadsPersec,AvailableMBytes
  try{$row.network=Get-NetAdapterStatistics -Name 'vEthernet (Default Switch)' -IncludeHidden|Select-Object ReceivedBytes,SentBytes,ReceivedPacketErrors,OutboundPacketErrors,ReceivedDiscardedPackets,OutboundDiscardedPackets}catch{$row.networkError='adapter_statistics_not_available'}
 }catch{$row.sampleError=$_.Exception.GetType().Name}
 $row|ConvertTo-Json -Depth 7 -Compress|Add-Content -LiteralPath $output -Encoding utf8
 try{
  $stats=Invoke-RestMethod "http://$($b.host):$($b.adminPort)/admin/v2/persistent/$($b.topic.Substring(13))/stats" -TimeoutSec 3
  $sub=$stats.subscriptions.PSObject.Properties[$b.subscription].Value
  if(!$sub){throw 'Owned durable subscription absent'}
  @{utc=[DateTime]::UtcNow.ToString('o');consumers=@($sub.consumers).Count;backlog=$sub.msgBacklog;unacked=$sub.unackedMessages;delayed=$sub.msgDelayed;rateInPerSecond=$stats.msgRateIn;rateOutPerSecond=$stats.msgRateOut;redeliveryRatePerSecond=$sub.msgRateRedeliver;currentLifetimeIn=$stats.msgInCounter;currentLifetimeOut=$stats.msgOutCounter}|ConvertTo-Json -Compress|Add-Content -LiteralPath (Join-Path $Directory 'broker-samples.jsonl') -Encoding utf8
 }catch{
  @{utc=[DateTime]::UtcNow.ToString('o');error='broker_sample_failed'}|ConvertTo-Json -Compress|Add-Content -LiteralPath (Join-Path $Directory 'broker-samples.jsonl') -Encoding utf8
 }
 if($n%3 -eq 0){
  try{
   $connections=[System.Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties().GetActiveTcpConnections()
   $client=@($connections|Where-Object {$_.RemoteEndPoint.Port -eq 18443}|Group-Object State|ForEach-Object {@{state=$_.Name;count=$_.Count}})
   $server=@($connections|Where-Object {$_.LocalEndPoint.Port -eq 18443}|Group-Object State|ForEach-Object {@{state=$_.Name;count=$_.Count}})
   @{utc=[DateTime]::UtcNow.ToString('o');client=$client;entry=$server}|ConvertTo-Json -Depth 5 -Compress|Add-Content -LiteralPath (Join-Path $Directory 'tcp-samples.jsonl') -Encoding utf8
  }catch{@{utc=[DateTime]::UtcNow.ToString('o');error='tcp_sample_failed'}|ConvertTo-Json -Compress|Add-Content -LiteralPath (Join-Path $Directory 'tcp-samples.jsonl') -Encoding utf8}
  $text=& ssh -i (Join-Path $work 'ssh/id_ed25519') -o ('UserKnownHostsFile='+(Join-Path $work 'ssh/known_hosts')) -o StrictHostKeyChecking=yes -o BatchMode=yes -o ConnectTimeout=5 d6@172.20.178.134 'date -u +%FT%TZ; head -n 1 /proc/stat; cat /proc/loadavg; head -n 5 /proc/meminfo; for unit in slg-api slg-worker; do p=$(systemctl show -p MainPID --value "$unit"); ps -p "$p" -o pid,pcpu,rss,comm --no-headers; cat /proc/"$p"/stat; done' 2>$null
  @{utc=[DateTime]::UtcNow.ToString('o');exitCode=$LASTEXITCODE;raw=@($text)}|ConvertTo-Json -Compress|Add-Content -LiteralPath $guest -Encoding utf8
 }
 $n++;Start-Sleep -Seconds 5
}
