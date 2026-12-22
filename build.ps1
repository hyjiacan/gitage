# Build the frontend and cross-compile backend binaries into dist/.
# The version is injected as yy.MM.DD (current date).
$ErrorActionPreference = 'Stop'

Set-Location -LiteralPath $PSScriptRoot

$version = if ($env:VERSION) { $env:VERSION } else { Get-Date -Format 'yy.MM.dd' }
$outDir = Join-Path $PSScriptRoot 'dist'

if ($env:SKIP_WEB -ne '1') {
  Write-Host '==> Building frontend...'
  Push-Location -LiteralPath (Join-Path $PSScriptRoot 'web')
  try {
    pnpm run build
    if ($LASTEXITCODE -ne 0) { throw "frontend build failed (exit $LASTEXITCODE)" }
  } finally {
    Pop-Location
  }
}

New-Item -ItemType Directory -Force -Path $outDir | Out-Null

function Build-Target {
  param(
    [string]$Goos,
    [string]$Goarch
  )

  $fileName = "gitage-$Goos-$Goarch"
  if ($Goos -eq 'windows') { $fileName += '.exe' }
  $output = Join-Path $outDir $fileName

  $saved = @{
    CGO_ENABLED = $env:CGO_ENABLED
    GOOS        = $env:GOOS
    GOARCH      = $env:GOARCH
  }
  try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = $Goos
    $env:GOARCH = $Goarch
    Write-Host "==> Building $Goos/$Goarch (version $version)..."
    go build -ldflags "-X main.Version=$version" -o $output ./cmd/gitage
    if ($LASTEXITCODE -ne 0) { throw "build failed for $Goos/$Goarch (exit $LASTEXITCODE)" }
  } finally {
    $env:CGO_ENABLED = $saved.CGO_ENABLED
    $env:GOOS = $saved.GOOS
    $env:GOARCH = $saved.GOARCH
  }
}

Build-Target -Goos 'windows' -Goarch 'amd64'
Build-Target -Goos 'linux' -Goarch 'amd64'

Write-Host "==> Build complete (version $version):"
Write-Host "    dist/gitage-windows-amd64.exe"
Write-Host "    dist/gitage-linux-amd64"
