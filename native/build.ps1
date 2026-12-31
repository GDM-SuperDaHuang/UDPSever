param([switch]$SkipExport, [switch]$Test, [switch]$Preview)
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    if (!$env:AX_ROOT) {
        $hub = Get-Content -LiteralPath "$env:LOCALAPPDATA/AxmolHub/hub-state.json" -Raw -Encoding UTF8 | ConvertFrom-Json
        $env:AX_ROOT = $hub.DefaultEnginePath
    }
    if (!(Test-Path "$env:AX_ROOT/core/CMakeLists.txt")) { throw 'Set AX_ROOT to the Axmol 2.11.9 directory' }
    if (!$SkipExport) {
        go run ./tools/rules
        if ($LASTEXITCODE) { throw 'Rules compilation failed' }
    }
    cmake -S . -B build -G 'Visual Studio 17 2022' -A x64
    if ($LASTEXITCODE) { throw 'CMake configure failed' }
    $targets = @('CloudMeadow')
    if ($Test) { $targets += 'replay', 'online_test' }
    cmake --build build --config Release --parallel 6 --target $targets
    if ($LASTEXITCODE) { throw 'Build failed' }
    if ($Test) {
        & ./build/Release/replay.exe
        if ($LASTEXITCODE) { throw 'Replay test failed' }
        & ./tests/loopback.ps1
    }

    $bin = 'build/bin/CloudMeadow/Release'
    $out = 'release/CloudMeadow'
    New-Item -ItemType Directory -Force "$out/Content","$out/axslc" | Out-Null
    Copy-Item -LiteralPath "$bin/CloudMeadow.exe" -Destination $out -Force
    Copy-Item "$bin/*.dll" -Destination $out -Force
    Copy-Item 'build/rig-assets/*' -Destination "$out/Content" -Recurse -Force
    Copy-Item 'build/runtime/axslc/*' -Destination "$out/axslc" -Recurse -Force
    Copy-Item -LiteralPath "$env:AX_ROOT/LICENSE" -Destination "$out/AXMOL-LICENSE.txt"
    Copy-Item -LiteralPath 'SPINE-LICENSE.txt' -Destination $out
    Copy-Item -LiteralPath 'SPINE-CPP-LICENSE.txt' -Destination $out
    Copy-Item -LiteralPath 'README.md' -Destination $out
    if ($Preview) { & ./tools/preview.ps1 }
    Compress-Archive -Path $out -DestinationPath 'CloudMeadow-win64.zip' -Force
    Write-Host "Ready: $PSScriptRoot/$out/CloudMeadow.exe"
} finally {
    Pop-Location
}
