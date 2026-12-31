param([string]$Sdk = $env:EMSDK, [switch]$SkipExport, [switch]$Rebuild)
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    if (!$Sdk) { $Sdk = 'D:/Work/emsdk' }
    $Sdk = (Resolve-Path $Sdk).Path
    if (!$env:AX_ROOT) {
        $hub = Get-Content "$env:LOCALAPPDATA/AxmolHub/hub-state.json" -Raw -Encoding UTF8 | ConvertFrom-Json
        $env:AX_ROOT = $hub.DefaultEnginePath
    }
    if (!(Test-Path "$env:AX_ROOT/core/CMakeLists.txt")) { throw 'Set AX_ROOT to Axmol 2.11.9' }
    if (!$SkipExport) {
        go run ./tools/rules
        if ($LASTEXITCODE) { throw 'Rules compilation failed' }
    }
    $env:EMSDK = $Sdk
    $env:EM_CONFIG = "$Sdk/.emscripten"
    $python = Get-ChildItem "$Sdk/python/*/python.exe" | Select-Object -First 1
    if ($python) { $env:EMSDK_PYTHON = $python.FullName }
    $env:Path = "$Sdk/upstream/emscripten;$Sdk/upstream/bin;$env:Path"
    emcmake.bat cmake -S . -B build-web -G Ninja -DCMAKE_BUILD_TYPE=Release -DWASM=ON
    if ($LASTEXITCODE) { throw 'CMake configure failed' }
    if ($Rebuild) {
        cmake -E touch build-web/game-rebuild.stamp
        if ($LASTEXITCODE) { throw 'Could not request a game rebuild' }
    }
    cmake --build build-web --target CloudMeadow -j 8
    if ($LASTEXITCODE) { throw 'WebAssembly build failed' }
    $bin = 'build-web/bin/CloudMeadow'
    $out = 'release/web'
    New-Item -ItemType Directory -Force $out | Out-Null
    Copy-Item "$bin/CloudMeadow.html" "$out/index.html" -Force
    foreach ($ext in 'js','wasm','data') {
        Copy-Item "$bin/CloudMeadow.$ext" $out -Force
    }
    Copy-Item "$env:AX_ROOT/LICENSE" "$out/AXMOL-LICENSE.txt" -Force
    Copy-Item 'SPINE-LICENSE.txt' $out -Force
    Copy-Item 'SPINE-CPP-LICENSE.txt' $out -Force
    Compress-Archive -Path "$out/*" -DestinationPath 'CloudMeadow-web.zip' -Force
    Write-Host "Ready: $PSScriptRoot/release/web"
} finally {
    Pop-Location
}
