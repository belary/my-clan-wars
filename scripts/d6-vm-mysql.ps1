# Dedicated disposable instance. Credentials are retained only in .local.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$HostAddress,[Parameter(Mandatory)][string]$GuestAddress)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$record=Join-Path $work 'database.json'
$exe=Join-Path $repo '.local\mysql\mysql-8.4.7-winx64\bin\mysqld.exe'
$client=Join-Path (Split-Path $exe) 'mysql.exe'
$base=Split-Path (Split-Path $exe)
foreach($ip in @($HostAddress,$GuestAddress)){
 if([Net.IPAddress]::Parse($ip).AddressFamily -ne 'InterNetwork' -or !$ip.StartsWith('172.20.')){throw 'Review actual VM subnet before adapting this local script'}
}
if(!(Get-NetIPAddress -AddressFamily IPv4 | Where-Object IPAddress -eq $HostAddress)){throw 'Host interface missing'}
if((Test-Path -LiteralPath $record) -or (Get-NetTCPConnection -State Listen -LocalPort 13326 -ErrorAction SilentlyContinue)){throw 'Existing instance or receipt; inspect without overwriting'}
$run=[guid]::NewGuid().ToString('N')
$dir=Join-Path $work ('mysql-'+$run)
New-Item -ItemType Directory -Path $dir | Out-Null
$data=Join-Path $dir 'data'
$rootPassword=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$password=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$database='slg_test_'+$run.Substring(0,16)
$user='d6_'+$run.Substring(0,16)
$write=[ordered]@{run=$run;directory=$dir;database=$database;user=$user;host=$HostAddress;guest=$GuestAddress;port=13326;rootPassword=$rootPassword;password=$password;stage='initializing'}
$write | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
& $exe --no-defaults --initialize-insecure "--basedir=$base" "--datadir=$data" --console *> (Join-Path $dir 'initialize.log')
if($LASTEXITCODE){throw 'MySQL initialize failed'}
$args=@('--no-defaults',"--basedir=$base","--datadir=$data","--bind-address=127.0.0.1,$HostAddress",'--port=13326','--mysqlx=OFF',"--log-error=$dir\server.log",'--max-connections=151')
$p=Start-Process -FilePath $exe -ArgumentList $args -WindowStyle Hidden -PassThru
$write.processId=$p.Id
$write | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
for($i=0;$i -lt 45;$i++){
 $ready=& $client --no-defaults --protocol=TCP --host=127.0.0.1 --port=13326 -u root -N -B --execute='SELECT 1' 2>$null
 if($LASTEXITCODE -eq 0){break}
 Start-Sleep -Seconds 1
}
if($ready -ne '1'){throw 'MySQL start timeout'}
$sql=@("ALTER USER 'root'@'localhost' IDENTIFIED BY '$rootPassword';","CREATE DATABASE $database CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;")
foreach($origin in @('127.0.0.1',$GuestAddress)){
 $escaped=$database.Replace('_','\_')
 $sql+="CREATE USER '$user'@'$origin' IDENTIFIED BY '$password';"
 $sql+="GRANT SELECT,INSERT,UPDATE,DELETE ON "+[char]96+$escaped+[char]96+".* TO '$user'@'$origin';"
}
$sql | & $client --no-defaults --protocol=TCP --host=127.0.0.1 --port=13326 -u root
if($LASTEXITCODE){throw 'MySQL bootstrap failed; inspect without retrying'}
$write.stage='prepared'
$write | ConvertTo-Json | Set-Content -LiteralPath $record -Encoding UTF8
Write-Output 'Dedicated MySQL 13326 and random database prepared; credentials retained locally.'
