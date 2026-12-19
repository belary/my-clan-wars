# Run in elevated Windows PowerShell after the Hyper-V reboot.
[CmdletBinding()]
param([switch]$UseDefaultSwitch,[switch]$ResumeOwnedDisk)
$ErrorActionPreference='Stop'
if (-not (Get-CimInstance Win32_ComputerSystem).HypervisorPresent) {
    throw 'Hyper-V is not active. Reboot Windows before creating the VM.'
}
Import-Module Hyper-V
$identity=[Security.Principal.WindowsIdentity]::GetCurrent()
if (-not ([Security.Principal.WindowsPrincipal]::new($identity)).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Run in an elevated Windows PowerShell terminal.'
}
$repo=Split-Path -Parent $PSScriptRoot
$work=Join-Path $repo '.local\d6-vm'
$name='slg-d6-app-b'
$switch='slg-d6-internal'
if ($UseDefaultSwitch) { $switch='Default Switch' }
$nat='slg-d6-nat'
$prefix='192.168.247.0/24'
$gateway='192.168.247.1'
$guest='192.168.247.2'
$seed=Join-Path $work 'seed.iso'
$disk=Join-Path $work 'guest\os.vhd'
$genericBase=Join-Path $work 'base\generic.vhdx'
if(Test-Path -LiteralPath $genericBase){$disk=Join-Path $work 'guest\os.vhdx'}
$state=Join-Path $work 'hyperv-created.json'
if (Get-VM -Name $name -ErrorAction SilentlyContinue) { throw 'VM name already exists. Inspect it instead of overwriting.' }
if (!$UseDefaultSwitch -and (Get-VMSwitch -Name $switch -ErrorAction SilentlyContinue)) { throw 'Switch already exists. Inspect prior creation state.' }
if (!$UseDefaultSwitch -and @(Get-NetNat).Count) { throw 'Existing WinNAT found. Review network compatibility before proceeding.' }
if (Get-NetRoute -AddressFamily IPv4 | Where-Object { $_.DestinationPrefix -eq $prefix }) { throw 'Subnet already routed.' }
if (Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.IPAddress -like '192.168.247.*' }) { throw 'Subnet in use.' }
if (Test-Path -LiteralPath (Split-Path $disk)) {
 if (!$ResumeOwnedDisk) { throw 'Guest directory already exists. Do not overwrite.' }
 $previous=Get-Content -LiteralPath $state -Raw | ConvertFrom-Json
 if ($previous.vm -ne $name -or $previous.disk -ne $disk -or $previous.stage -ne 'disk copied') { throw 'Unrecognized partial creation state.' }
}
$bases=@(Get-ChildItem -LiteralPath (Join-Path $work 'base') -Recurse -File -Filter '*.vhd')
if(Test-Path -LiteralPath $genericBase){$bases=@(Get-Item -LiteralPath $genericBase)}
if ($bases.Count -ne 1 -or !(Test-Path -LiteralPath $seed)) { throw 'Need one verified base VHD and a seed ISO.' }
$manifest=Join-Path $work 'base-sha256.json'
if(Test-Path -LiteralPath $genericBase){$manifest=Join-Path $work 'generic-base-sha256.json'}
$expected=Get-Content -LiteralPath $manifest -Raw | ConvertFrom-Json
if (!$ResumeOwnedDisk -and (Get-FileHash -LiteralPath $bases[0].FullName -Algorithm SHA256).Hash -ne $expected.vhd_sha256) { throw 'Base disk digest mismatch.' }
# Azure downloads contain a fixed VHD. Inspect the guest partition table.
$stream=[IO.File]::OpenRead($bases[0].FullName)
try {
    $header=New-Object byte[] 520
    if ($stream.Read($header,0,$header.Length) -ne $header.Length) { throw 'Truncated disk' }
    $gpt=[Text.Encoding]::ASCII.GetString($header,512,8) -eq 'EFI PART'
} finally { $stream.Dispose() }
$generation=1
if ($gpt -or $bases[0].Extension -eq '.vhdx') { $generation=2 }
if (!$ResumeOwnedDisk) {
 New-Item -ItemType Directory -Path (Split-Path $disk) | Out-Null
 Copy-Item -LiteralPath $bases[0].FullName -Destination $disk
} elseif ((Get-Item -LiteralPath $disk).Length -ne $bases[0].Length) { throw 'Partial disk copy. Inspect before resuming.' }
$receipt=[ordered]@{vm=$name;switch=$switch;nat=$nat;prefix=$prefix;host=$gateway;guest=$guest;disk=$disk;generation=$generation;stage='disk copied'}
$receipt | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding UTF8
try {
    if (!$UseDefaultSwitch) {
    New-VMSwitch -Name $switch -SwitchType Internal | Out-Null
    $receipt.stage='switch created'
    $receipt | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding UTF8
    $adapter=Get-NetAdapter -IncludeHidden | Where-Object Name -eq "vEthernet ($switch)"
    New-NetIPAddress -InterfaceIndex $adapter.ifIndex -IPAddress $gateway -PrefixLength 24 | Out-Null
    New-NetNat -Name $nat -InternalIPInterfaceAddressPrefix $prefix | Out-Null
    } else {
      $adapter=Get-NetAdapter -IncludeHidden | Where-Object Name -eq 'vEthernet (Default Switch)'
      $gateway=(Get-NetIPAddress -InterfaceIndex $adapter.ifIndex -AddressFamily IPv4).IPAddress
      $receipt.host=$gateway
      $receipt.guest='DHCP'
      $receipt.nat='Windows managed'
      $receipt.prefix='Windows managed'
      $seed=Join-Path $work 'seed-default.iso'
      if (!(Test-Path -LiteralPath $seed)) { throw 'Missing DHCP seed ISO.' }
    }
    if ($generation -eq 2 -and [IO.Path]::GetExtension($disk) -eq '.vhd') {
      $vhdx=[IO.Path]::ChangeExtension($disk,'.vhdx')
      if (Test-Path -LiteralPath $vhdx) { throw 'Converted disk already exists. Inspect before retry.' }
      Convert-VHD -Path $disk -DestinationPath $vhdx -VHDType Dynamic
      $disk=$vhdx
      $receipt.disk=$disk
    }
    fsutil.exe sparse setflag $disk 0 | Out-Null
    if($LASTEXITCODE){throw 'Could not clear sparse file flag'}
    New-VM -Name $name -Generation $generation -MemoryStartupBytes 4GB -VHDPath $disk -Path (Join-Path $work 'guest') -SwitchName $switch | Out-Null
    Set-VM -Name $name -ProcessorCount 4 -AutomaticStartAction Nothing -AutomaticStopAction ShutDown
    Set-VMNetworkAdapter -VMName $name -StaticMacAddress '00155D247002'
    Set-VMMemory -VMName $name -DynamicMemoryEnabled $false
    if ($generation -eq 2) {
        Set-VMFirmware -VMName $name -EnableSecureBoot On -SecureBootTemplate MicrosoftUEFICertificateAuthority
        Add-VMDvdDrive -VMName $name -Path $seed
    } else {
        Set-VMDvdDrive -VMName $name -Path $seed
    }
    Resize-VHD -Path $disk -SizeBytes 60GB
    $receipt.stage='configured'
    $receipt | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding UTF8
    Start-VM -Name $name
    $receipt.stage='started'
    $receipt | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding UTF8
    Get-VM -Name $name | Select-Object Name,State,Generation,ProcessorCount,MemoryAssigned
} catch {
    $receipt.error=$_.Exception.Message
    $receipt | ConvertTo-Json | Set-Content -LiteralPath $state -Encoding UTF8
    throw
}
