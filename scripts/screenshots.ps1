$ErrorActionPreference = 'Stop'
$previousPreviewDir = $env:AUTOLIGHTER_PREVIEW_DIR
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $dir = New-Item -ItemType Directory -Force -Path docs/screenshots
    $env:AUTOLIGHTER_PREVIEW_DIR = $dir.FullName
    go test -count=1 -run '^TestRenderMenu$' ./internal/tray
    if ($LASTEXITCODE -ne 0) { throw "Menu rendering failed with exit code $LASTEXITCODE" }
} finally {
    $env:AUTOLIGHTER_PREVIEW_DIR = $previousPreviewDir
    Pop-Location
}
