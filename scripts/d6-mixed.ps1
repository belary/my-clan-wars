# Runs only against the script-created owned D6 database. Never accepts an external DSN.
[CmdletBinding()]
param(
 [ValidateSet('Run','Audit','Resume')][string]$Action='Audit',
 [string]$Manifest,
 [ValidateSet('Original','Fault')][string]$FixtureSet='Original'
)
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$record=Join-Path $work 'database.json'
if($Action -ne 'Run' -and !$Manifest){throw 'Provide the owned manifest path'}
if($FixtureSet -eq 'Fault' -and $Action -ne 'Audit'){throw 'Fault fixture selection is read-only; use the dedicated fault driver for writes'}
$d=Get-Content -LiteralPath $record -Raw | ConvertFrom-Json
if($d.port -ne 13326 -or $d.database -notmatch '^slg_test_[0-9a-f]{16}$'){throw 'Unexpected D6 database receipt'}
$previous=[Environment]::GetEnvironmentVariable('SLG_D6_ADMIN_DSN','Process')
Push-Location -LiteralPath $repo
try{
 $env:SLG_D6_ADMIN_DSN="root:$($d.rootPassword)@tcp(127.0.0.1:13326)/$($d.database)"
 $entryConfig='entry.json';if($FixtureSet -eq 'Fault'){$entryConfig='fault-entry.json'}
 $driverArgs=@('-config',(Join-Path $work $entryConfig))
 if($Action -eq 'Audit'){$driverArgs+=@('-audit',(Resolve-Path -LiteralPath $Manifest).Path)}
 if($Action -eq 'Resume'){$driverArgs+=@('-resume',(Resolve-Path -LiteralPath $Manifest).Path)}
 & go run ./scripts/d6-mixed @driverArgs
 if($LASTEXITCODE){throw 'D6 mixed validation failed; keep run files and request IDs'}
}finally{
 [Environment]::SetEnvironmentVariable('SLG_D6_ADMIN_DSN',$previous,'Process')
 Pop-Location
}
