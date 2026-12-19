# Manages only the owned rehearsal entry prefix. Secrets and TLS stay under .local.
[CmdletBinding()]
param(
 [ValidateSet('Setup','Start','Status','Disable','Enable','StopController','StopNginx')][string]$Action='Status',
 [ValidateSet('A','B')][string]$Node,
 [string]$Nginx
)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$prefix=Join-Path $work 'entry'
$config=Join-Path $work 'entry.json'
$exe=Join-Path $work 'entry-controller.exe'
Push-Location -LiteralPath $repo
try{
 if($Action -eq 'Setup'){
  if(Test-Path -LiteralPath $config){throw 'Entry config exists; inspect instead of replacing'}
  if(!$Nginx){throw 'Supply the trusted local nginx.exe path with -Nginx'}
  $nginxPath=(Resolve-Path -LiteralPath $Nginx).Path
  $d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
  $guest=[Net.IPAddress]::Parse($d.guest).ToString()
  New-Item -ItemType Directory -Path $prefix -Force | Out-Null
  @{Prefix=$prefix;Nginx=$nginxPath;Listen='127.0.0.1:18443';VersionListen='127.0.0.1:18444';ControlListen='127.0.0.1:18445';Fixture=(Resolve-Path (Join-Path $work 'fixture\fixture.json')).Path;Nodes=@(@{Name='A';Address='127.0.0.1:18081'},@{Name='B';Address="$($guest):18081"})} | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $config -Encoding UTF8
  & go build -trimpath -buildvcs=false -o $exe ./scripts/d6-entry
  if($LASTEXITCODE){throw 'Controller build failed'}
  & $exe -config $config -action init
  if($LASTEXITCODE){throw 'Entry TLS initialization failed'}
  Write-Output 'Entry initialized. Start probes before sending traffic.'
 } elseif($Action -eq 'Start'){
  $c=Get-Content -LiteralPath $config -Raw | ConvertFrom-Json
  $port=[int](($c.ControlListen -split ':')[-1])
  if(Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue){throw 'Controller port already occupied'}
  $p=Start-Process -FilePath $exe -ArgumentList '-config',$config,'-action','watch' -WorkingDirectory $repo -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $prefix 'controller.stdout.log') -RedirectStandardError (Join-Path $prefix 'controller.stderr.log')
  $p.Id | Set-Content -LiteralPath (Join-Path $prefix 'controller.pid')
  Write-Output 'Controller launched; check Status and generation confirmation before using it.'
 } elseif($Action -eq 'StopNginx'){
  $c=Get-Content -LiteralPath $config -Raw | ConvertFrom-Json
  if(Get-NetTCPConnection -State Listen -LocalPort ([int](($c.ControlListen -split ':')[-1])) -ErrorAction SilentlyContinue){throw 'StopController first'}
  & $c.Nginx -p ($prefix.Replace('\','/')+'/') -c nginx.conf -s quit
  if($LASTEXITCODE){throw 'Nginx quit failed'}
 } else {
  if($Action -in 'Disable','Enable' -and !$Node){throw 'Specify -Node A or B'}
  $verb=$Action.ToLowerInvariant();if($Action -eq 'StopController'){$verb='stop'}
  $controllerArgs=@('-config',$config,'-action',$verb)
  if($Node){$controllerArgs+=@('-node',$Node)}
  & $exe @controllerArgs
  if($LASTEXITCODE){throw 'Entry action failed'}
 }
}finally{Pop-Location}
