$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot "..")
try {
    & go test -mod=vendor ./...
    if ($LASTEXITCODE -ne 0) { throw 'Tests failed.' }
    New-Item -Path 'dist' -ItemType Directory -Force | Out-Null
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    & go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui' -o 'dist/TSE_TimePlot.exe' ./cmd/tse-timeplot
    if ($LASTEXITCODE -ne 0) { throw 'Build failed.' }
    Write-Output 'Built dist/TSE_TimePlot.exe'
} finally {
    Pop-Location
}
