# The only DSN source is the existing owned D6 receipt; no caller-supplied database.
[CmdletBinding()]
param([ValidateSet('Run','Routes','Verify')][string]$Action='Verify',
 [string]$Packages,[string]$Report)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
if($d.port -ne 13326 -or $d.database -notmatch '^slg_test_[a-f0-9]{16}$'){throw 'Unexpected D6 database receipt'}
if($Action -eq 'Run' -and !$Packages){throw 'Provide owned V1/V2 package manifest'}
if($Action -eq 'Verify' -and !$Report){throw 'Provide completed owned rolling result.json'}
$previous=$env:SLG_D6_ADMIN_DSN
Push-Location $repo
try{
 $env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
 $arguments=@('-config',(Join-Path $work 'fault-entry.json'))
 if($Action -eq 'Run'){$arguments+=@('-rolling-packages',(Resolve-Path -LiteralPath $Packages).Path)}
 if($Action -eq 'Routes'){$arguments+='-rolling-routes'}
 if($Action -eq 'Verify'){$arguments+=@('-rolling-report',(Resolve-Path -LiteralPath $Report).Path)}
 & go run ./scripts/d6-mixed @arguments
 if($LASTEXITCODE){throw 'D6 rolling check failed; preserve all business commits and evidence'}
}finally{$env:SLG_D6_ADMIN_DSN=$previous;Pop-Location}
