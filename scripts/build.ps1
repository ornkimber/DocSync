param([switch]$Windowed, [switch]$UseBuiltExtension)
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
Push-Location $project
try {
    New-Item -ItemType Directory -Force -Path bin | Out-Null
    if ($Windowed) { go build -trimpath -ldflags '-H=windowsgui -s -w' -o bin/docsync.exe ./cmd/docsync }
    else { go build -trimpath -o bin/docsync.exe ./cmd/docsync }
    if ($LASTEXITCODE -ne 0) { throw 'Application build failed' }
    go build -trimpath -ldflags '-H=windowsgui -s -w' -o 'bin/DocSync Desktop.exe' ./cmd/docsync
    if ($LASTEXITCODE -ne 0) { throw 'Desktop build failed' }
    go build -trimpath -o bin/docsync-host.exe ./cmd/docsync-host
    if ($LASTEXITCODE -ne 0) { throw 'Native host build failed' }
    Push-Location extension
    try {
        if (-not $UseBuiltExtension) {
            npm.cmd ci
            if ($LASTEXITCODE -ne 0) { throw 'Extension dependency install failed' }
            npm.cmd run build
            if ($LASTEXITCODE -ne 0) { throw 'Extension build failed' }
        }
        if (-not (Test-Path -LiteralPath '.output/chrome-mv3/manifest.json' -PathType Leaf)) {
            throw 'The Chrome extension build is missing'
        }
        $bundle = Join-Path $project 'bin/DocSync Extension'
        New-Item -ItemType Directory -Force -Path $bundle | Out-Null
        Get-ChildItem -LiteralPath '.output/chrome-mv3' -Force | Copy-Item -Destination $bundle -Recurse -Force
    } finally { Pop-Location }
} finally { Pop-Location }
