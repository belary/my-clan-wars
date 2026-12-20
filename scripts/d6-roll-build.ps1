# Preserve V1 and create ordinary, same-source Windows/Linux V2 for the owned D6 rehearsal.
[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
Push-Location $repo
try{
 $work=Join-Path $repo '.local\d6-vm'
 $out=Join-Path $work ('rolling\'+[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
 New-Item -ItemType Directory -Path (Join-Path $out 'v1') -Force | Out-Null
 New-Item -ItemType Directory -Path (Join-Path $out 'v2') | Out-Null
 $expected=@{'slg.exe'='0c26f2da6a0dabb59ae277d7a86809789097df5ffdeb1002024b362f09addbc8';'slg-linux'='ad0f887b773c4d277623a9c3313a39184c13178041d8ec75b14c3367fd2cf9ea'}
 foreach($file in $expected.Keys){
  $source=Join-Path $work $file
  if((Get-FileHash $source -Algorithm SHA256).Hash.ToLowerInvariant() -cne $expected[$file]){throw 'V1 baseline digest mismatch'}
  Copy-Item -LiteralPath $source -Destination (Join-Path $out ('v1\'+$file))
 }
 $version='2026.12.20-d6-v2'
 $commit=(& git rev-parse HEAD).Trim();if($LASTEXITCODE){throw 'Git provenance failed'}
 if(& git diff HEAD -- main.go runtime.go gold.go config controllers forms internal models responses services settings worker migrations){throw 'Application source differs from HEAD; review provenance before build'}
 $old=@{};foreach($name in 'GOOS','GOARCH','CGO_ENABLED'){$old[$name]=[Environment]::GetEnvironmentVariable($name,'Process')}
 try{
  $env:GOOS='windows';$env:GOARCH='amd64';$env:CGO_ENABLED='0'
  & go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version -X main.release=yes" -o (Join-Path $out 'v2\slg.exe') .
  if($LASTEXITCODE){throw 'Windows V2 build failed'}
  $env:GOOS='linux'
  & go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version -X main.release=yes" -o (Join-Path $out 'v2\slg-linux') .
  if($LASTEXITCODE){throw 'Linux V2 build failed'}
 }finally{foreach($name in $old.Keys){[Environment]::SetEnvironmentVariable($name,$old[$name],'Process')}}
 $packages=@{}
 foreach($generation in 'v1','v2'){
  $windows=Join-Path $out "$generation\slg.exe";$linux=Join-Path $out "$generation\slg-linux"
  $packages[$generation]=@{windows=$windows;linux=$linux;windowsHash=(Get-FileHash $windows).Hash.ToLowerInvariant();linuxHash=(Get-FileHash $linux).Hash.ToLowerInvariant();version=(& $windows -version).Trim()}
  $folder=Split-Path $windows
  foreach($file in 'api.yaml','worker.yaml','migrate.yaml','nginx.conf','START.md'){Copy-Item -LiteralPath (Join-Path $repo ('deploy\'+$file)) -Destination (Join-Path $folder $file)}
  Get-ChildItem -LiteralPath $folder -File | Sort-Object Name | ForEach-Object {((Get-FileHash $_.FullName).Hash.ToLowerInvariant()+'  '+$_.Name)} | Set-Content (Join-Path $folder 'SHA256SUMS.txt') -Encoding ascii
  $archive=Join-Path $out "$generation.zip"
  Compress-Archive -LiteralPath (Get-ChildItem -LiteralPath $folder -File).FullName -DestinationPath $archive
  $packages[$generation].archive=$archive
  $packages[$generation].archiveHash=(Get-FileHash $archive).Hash.ToLowerInvariant()
 }
 $receipt=Join-Path $out 'packages.json'
 @{commit=$commit;utc=[DateTime]::UtcNow.ToString('o');packages=$packages;scope='same-host Windows A / Ubuntu B; ordinary builds, migration 8; no schema or message format change'} | ConvertTo-Json -Depth 5 | Set-Content $receipt
 Write-Output $receipt
}finally{Pop-Location}
