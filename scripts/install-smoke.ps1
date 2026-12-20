[CmdletBinding()]
param([string]$ReleaseDir = 'build/windows-amd64', [switch]$ExtractOnly)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$release = (Resolve-Path -LiteralPath (Join-Path $root $ReleaseDir)).Path
$output = Join-Path $root ('output/install-smoke-' + [guid]::NewGuid().ToString('N'))
$install = Join-Path $output 'application'
$profilePath = Join-Path $output 'profile'
if (-not $release.StartsWith($root + '\', [StringComparison]::OrdinalIgnoreCase)) { throw 'Build must be inside this checkout.' }
$setup = @(Get-ChildItem -LiteralPath $release -Filter 'gcode-setup-*.exe' -File)
if ($setup.Count -ne 1) { throw 'Expected one Windows installer.' }
$registry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.gcode.gcode'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'GCode.lnk'
$desktopShortcut = Join-Path ([Environment]::GetFolderPath('DesktopDirectory')) 'GCode.lnk'
if (-not $ExtractOnly -and ((Test-Path -LiteralPath $registry) -or (Test-Path -LiteralPath $shortcut) -or (Test-Path -LiteralPath $desktopShortcut))) {
    throw 'An installation or shortcut already exists. Use -ExtractOnly to check the installer without changing registration.'
}
New-Item -ItemType Directory -Path $output | Out-Null
$result = [ordered]@{
    installerSha256 = (Get-FileHash -LiteralPath $setup[0].FullName).Hash
    extractedOnly = [bool]$ExtractOnly
    verifiedFiles = 0
    started = $false
}
if (-not ('GCodeSmoke.Window' -as [type])) {
    Add-Type -Namespace GCodeSmoke -Name Window -MemberDefinition @'
[DllImport("user32.dll", CharSet=CharSet.Unicode)]
static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string className, string title);
[DllImport("user32.dll")]
static extern uint GetWindowThreadProcessId(IntPtr window, out uint owner);
[DllImport("user32.dll")]
static extern bool PostMessageW(IntPtr window, uint message, IntPtr w, IntPtr l);
public static bool Close(uint process) {
    IntPtr window = IntPtr.Zero;
    while ((window = FindWindowEx(IntPtr.Zero, window, "MyGoWindow", "GCode")) != IntPtr.Zero) {
        uint owner;
        if (GetWindowThreadProcessId(window, out owner) != 0 && owner == process)
            return PostMessageW(window, 0x0010, IntPtr.Zero, IntPtr.Zero);
    }
    return false;
}
'@
}
$instance = $env:GCODE_ALLOW_MULTIPLE_INSTANCE
$app = $null
try {
    if ($ExtractOnly) {
        $tool = Get-Command 7z.exe -ErrorAction SilentlyContinue
        $sevenZip = if ($tool) { $tool.Source } else { Join-Path $env:ProgramFiles '7-Zip\7z.exe' }
        & $sevenZip x $setup[0].FullName "-o$install" -y | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Cannot extract the NSIS package with 7-Zip.' }
    } else {
        $installer = Start-Process -FilePath $setup[0].FullName -ArgumentList '/S', "/D=$install" -WindowStyle Hidden -PassThru -Wait
        if ($installer.ExitCode -ne 0) { throw "Installer exited $($installer.ExitCode)." }
        $registration = Get-ItemProperty -LiteralPath $registry
        if ($registration.InstallLocation -ne $install -or $registration.DisplayName -ne 'GCode') { throw 'Wrong installation registration.' }
        if (-not (Test-Path -LiteralPath $shortcut)) { throw 'Missing Start menu shortcut.' }
    }
    $files = @('GCode.exe', 'ghostty-vt.dll', 'THIRD_PARTY_NOTICES.md', '.mygo-files')
    $files += Get-ChildItem -LiteralPath (Join-Path $release 'licenses') -Recurse -File | ForEach-Object { $_.FullName.Substring($release.Length + 1) }
    foreach ($file in $files) {
        $expected = Get-FileHash -LiteralPath (Join-Path $release $file)
        $actual = Get-FileHash -LiteralPath (Join-Path $install $file)
        if ($expected.Hash -ne $actual.Hash) { throw "Package content mismatch: $file" }
        $result.verifiedFiles++
    }
    $env:GCODE_ALLOW_MULTIPLE_INSTANCE = '1'
    $settings = Join-Path $profilePath 'settings.json'
    $arguments = @('--local', '--data-dir', ('"' + $profilePath + '"'), '--language', 'en', '--appearance', 'dark')
    $app = Start-Process -FilePath (Join-Path $install 'GCode.exe') -WorkingDirectory $output -ArgumentList $arguments -WindowStyle Hidden -PassThru
    $timeout = [Diagnostics.Stopwatch]::StartNew()
    do {
        Start-Sleep -Milliseconds 150
        $app.Refresh()
        if ($app.HasExited) { throw "Application exited during startup ($($app.ExitCode))." }
        if ($timeout.Elapsed.TotalSeconds -gt 45) { throw 'Timed out waiting for the window and local settings.' }
    } until ((Test-Path -LiteralPath $settings) -and [GCodeSmoke.Window]::Close($app.Id))
    $saved = Get-Content -LiteralPath $settings -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($saved.general.language -ne 'en' -or $saved.appearance.mode -ne 'dark') { throw 'Local settings were not persisted.' }
    if (-not $app.WaitForExit(15000) -or $app.ExitCode -ne 0) { throw 'Application did not close cleanly.' }
    $result.started = $true
} finally {
    $env:GCODE_ALLOW_MULTIPLE_INSTANCE = $instance
    if ($app -and -not $app.HasExited) { $app.Kill(); $app.WaitForExit() }
    if (-not $ExtractOnly -and (Test-Path -LiteralPath (Join-Path $install 'Uninstall.exe'))) {
        $uninstall = Start-Process -FilePath (Join-Path $install 'Uninstall.exe') -ArgumentList '/S' -WindowStyle Hidden -PassThru -Wait
        $timeout = [Diagnostics.Stopwatch]::StartNew()
        while ($timeout.Elapsed.TotalSeconds -lt 20 -and (Test-Path -LiteralPath $install)) { Start-Sleep -Milliseconds 200 }
        $result.removed = $uninstall.ExitCode -eq 0 -and -not ((Test-Path -LiteralPath $install) -or (Test-Path -LiteralPath $registry) -or (Test-Path -LiteralPath $shortcut))
    }
    $result | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $output 'result.json') -Encoding UTF8
}
if (-not $ExtractOnly -and -not $result.removed) { throw "Uninstall check failed. Inspect $output." }
Write-Output (Join-Path $output 'result.json')
