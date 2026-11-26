$ErrorActionPreference = 'Stop'
$previousGoOS = $env:GOOS
$previousGoArch = $env:GOARCH
$previousCGO = $env:CGO_ENABLED
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $null = New-Item -ItemType Directory -Force -Path bin
    go build -mod=readonly -trimpath -ldflags '-H=windowsgui -s -w' -o bin/AutoLighter.exe ./cmd/autolighter
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
    $null = New-Item -ItemType Directory -Force -Path bin/locales
    Copy-Item -Path internal/i18n/locales/*.ini -Destination bin/locales -Force
    Compress-Archive -LiteralPath bin/AutoLighter.exe,internal/i18n/locales -DestinationPath bin/AutoLighter-windows-x64.zip -Force
    Write-Output (Resolve-Path -LiteralPath bin/AutoLighter.exe).Path
} finally {
    $env:GOOS = $previousGoOS
    $env:GOARCH = $previousGoArch
    $env:CGO_ENABLED = $previousCGO
    Pop-Location
}
