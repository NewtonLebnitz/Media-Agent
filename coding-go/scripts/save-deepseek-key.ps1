# Store a current-user DPAPI blob outside the source tree. Never pass a key on the command line.
[CmdletBinding()]
param([Parameter(Mandatory=$true)][string]$KeyFile)

$ErrorActionPreference = 'Stop'
if ([Environment]::OSVersion.Platform -ne 'Win32NT') { throw 'Windows only.' }
if (-not [IO.Path]::IsPathRooted($KeyFile) -or [IO.Path]::GetExtension($KeyFile) -cne '.dpapi') {
    throw 'Choose an absolute .dpapi path in an existing private directory.'
}
if (Test-Path -LiteralPath $KeyFile) { throw 'File already exists. Use a different name.' }
Add-Type -AssemblyName System.Security
$ptr = [IntPtr]::Zero
$secret = $null
$plain = $null
$check = $null
try {
    $secret = Read-Host 'DeepSeek API key (hidden, empty input cancels)' -AsSecureString
    if ($null -eq $secret -or $secret.Length -eq 0) { return }
    if ($secret.Length -lt 12 -or $secret.Length -gt 256) { throw 'Unexpected key length.' }
    $ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secret)
    $plain = New-Object byte[] $secret.Length
    for ($i = 0; $i -lt $plain.Length; $i++) {
        $value = [Runtime.InteropServices.Marshal]::ReadInt16($ptr, 2 * $i)
        if ($value -lt 33 -or $value -gt 126) { throw 'Invalid key character.' }
        $plain[$i] = [byte]$value
    }
    $scope = [Security.Cryptography.DataProtectionScope]::CurrentUser
    $blob = [Security.Cryptography.ProtectedData]::Protect($plain, $null, $scope)
    $check = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, $scope)
    if ($plain.Length -ne $check.Length) { throw 'Round trip failed.' }
    for ($i = 0; $i -lt $check.Length; $i++) {
        if ($plain[$i] -ne $check[$i]) { throw 'Round trip failed.' }
    }
    $target = [IO.File]::Open($KeyFile, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
    try {
        $target.Write($blob, 0, $blob.Length)
        $target.Flush($true)
    } finally { $target.Dispose() }
    Write-Output 'Saved for this Windows user. No network request was made.'
} finally {
    if ($ptr -ne [IntPtr]::Zero) { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr) }
    if ($null -ne $secret) { $secret.Dispose() }
    if ($null -ne $plain) { [Array]::Clear($plain, 0, $plain.Length) }
    if ($null -ne $check) { [Array]::Clear($check, 0, $check.Length) }
}
