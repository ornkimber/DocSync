param(
    [Parameter(Mandatory=$true)][ValidatePattern('^[a-p]{32}$')][string]$ExtensionId,
    [Alias('Home')][string]$RuntimeDirectory = (Join-Path (Split-Path -Parent $PSScriptRoot) 'runtime'),
    [string]$BinDirectory = (Join-Path (Split-Path -Parent $PSScriptRoot) 'bin')
)
$ErrorActionPreference = 'Stop'
$binPath = [IO.Path]::GetFullPath($BinDirectory)
$homePath = [IO.Path]::GetFullPath($RuntimeDirectory)
$hostExecutable = Join-Path $binPath 'docsync-host.exe'
if (-not (Test-Path -LiteralPath $hostExecutable -PathType Leaf)) { throw 'Build docsync-host.exe first.' }
$utf8 = New-Object System.Text.UTF8Encoding($false)
$settings = @{ home = $homePath; allowed_origin = "chrome-extension://$ExtensionId/" }
$manifest = @{
    name = 'com.docsync.bridge'; description = 'DocSync local documentation bridge'
    path = $hostExecutable; type = 'stdio'; allowed_origins = @("chrome-extension://$ExtensionId/")
}
[IO.File]::WriteAllText((Join-Path $binPath 'docsync-host.json'), ($settings | ConvertTo-Json), $utf8)
[IO.File]::WriteAllText((Join-Path $binPath 'native-host.json'), ($manifest | ConvertTo-Json), $utf8)
Write-Output "Prepared native host files in $binPath. No browser registry or startup settings changed."
