param(
    [ValidateSet('Chrome','Chromium','Edge')][string]$Browser = 'Chrome',
    [string]$Manifest = (Join-Path (Split-Path -Parent $PSScriptRoot) 'bin/native-host.json'),
    [switch]$Unregister
)
# Explicit user-invoked per-user installation/removal. Never executed by build.
$ErrorActionPreference = 'Stop'
$manifestPath = [IO.Path]::GetFullPath($Manifest)
$base = switch ($Browser) {
    'Chrome' { 'HKCU:\Software\Google\Chrome\NativeMessagingHosts' }
    'Chromium' { 'HKCU:\Software\Chromium\NativeMessagingHosts' }
    'Edge' { 'HKCU:\Software\Microsoft\Edge\NativeMessagingHosts' }
}
$key = Join-Path $base 'com.docsync.bridge'
$current = if (Test-Path -LiteralPath $key) { (Get-Item -LiteralPath $key).GetValue('') } else { $null }
if ($current -and $current -ne $manifestPath) { throw "Refusing to change a different existing DocSync installation: $current" }
if ($Unregister) {
    if (Test-Path -LiteralPath $key) { Remove-Item -LiteralPath $key }
    Write-Output "Removed DocSync native host registration for $Browser; all documents retained."
    return
}
if (-not (Test-Path -LiteralPath $manifestPath -PathType Leaf)) { throw 'Run prepare-native.ps1 first.' }
$content = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
if ($content.name -ne 'com.docsync.bridge' -or -not (Test-Path -LiteralPath $content.path -PathType Leaf)) { throw 'Invalid native manifest.' }
New-Item -Path $key -Force | Out-Null
Set-Item -LiteralPath $key -Value $manifestPath
Write-Output "Registered DocSync for $Browser in the current user registry. Restart/reconnect the extension."
