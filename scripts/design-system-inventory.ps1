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

# The first four roots are the historical design-system inventory. The other
# roots are production packages which directly import MyGo UI and therefore
# must be visible when checking component ownership and package boundaries.
$sourceRoots = @(
    "internal/design",
    "internal/designsystem",
    "internal/desktop",
    "mobile"
)
$inventoryRoots = [ordered]@{
    "internal/design" = "desktop tokens, theme and geometry"
    "internal/designsystem" = "desktop stateless primitives"
    "internal/desktop" = "desktop pages, wrappers and domain composition"
    "mobile" = "mobile shell, remote projection and mobile controls"
    "internal/workbench" = "file/browser/terminal workbench and editor surfaces"
    "internal/linkui" = "links, markdown and text-selection UI adapters"
    "internal/i18n/view" = "context-bound localized view helpers"
    "internal/assets" = "icons, glyphs, fonts and UI media assets"
    "cmd/gcode" = "production application/window UI entry points"
}

function Get-RelativePath([string]$Path) {
    $resolved = [System.IO.Path]::GetFullPath($Path)
    return $resolved.Substring($rootPath.Length).TrimStart([char]92, [char]47) -replace '\\', '/'
}

function Test-EligibleGoPath([string]$Relative, [string]$Name) {
    if ($Name -like "*_test.go" -or $Name -like "*_fixture.go") {
        return $false
    }
    if ($Relative -match '(^|/)(third_party|vendor|testdata|output|generated)(/|$)') {
        return $false
    }
    # Fixture applications and copied fixture trees are test-only UI harnesses,
    # even when their file names do not end in _fixture.go.
    if ($Relative -match '(^|/)[^/]*fixture[^/]*(/|$)') {
        return $false
    }
    return $true
}

function Get-EligibleGoFiles {
    foreach ($file in Get-ChildItem -LiteralPath $rootPath -Recurse -File -Filter "*.go") {
        $relative = Get-RelativePath $file.FullName
        if (Test-EligibleGoPath $relative $file.Name) {
            $file
        }
    }
}

function Test-MyGoUIImport([string]$Path) {
    # This deliberately recognizes import declarations rather than every
    # occurrence of the path, avoiding comments and ordinary string literals.
    # It is still a textual check, not go/parser; build tags and generated
    # imports are outside the evidence provided by this script.
    $importPattern = '^\s*(?:import\s+)?(?:(?:[A-Za-z_][A-Za-z0-9_]*|\.)\s+)?[\"]github\.com/egoist/mygo/ui(?:/|[\"])'
    foreach ($line in @(Get-Content -LiteralPath $Path)) {
        if ($line -match $importPattern) {
            return $true
        }
    }
    return $false
}

$repositoryFiles = @(Get-EligibleGoFiles | Sort-Object FullName)
$files = @($repositoryFiles | Where-Object {
    $relative = Get-RelativePath $_.FullName
    $matched = $false
    foreach ($sourceRoot in $sourceRoots) {
        if ($relative -like "$sourceRoot/*") {
            $matched = $true
            break
        }
    }
    $matched
})
$uiImportFiles = @($repositoryFiles | Where-Object { Test-MyGoUIImport $_.FullName })

function Get-TopLevelDeclarations([string]$Path) {
    $lines = @(Get-Content -LiteralPath $Path)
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
            $signature = $match.Groups["signature"].Value.Trim()
            $result += [pscustomobject]@{
                Kind = "func"
                Name = $match.Groups["name"].Value
                Signature = $signature
                Line = $declarationLine + 1
                ReturnsUIElement = $signature -match '\)\s*(?:ui\.Element|\([^{}]*\bui\.Element\b[^{}]*\))\s*\{?$'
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

function Test-UIDeclaration($Declaration) {
    if ($Declaration.Kind -ne "func") {
        return $false
    }
    return $Declaration.ReturnsUIElement -or
        $Declaration.Signature -match '\*ui\.Context' -or
        $Declaration.Signature -match '\bui\.(?:Element|Painter|SVG|ImageSource|Font|Color|Rect|Span|Theme|Menu|SelectedText)\b'
}

function Get-UIRole($Declaration) {
    if ($Declaration.ReturnsUIElement) {
        return "returns ui.Element"
    }
    if ($Declaration.Signature -match '\*ui\.Context') {
        return "ui.Context entry/helper"
    }
    return "MyGo UI type helper"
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

function Write-UIImportFileList([object[]]$Items) {
    foreach ($item in $Items) {
        $relative = Get-RelativePath $item.FullName
        $declarations = @(Get-TopLevelDeclarations $item.FullName | Where-Object { Test-UIDeclaration $_ })
        if ($declarations.Count -eq 0) {
            Write-Output "- ``$relative`` - direct MyGo UI import; no top-level UI signature recognized (may be an editor/asset/state helper)"
            continue
        }
        $names = @($declarations | ForEach-Object { "``$($_.Name)``@$($_.Line) [$((Get-UIRole $_))]" }) -join "; "
        Write-Output "- ``$relative`` - $names"
    }
}

Write-Output "# GCode design-system source inventory"
Write-Output "Generated: $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss K')"
Write-Output "Root: ``$rootPath``"
Write-Output "Eligible repository Go files: $($repositoryFiles.Count)"
Write-Output "Historical design-system roots Go files: $($files.Count)"
Write-Output "Direct MyGo UI import files: $($uiImportFiles.Count)"
Write-Output "Excluded: *_test.go, *_fixture.go, fixture directories, third_party/, vendor/, testdata/, output/, generated/"

Write-Heading "Repository inventory buckets"
foreach ($bucket in $inventoryRoots.GetEnumerator()) {
    $allInBucket = @($repositoryFiles | Where-Object { (Get-RelativePath $_.FullName) -like "$($bucket.Key)/*" })
    $uiInBucket = @($uiImportFiles | Where-Object { (Get-RelativePath $_.FullName) -like "$($bucket.Key)/*" })
    Write-Output "- ``$($bucket.Key)`` - eligible Go files: $($allInBucket.Count); direct MyGo UI imports: $($uiInBucket.Count); owner: $($bucket.Value)"
}

Write-Heading "Historical design-system source buckets"
foreach ($sourceRoot in $sourceRoots) {
    Write-FileList @($files | Where-Object { (Get-RelativePath $_.FullName) -like "$sourceRoot/*" })
}

Write-Heading "Repository-wide MyGo UI import files and UI-signature declarations"
Write-UIImportFileList $uiImportFiles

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

Write-Heading "Repository-local composable constructors returning ui.Element"
foreach ($file in $repositoryFiles) {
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
foreach ($file in $uiImportFiles) {
    $relative = Get-RelativePath $file.FullName
    $uiFunctions = @(Get-TopLevelDeclarations $file.FullName | Where-Object {
        $_.Kind -eq "func" -and $_.Signature -match "\*ui\.Context"
    })
    if ($uiFunctions.Count -eq 0) {
        continue
    }
    Write-Output "- ``$relative`` - $($uiFunctions.Count) functions with ``*ui.Context``"
}
