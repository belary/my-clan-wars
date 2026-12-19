[CmdletBinding()]
param([Parameter(Mandatory)][string]$HostAddress)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$record=Join-Path $work 'broker.json'
if(Test-Path -LiteralPath $record){throw 'Broker receipt exists; inspect before restarting'}
if(!(Get-NetIPAddress -AddressFamily IPv4 | Where-Object IPAddress -eq $HostAddress)){throw 'Host interface missing'}
foreach($port in 16650,18080){
 if(Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue){throw 'Port already occupied'}
}
$id=[guid]::NewGuid().ToString('N')
$homeDir=Join-Path $repo '.local\apache-pulsar-4.0.14'
$java=Join-Path $repo '.local\jdk-21.0.13.1+2-jre\bin\java.exe'
$conf=Join-Path $work ('pulsar-'+$id+'.conf')
$lines=Get-Content -LiteralPath (Join-Path $homeDir 'conf\standalone.conf') | Where-Object {$_ -notmatch '^(bindAddress|advertisedAddress|brokerServicePort|webServicePort|listeningInterface|delayedDeliveryTickTimeMillis|delayedDeliveryDeliverAtTimeStrict)='}
$lines+=@("bindAddress=$HostAddress","advertisedAddress=$HostAddress",'brokerServicePort=16650','webServicePort=18080','delayedDeliveryTickTimeMillis=100','delayedDeliveryDeliverAtTimeStrict=true')
[IO.File]::WriteAllLines($conf,[string[]]$lines,[Text.UTF8Encoding]::new($false))
$data=(Join-Path $work ('broker-data-'+$id)).Replace('\','/')
$args=@('-Xms256m','-Xmx768m','-XX:MaxDirectMemorySize=768m','-XX:ActiveProcessorCount=4','-Djava.net.preferIPv4Stack=true','-Dlog4j.configurationFile=conf/log4j2.yaml','-Dpulsar.log.dir=logs','-Dpulsar.log.file=mist-vm.log','--add-opens=java.base/java.nio=ALL-UNNAMED','--add-opens=java.base/sun.nio.ch=ALL-UNNAMED','-cp','lib/*','org.apache.pulsar.PulsarStandaloneStarter','-c',$conf,'-nfw','-nss',"--metadata-url=memory:d6-vm-$id","--bookkeeper-dir=$data",'-a',$HostAddress)
$p=Start-Process -FilePath $java -ArgumentList $args -WorkingDirectory $homeDir -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $work 'broker.stdout.log') -RedirectStandardError (Join-Path $work 'broker.stderr.log')
[ordered]@{processId=$p.Id;instance=$id;host=$HostAddress;port=16650;adminPort=18080;topic="persistent://public/default/d6-$id";subscription="d6-$id";directory=$data;config=$conf} | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
Write-Output 'Started isolated VM broker; readiness must be checked separately.'
