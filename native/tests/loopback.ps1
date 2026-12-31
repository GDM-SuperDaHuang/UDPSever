$ErrorActionPreference = 'Stop'
Push-Location "$PSScriptRoot/.."
try {
    $rooms = @{}
    foreach ($i in 1..3) {
        $rooms["$i"] = @{ durationSeconds=3; playerCount=2*$i; maxLives=3 }
    }
    $rooms['1'].maxLives = 1
    $rooms | ConvertTo-Json | Set-Content -Encoding ASCII build/test-rooms.json
    $env:UDP_HOST = '127.0.0.1'
    $env:UDP_PORT = '18946'
    go build -o build/test-relay.exe ../app/udp
    if ($LASTEXITCODE) { throw 'Go build failed' }
    $relay = Start-Process -FilePath build/test-relay.exe -ArgumentList '-addr','127.0.0.1:18946','-room-config','build/test-rooms.json','-start-delay','1s','-ready-ahead','200ms' -PassThru -WindowStyle Hidden -RedirectStandardOutput build/relay.log -RedirectStandardError build/relay.err
    Start-Sleep -Milliseconds 350
    if ($relay.HasExited) { throw 'Test relay failed to start' }
    & ./build/Release/online_test.exe
    if ($LASTEXITCODE) { throw "Network test failed $LASTEXITCODE" }
} finally {
    if ($relay -and !$relay.HasExited) { $relay.Kill() }
    Pop-Location
}
