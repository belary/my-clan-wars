[CmdletBinding()]
param([ValidateSet('api','worker')][string]$Role='api',[switch]$ResumeExited,[switch]$Faults,
 [string]$Binary,[ValidatePattern('^[a-zA-Z0-9._-]{1,80}$')][string]$InstanceId)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
if($Binary){
 $Binary=(Resolve-Path -LiteralPath $Binary).Path
 if(!$Binary.StartsWith($work+'\',[StringComparison]::OrdinalIgnoreCase) -or $Faults){throw 'Replacement binary must be an owned ordinary D6 build'}
}
$replacementBinary=$Binary
$receipt=Join-Path $work ("host-"+$Role+".json")
if(Test-Path -LiteralPath $receipt){
 if(!$ResumeExited){throw 'Host role receipt exists; inspect before restarting'}
 $previous=Get-Content -LiteralPath $receipt -Raw | ConvertFrom-Json
 if(Get-Process -Id $previous.processId -ErrorAction SilentlyContinue){throw 'Recorded PID is still alive; inspect without killing it'}
 $port=18081;if($Role -eq 'worker'){$port=18082}
 if(Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue){throw 'Role port occupied'}
 Copy-Item -LiteralPath $receipt -Destination ($receipt+'.'+[guid]::NewGuid().ToString('N')+'.previous')
 Remove-Item -LiteralPath $receipt
}
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
$b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw | ConvertFrom-Json
$config=Join-Path $work ("host-"+$Role+".yaml")
Copy-Item -LiteralPath (Join-Path $repo ("deploy\"+$Role+".yaml")) -Destination $config
$names=@('SLG_DSN','SLG_INSTANCE_ID','SLG_DEV_TOKEN','SLG_CONTROL_TOKEN','SLG_TEST_IDENTITIES_FILE','SLG_PULSAR_URL','SLG_PULSAR_TOPIC','SLG_PULSAR_SUBSCRIPTION','SLG_BROKER_CLOCK_URL','SLG_PULSAR_TOKEN','GIN_MODE','SLG_D6_FAULT_ENABLE','SLG_D6_FAULT_ADDR','SLG_D6_FAULT_TOKEN_FILE')
$old=@{}
foreach($n in $names){$old[$n]=[Environment]::GetEnvironmentVariable($n,'Process')}
try{
 $env:SLG_DEV_TOKEN=$null
 $env:SLG_PULSAR_TOKEN=$null
	$env:SLG_D6_FAULT_ENABLE=$null;$env:SLG_D6_FAULT_ADDR=$null;$env:SLG_D6_FAULT_TOKEN_FILE=$null
 $env:SLG_DSN="$($d.user):$($d.password)@tcp(127.0.0.1:13326)/$($d.database)"
 $env:SLG_INSTANCE_ID="$Role-a-v1"
 if($InstanceId){$env:SLG_INSTANCE_ID=$InstanceId}
 $env:SLG_CONTROL_TOKEN=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
 $env:GIN_MODE='release'
 if($Role -eq 'api'){$env:SLG_TEST_IDENTITIES_FILE=Join-Path $work 'fixture\identities.txt'}
 else{
 $env:SLG_PULSAR_URL="pulsar://$($b.host):16650"
 $env:SLG_PULSAR_TOPIC=$b.topic
 $env:SLG_PULSAR_SUBSCRIPTION=$b.subscription
 $env:SLG_BROKER_CLOCK_URL="http://$($b.host):18080/admin/v2/brokers/health"
 }
 $binary=Join-Path $work 'slg.exe'
 if($replacementBinary){$binary=$replacementBinary}
 if($Faults){
  $binary=Join-Path $work 'slg-fault.exe'
  $env:SLG_D6_FAULT_ENABLE='1'
  $port=19701;if($Role -eq 'worker'){$port=19702}
  $env:SLG_D6_FAULT_ADDR="127.0.0.1:$port"
  $env:SLG_D6_FAULT_TOKEN_FILE=Join-Path $work 'fault.key'
 }
 $p=Start-Process -FilePath $binary -ArgumentList '-config',$config,'-action',$Role -WorkingDirectory $repo -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $work ("host-"+$Role+".stdout.log")) -RedirectStandardError (Join-Path $work ("host-"+$Role+".stderr.log"))
 [ordered]@{processId=$p.Id;role=$Role;instanceId=$env:SLG_INSTANCE_ID;controlToken=$env:SLG_CONTROL_TOKEN;config=$config;executable=$binary;faults=[bool]$Faults} | ConvertTo-Json | Set-Content -LiteralPath $receipt -Encoding UTF8
 Write-Output "Started host $Role; readiness requires separate verification."
}finally{foreach($n in $names){[Environment]::SetEnvironmentVariable($n,$old[$n],'Process')}}
