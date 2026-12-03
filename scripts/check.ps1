$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
Push-Location $project
try {
    go test ./... -count=1
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go vet failed' }
    Push-Location extension
    try {
        npm.cmd run typecheck
        if ($LASTEXITCODE -ne 0) { throw 'TypeScript check failed' }
        npm.cmd test
        if ($LASTEXITCODE -ne 0) { throw 'Extension unit tests failed' }
        npm.cmd run build
        if ($LASTEXITCODE -ne 0) { throw 'Extension build failed' }
    } finally { Pop-Location }
} finally { Pop-Location }
