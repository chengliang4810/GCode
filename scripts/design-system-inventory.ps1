[CmdletBinding()]
param(
    [string]$Root
)

# Read-only source inventory. It intentionally does not write a file, build the
# application, or inspect tests/fixtures/generated output. Redirect its output
# explicitly when a snapshot is wanted.
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Root)) {
    $Root = Join-Path $PSScriptRoot ".."
}
$rootPath = (Resolve-Path -LiteralPath $Root).Path
$sourceRoots = @(
    "internal/design",
    "internal/designsystem",
    "internal/desktop",
    "mobile"
)

$files = foreach ($sourceRoot in $sourceRoots) {
    $directory = Join-Path $rootPath $sourceRoot
    if (-not (Test-Path -LiteralPath $directory)) {
        continue
    }
    Get-ChildItem -LiteralPath $directory -Recurse -File -Filter "*.go" |
        Where-Object {
            $_.Name -notlike "*_test.go" -and
            $_.Name -notlike "*_fixture.go" -and
            $_.FullName -notmatch "[\\/]testdata[\\/]" -and
            $_.FullName -notmatch "[\\/]output[\\/]" -and
            $_.FullName -notmatch "[\\/]generated[\\/]"
        }
}
$files = @($files | ForEach-Object { $_ } | Sort-Object FullName)

function Get-RelativePath([string]$Path) {
    $resolved = (Resolve-Path -LiteralPath $Path).Path
    return $resolved.Substring($rootPath.Length).TrimStart('\', '/') -replace '\\', '/'
}

function Get-TopLevelDeclarations([string]$Path) {
    $lines = Get-Content -LiteralPath $Path
    $result = @()
    $inRawString = $false
    for ($index = 0; $index -lt $lines.Count; $index++) {
        $line = $lines[$index]
        $backtickCount = ([regex]::Matches($line, '`')).Count
        if ($inRawString) {
            if (($backtickCount % 2) -eq 1) {
                $inRawString = $false
            }
            continue
        }
        if (($backtickCount % 2) -eq 1) {
            $inRawString = $true
            continue
        }
        $declarationLine = $index
        $functionLine = $line
        if ($line -match '^func\b' -and $line -notmatch '\{') {
            # Go permits a function header to span lines. Join only the
            # header; do not treat the body as declarations.
            while ($index + 1 -lt $lines.Count) {
                $index++
                $functionLine += " " + $lines[$index].Trim()
                if ($lines[$index] -match '\{') {
                    break
                }
            }
        }
        $match = [regex]::Match($functionLine, '^func\s+(?:\([^)]*\)\s+)?(?<name>[A-Za-z_][A-Za-z0-9_]*)\s*(?<signature>.*)$')
        if ($match.Success) {
            $result += [pscustomobject]@{
                Kind = "func"
                Name = $match.Groups["name"].Value
                Signature = $match.Groups["signature"].Value.Trim()
                Line = $declarationLine + 1
                ReturnsUIElement = $match.Groups["signature"].Value.Trim() -match '\)\s*(?:ui\.Element|\([^{}]*ui\.Element[^{}]*\))\s*\{?$'
            }
            continue
        }
        $match = [regex]::Match($line, '^(?<kind>const|var)\s*\(\s*$')
        if ($match.Success) {
            $blockKind = $match.Groups["kind"].Value
            for ($index++; $index -lt $lines.Count; $index++) {
                $blockLine = $lines[$index]
                if ($blockLine -match '^\s*\)\s*$') {
                    break
                }
                $entry = [regex]::Match($blockLine, '^\s*(?<name>[A-Za-z_][A-Za-z0-9_]*)\b')
                if ($entry.Success) {
                    $result += [pscustomobject]@{
                        Kind = $blockKind
                        Name = $entry.Groups["name"].Value
                        Signature = $blockLine.Trim()
                        Line = $index + 1
                        ReturnsUIElement = $false
                    }
                }
            }
            continue
        }
        $match = [regex]::Match($line, '^(?<kind>type|const|var)\s+(?<name>[A-Za-z_][A-Za-z0-9_]*)')
        if ($match.Success) {
            $result += [pscustomobject]@{
                Kind = $match.Groups["kind"].Value
                Name = $match.Groups["name"].Value
                Signature = $line.Trim()
                Line = $index + 1
                ReturnsUIElement = $false
            }
        }
    }
    return $result
}

function Write-Heading([string]$Text) {
    Write-Output "`n### $Text`n"
}

function Write-FileList([object[]]$Items) {
    foreach ($item in $Items) {
        $relative = Get-RelativePath $item.FullName
        $declarations = @(Get-TopLevelDeclarations $item.FullName)
        $functions = @($declarations | Where-Object Kind -eq "func")
        $tokens = @($declarations | Where-Object Kind -ne "func")
        Write-Output "- ``$relative`` - top-level functions: $($functions.Count); type/const/var declarations: $($tokens.Count)"
    }
}

Write-Output "# GCode design-system source inventory"
Write-Output "Generated: $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss K')"
Write-Output "Root: ``$rootPath``"
Write-Output "Scanned Go files: $(@($files | ForEach-Object { $_.FullName }).Count)"
Write-Output "Excluded: *_test.go, *_fixture.go, testdata/, output/, generated/"

Write-Heading "Source buckets"
Write-FileList @($files | Where-Object { (Get-RelativePath $_.FullName) -like "internal/design/*" })
Write-FileList @($files | Where-Object { (Get-RelativePath $_.FullName) -like "internal/designsystem/*" })
Write-FileList @($files | Where-Object { (Get-RelativePath $_.FullName) -like "internal/desktop/*" })
Write-FileList @($files | Where-Object { (Get-RelativePath $_.FullName) -like "mobile/*" })

$componentFiles = @($files | Where-Object {
    $relative = Get-RelativePath $_.FullName
    $relative -like "internal/designsystem/*" -or
    $relative -in @(
        "internal/desktop/settings_controls.go",
        "internal/desktop/settings_page.go",
        "internal/desktop/widgets.go",
        "mobile/controls.go"
    )
})

Write-Heading "Shared component and constructor declarations"
foreach ($file in $componentFiles) {
    $relative = Get-RelativePath $file.FullName
    Write-Output "`n#### ``$relative``"
    foreach ($declaration in @(Get-TopLevelDeclarations $file.FullName)) {
        if ($declaration.Kind -eq "func") {
            $role = if ($declaration.ReturnsUIElement) { "returns ui.Element" } elseif ($declaration.Signature -match '\*ui\.Context') { "UI helper" } else { "support" }
            Write-Output "- $($declaration.Line): ``$($declaration.Name)`` [$role] - $($declaration.Signature)"
        } else {
            Write-Output "- $($declaration.Line): $($declaration.Kind) ``$($declaration.Name)`` - $($declaration.Signature)"
        }
    }
}

Write-Heading "Feature-local composable constructors returning ui.Element"
foreach ($file in $files) {
    $relative = Get-RelativePath $file.FullName
    if ($componentFiles.FullName -contains $file.FullName) {
        continue
    }
    $matches = @(Get-TopLevelDeclarations $file.FullName | Where-Object {
        $_.Kind -eq "func" -and $_.ReturnsUIElement
    })
    if ($matches.Count -eq 0) {
        continue
    }
    Write-Output "`n#### ``$relative``"
    foreach ($declaration in $matches) {
        Write-Output "- $($declaration.Line): ``$($declaration.Name)`` - $($declaration.Signature)"
    }
}

Write-Heading "Token and design declarations"
$tokenFiles = @($files | Where-Object {
    $relative = Get-RelativePath $_.FullName
    $relative -like "internal/design/*" -or $relative -eq "mobile/theme.go"
})
foreach ($file in $tokenFiles) {
    $relative = Get-RelativePath $file.FullName
    $declarations = @(Get-TopLevelDeclarations $file.FullName | Where-Object Kind -ne "func")
    if ($declarations.Count -eq 0) {
        continue
    }
    Write-Output "`n#### ``$relative``"
    foreach ($declaration in $declarations) {
        Write-Output "- $($declaration.Line): $($declaration.Kind) ``$($declaration.Name)``"
    }
}

Write-Heading "UI render entry files"
foreach ($file in $files) {
    $relative = Get-RelativePath $file.FullName
    if ($componentFiles.FullName -contains $file.FullName) {
        continue
    }
    $uiFunctions = @(Get-TopLevelDeclarations $file.FullName | Where-Object {
        $_.Kind -eq "func" -and $_.Signature -match "\*ui\.Context"
    })
    if ($uiFunctions.Count -eq 0) {
        continue
    }
    Write-Output "- ``$relative`` - $($uiFunctions.Count) functions with ``*ui.Context``"
}
