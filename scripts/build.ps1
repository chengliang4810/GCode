[CmdletBinding()]
param(
    [ValidateSet('windows/amd64', 'darwin/amd64', 'darwin/arm64', 'darwin/universal')]
    [string[]]$Targets = @('windows/amd64'),
    [string]$OutDir = 'build',
    [switch]$Local
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$output = [IO.Path]::GetFullPath((Join-Path $root $OutDir))
if (-not $output.StartsWith($root + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
    throw "Build output must be inside this checkout: $output"
}
$platforms = $Targets -join ','
$previous = $env:CGO_ENABLED, $env:NO_COLOR, $env:GOWORK, $env:MYGO_LDFLAGS, $env:MYGO_UPDATER_PRIVATE_KEY
Push-Location -LiteralPath $root
try {
    $env:CGO_ENABLED = '0'
    $env:NO_COLOR = '1'
    $env:GOWORK = 'off'
    if ($Local) { $env:MYGO_UPDATER_PRIVATE_KEY = $null }
    $env:MYGO_LDFLAGS = go run ./scripts/check-framework.go -ldflags
    if ($LASTEXITCODE -ne 0) { throw 'Pinned MyGo source verification failed.' }
    if (-not $Local) {
        if (-not $env:MYGO_UPDATER_PRIVATE_KEY) {
            $file = $env:GCODE_UPDATE_PRIVATE_KEY_FILE
            if (-not $file) { $file = Join-Path $HOME '.gcode/update-keys/mygo-update.key' }
            if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw 'Missing release signing key. See docs/updates.md or use -Local.' }
            $env:MYGO_UPDATER_PRIVATE_KEY = [IO.File]::ReadAllText($file).Trim()
        }
        go run ./scripts/check-updates.go -check-key
        if ($LASTEXITCODE -ne 0) { throw 'Update signing key verification failed.' }
    }
    go tool mygo build -platform $platforms -o $output -skip-notarize
    if ($LASTEXITCODE -ne 0) { throw 'MyGo build failed.' }
    $env:MYGO_UPDATER_PRIVATE_KEY = $null
    go run ./scripts/verify-package -root $output -targets $platforms
    if ($LASTEXITCODE -ne 0) { throw 'Package verification failed.' }
    if (-not $Local) {
        go run ./scripts/check-updates.go -root $output -targets $platforms
        if ($LASTEXITCODE -ne 0) { throw 'Signed update verification failed.' }
    }
} finally {
    $env:CGO_ENABLED, $env:NO_COLOR, $env:GOWORK, $env:MYGO_LDFLAGS, $env:MYGO_UPDATER_PRIVATE_KEY = $previous
    Pop-Location
}
