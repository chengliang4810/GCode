param(
    [string]$Before,
    [string]$After,
    [string]$Destination,
    [string]$BeforeSync = $Before
)
$ErrorActionPreference = 'Stop'
$env:GOMAXPROCS = '6'
$env:CGO_ENABLED = '0'
$root = (Get-Location).Path
$folders = @{before = (Resolve-Path $Before).Path; after = (Resolve-Path $After).Path}
$sync = (Resolve-Path $BeforeSync).Path
$out = (New-Item -ItemType Directory -Path $Destination).FullName
foreach ($name in 'before', 'after') {
    New-Item -ItemType Directory -Path (Join-Path $out $name) | Out-Null
}

function Measure-GCodeBenchmarks([string]$Package, [string]$Pattern, [string]$Label, [string]$Duration) {
    $path = switch ($Package) {
        'hostkit' { 'hostkit' }
        'store' { 'internal/session/store' }
        'tree' { 'internal/session/tree' }
        'wire' { 'internal/remote/wire' }
        default { "internal/$Package" }
    }
    Write-Output "$Label $(Get-Date -Format o)"
    Push-Location (Join-Path $root $path)
    try {
        foreach ($round in 1..6) {
            $order = if ($round % 2) { 'before', 'after' } else { 'after', 'before' }
            foreach ($name in $order) {
                $binary = $folders[$name]
                if ($Label -like 'sync-*' -and $name -eq 'before') { $binary = $sync }
                $log = Join-Path $out "$name/$Label.txt"
                & "$binary/$Package.test.exe" '-test.run=^$' "-test.bench=$Pattern" '-test.benchmem' "-test.benchtime=$Duration" '-test.count=1' *>> $log
                if ($LASTEXITCODE) {
                    Get-Content -Tail 12 $log
                    throw "$Label $name failed"
                }
            }
        }
    } finally {
        Pop-Location
    }
}

$cases = [ordered]@{
    wire = 'ApplyMessageBatch|ShellOf|MessagePageOf'
    hostkit = 'MobileFrameProjection'
    store = 'SessionRecordProgressEncoding|LoadSharedRoot|SessionRecordLoadedHeap'
    model = 'MessagesToolHistory|StreamAccumulation'
    agent = 'HookConditionMatches|ReadLogPage'
    tree = 'JournalProject'
    desktop = 'WrapThought|TranscriptLongSession|TranscriptMessageChanged|TranscriptWheel|ActivityDetailTenThousandLinesColdCache|ActivityDetailTenThousandLinesWarmCache'
    workspace = 'BatchChangeEvent|ReplyStats'
    workbench = 'FileTreeChildren'
    accounting = 'RefreshLongConversation|RefreshOneOfManySessions'
    appusage = 'UsageSessionUpdate'
}
foreach ($pair in $cases.GetEnumerator()) {
    Measure-GCodeBenchmarks $pair.Key "^Benchmark($($pair.Value))$" $pair.Key '200ms'
}
Measure-GCodeBenchmarks 'wire' '^BenchmarkApplyFilePatch$' 'sync-wire' '200ms'
Measure-GCodeBenchmarks 'hostkit' '^BenchmarkMobileWatchFrame$' 'sync-hostkit' '200ms'
Measure-GCodeBenchmarks 'desktop' '^BenchmarkTranscriptMessageChanged$' 'fixed-changed' '200x'
Measure-GCodeBenchmarks 'desktop' '^BenchmarkTranscriptLongSession$/^turns=.*/^stream-while-reading-history$' 'fixed-stream' '200x'
