# Build a Windows release in a new ignored directory. Never copy the workspace.
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._-]{0,63}\z')]
    [string]$Version
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $repo
try {
    $platform = & go env GOOS GOARCH
    if ($LASTEXITCODE -ne 0 -or ($platform -join '/') -ne 'windows/amd64') {
        throw 'This package targets windows/amd64.'
    }
    $name = "my-clan-wars-$Version-windows-amd64"
    $out = Join-Path $repo ('.local/releases/' + [guid]::NewGuid().ToString('N'))
    $stage = Join-Path $out 'package'
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    $exe = Join-Path $stage 'slg.exe'
    & go build -mod=readonly -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$Version -X main.release=yes" -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
    $actual = & $exe -version
    if ($LASTEXITCODE -ne 0 -or $actual -cne "my-clan-wars $Version windows/amd64") {
        throw 'Version check failed'
    }
    foreach ($file in 'api.yaml','worker.yaml','migrate.yaml','nginx.conf','START.md') {
        Copy-Item -LiteralPath (Join-Path 'deploy' $file) -Destination $stage
    }
    $files = Get-ChildItem -LiteralPath $stage -File | Sort-Object Name
    $files | ForEach-Object {
        $digest = (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        "$digest  $($_.Name)"
    } | Set-Content -LiteralPath (Join-Path $stage 'SHA256SUMS.txt') -Encoding ascii
    $zip = Join-Path $out "$name.zip"
    Compress-Archive -LiteralPath (Get-ChildItem -LiteralPath $stage -File).FullName -DestinationPath $zip
    [pscustomobject]@{
        Version = $Version
        Archive = $zip
        SHA256 = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash
    }
} finally {
    Pop-Location
}
