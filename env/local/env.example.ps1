# Copy this file to .local/env.ps1 and set your local database password.
$env:SLG_DSN = 'root:YOUR_PASSWORD@tcp(127.0.0.1:3308)/my_clan_wars'
$slgTokenPath = Join-Path $PSScriptRoot 'dev-token.txt'
if (-not (Test-Path -LiteralPath $slgTokenPath)) {
    [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(24)) | Set-Content -LiteralPath $slgTokenPath -NoNewline
}
$env:SLG_DEV_TOKEN = (Get-Content -LiteralPath $slgTokenPath -Raw).Trim()
