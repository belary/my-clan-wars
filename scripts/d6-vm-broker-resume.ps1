# Resume only this owned rehearsal broker. Conversion preserves old storage and loses old messages.
[CmdletBinding()]
param([ValidateSet('Start','PreparePersistent')][string]$Action='Start')
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$record=Join-Path $work 'broker.json'
$b=Get-Content -LiteralPath $record -Raw | ConvertFrom-Json
if($b.topic -notmatch '^persistent://public/default/d6-[a-f0-9]{32}$' -or $b.subscription -cne ('d6-'+$b.topic.Split('-')[-1]) -or $b.port -ne 16650 -or $b.adminPort -ne 18080){throw 'Broker receipt ownership mismatch'}
if(!(Get-NetIPAddress -AddressFamily IPv4 | Where-Object IPAddress -eq $b.host)){throw 'Recorded broker interface missing'}
foreach($port in 16650,18080){if(Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue){throw 'Broker port occupied'}}
$alive=Get-Process -Id $b.processId -ErrorAction SilentlyContinue
if($alive -and $alive.Path -eq (Join-Path $repo '.local\jdk-21.0.13.1+2-jre\bin\java.exe')){throw 'Recorded broker process is still alive'}
if($Action -eq 'PreparePersistent'){
 if($b.PSObject.Properties.Name -contains 'metadataUrl'){throw 'Persistent receipt already exists; use Start'}
 # A new storage is allowed only after independently verifying the authority has no pending events.
 $d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
 if($d.port -ne 13326 -or $d.database -notmatch '^slg_test_[a-f0-9]{16}$'){throw 'Unexpected database receipt'}
 $previous=$env:MYSQL_PWD
 try{
  $env:MYSQL_PWD=$d.rootPassword
  $pending=& (Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysql.exe') --no-defaults --protocol=TCP --host=127.0.0.1 --port=13326 -u root -N -B "--database=$($d.database)" --execute='SELECT COUNT(*) FROM world_event WHERE status<>1;'
  if($LASTEXITCODE -or $pending -ne '0'){throw 'Unfinished authority events; refuse new broker storage'}
 }finally{$env:MYSQL_PWD=$previous}
 $id=[guid]::NewGuid().ToString('N')
 Copy-Item -LiteralPath $record -Destination (Join-Path $work "broker.before-persistent-$id.json")
 $b.instance=$id
 $b.directory=(Join-Path $work "broker-persistent-$id").Replace('\','/')
 $b | Add-Member -NotePropertyName metadataUrl -NotePropertyValue 'zk:127.0.0.1:12181'
 $b | Add-Member -NotePropertyName metadataDirectory -NotePropertyValue (Join-Path $work "broker-metadata-$id")
 $b | Add-Member -NotePropertyName recoveryNote -NotePropertyValue 'Explicitly authorized fresh persistent storage; original messages not recovered; same topic/subscription names recreated.'
 $b | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
}
if($b.metadataUrl -cne 'zk:127.0.0.1:12181' -or !$b.metadataDirectory){throw 'Expected owned loopback ZooKeeper metadata receipt'}
$root=[IO.Path]::GetFullPath($work)+[IO.Path]::DirectorySeparatorChar
foreach($path in @($b.directory,$b.metadataDirectory,$b.config)){
 if(![IO.Path]::GetFullPath($path).StartsWith($root,[StringComparison]::OrdinalIgnoreCase)){throw 'Storage outside owned D6 directory'}
}
$homeDir=Join-Path $repo '.local\apache-pulsar-4.0.14'
$java=Join-Path $repo '.local\jdk-21.0.13.1+2-jre\bin\java.exe'
$stamp=[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ')
$zkConfig=Join-Path $b.metadataDirectory 'zoo.cfg'
$zkReceipt=Join-Path $b.metadataDirectory 'process.json'
$listener=Get-NetTCPConnection -State Listen -LocalPort 12181 -ErrorAction SilentlyContinue
if($listener){
 if(!(Test-Path -LiteralPath $zkReceipt)){throw 'Unowned metadata port occupied'}
 $zk=Get-Content -LiteralPath $zkReceipt -Raw | ConvertFrom-Json
 $zkProcess=Get-CimInstance Win32_Process -Filter "ProcessId=$($zk.processId)"
 if($listener.OwningProcess -ne $zk.processId -or $zkProcess.ExecutablePath -ne $java -or $zkProcess.CommandLine -notlike ('*'+$zkConfig+'*')){throw 'Metadata process ownership mismatch'}
}else{
 New-Item -ItemType Directory -Path $b.metadataDirectory -Force | Out-Null
 @('tickTime=2000','initLimit=10','syncLimit=5','clientPort=12181','clientPortAddress=127.0.0.1',('dataDir='+$b.metadataDirectory.Replace('\','/')+'/data'),'admin.enableServer=false','4lw.commands.whitelist=ruok,srvr','autopurge.snapRetainCount=3','autopurge.purgeInterval=1') | Set-Content -LiteralPath $zkConfig -Encoding ascii
 $zkProcess=Start-Process -FilePath $java -ArgumentList @('-Xms64m','-Xmx128m','-XX:ActiveProcessorCount=2','-Dzookeeper.admin.enableServer=false','-cp','lib/*','org.apache.zookeeper.server.quorum.QuorumPeerMain',$zkConfig) -WorkingDirectory $homeDir -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $b.metadataDirectory "zk-$stamp.stdout.log") -RedirectStandardError (Join-Path $b.metadataDirectory "zk-$stamp.stderr.log")
 @{processId=$zkProcess.Id;config=$zkConfig} | ConvertTo-Json | Set-Content -LiteralPath $zkReceipt
 for($i=0;$i -lt 20;$i++){
  if(Get-NetTCPConnection -State Listen -LocalPort 12181 -ErrorAction SilentlyContinue){break}
  if($zkProcess.HasExited){throw 'Owned metadata server exited; inspect logs'}
  Start-Sleep -Milliseconds 500
 }
 if(!(Get-NetTCPConnection -State Listen -LocalPort 12181 -ErrorAction SilentlyContinue)){throw 'Metadata listen timeout'}
}
$arguments=@('-Xms256m','-Xmx768m','-XX:MaxDirectMemorySize=768m','-XX:ActiveProcessorCount=4','-Djava.net.preferIPv4Stack=true','-Dlog4j.configurationFile=conf/log4j2.yaml','-Dpulsar.log.dir=logs','-Dpulsar.log.file=mist-persistent.log','--add-opens=java.base/java.nio=ALL-UNNAMED','--add-opens=java.base/sun.nio.ch=ALL-UNNAMED','-cp','lib/*','org.apache.pulsar.PulsarStandaloneStarter','-c',$b.config,'-nfw','-nss',"--metadata-url=$($b.metadataUrl)","--bookkeeper-dir=$($b.directory)",'-a',$b.host)
$p=Start-Process -FilePath $java -ArgumentList $arguments -WorkingDirectory $homeDir -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $work "broker-persistent-$stamp.stdout.log") -RedirectStandardError (Join-Path $work "broker-persistent-$stamp.stderr.log")
$b.processId=$p.Id
$b | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
Write-Output 'Owned persistent broker launched; health, subscription and restart durability require separate verification.'
