param([ValidateSet('start','stop','restart')][string]$Action='start', [switch]$NoBrowser, [ValidateRange(1,65535)][int]$Port=8090, [switch]$Lan, [string]$LanAddress)
$ErrorActionPreference='Stop'
function Get-MeadowLanAddress {
    $choices = @(foreach ($nic in [Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces()) {
        if ($nic.OperationalStatus -ne 'Up') { continue }
        $cfg = $nic.GetIPProperties()
        if (!$LanAddress) {
            if ($nic.NetworkInterfaceType -notin 'Ethernet','Wireless80211') { continue }
            if (!($cfg.GatewayAddresses | Where-Object { $_.Address.AddressFamily -eq 'InterNetwork' })) { continue }
        }
        foreach ($item in $cfg.UnicastAddresses) {
            $ip = $item.Address.IPAddressToString
            if ($ip -notmatch '^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)') { continue }
            if (!$LanAddress -or $LanAddress -eq $ip) { $ip }
        }
    })
    if ($choices.Count -ne 1) {
        throw "Select one local IPv4 with -LanAddress (run ipconfig). Candidates: $($choices -join ', ')"
    }
    return $choices[0]
}
Push-Location $PSScriptRoot
try {
    $state = 'build-web/local-server.json'
    $env:MEADOW_LAN = $null
    $address = '127.0.0.1'
    if (($Lan -or $LanAddress) -and $Action -ne 'stop') {
        $address = Get-MeadowLanAddress
        $env:MEADOW_LAN = $address
    }
    $url = "http://${address}:$Port/"
    if (Test-Path $state) {
        $running=Get-Content $state -Raw | ConvertFrom-Json
        $managed = @(foreach ($entry in $running) {
            $p=Get-Process -Id $entry.id -ErrorAction SilentlyContinue
            if (!$p -or $p.StartTime.ToFileTimeUtc().ToString() -ne $entry.start) { continue }
            if ($p.ProcessName -in 'meadow-relay','meadow-bridge') { $p }
        })
        # Reuse only a complete launch in the same mode.
        if ($Action -eq 'start' -and $managed.Count -eq @($running).Count -and
            $managed.ProcessName -contains 'meadow-bridge' -and !($running | Where-Object { $_.url -ne $url })) {
            Write-Host $url
            if (!$NoBrowser) { Start-Process $url }
            return
        }
        foreach ($p in $managed) { $p.Kill(); $p.WaitForExit(3000) | Out-Null }
    }
    if ($Action -eq 'stop') { Write-Host 'Stopped.'; return }
    if (!(Test-Path 'release/web/index.html')) { & ./build-web.ps1 }
    New-Item -ItemType Directory -Force build-web | Out-Null
    go build -o build-web/meadow-bridge.exe ../cmd/bridge
    if ($LASTEXITCODE) { throw 'Go bridge build failed' }
    $env:PORT="$Port"
    if (!$env:UDP_HOST) { $env:UDP_HOST='127.0.0.1' }
    if (!$env:UDP_PORT) { $env:UDP_PORT='9000' }
    $services=@()
    try {
        if ($env:UDP_HOST -eq '127.0.0.1' -and !([Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties().GetActiveUdpListeners() | Where-Object Port -eq ([int]$env:UDP_PORT))) {
            go build -o build-web/meadow-relay.exe ../app/udp
            if ($LASTEXITCODE) { throw 'Go build failed' }
            $services+=Start-Process -WindowStyle Hidden -PassThru -FilePath build-web/meadow-relay.exe -ArgumentList '-addr',"127.0.0.1:$env:UDP_PORT",'-room-config','../config/room_durations.json' -RedirectStandardOutput build-web/go.log -RedirectStandardError build-web/go-error.log
        }
        $services+=Start-Process -WindowStyle Hidden -PassThru -FilePath build-web/meadow-bridge.exe -ArgumentList '-root','release/web' -RedirectStandardOutput build-web/web.log -RedirectStandardError build-web/web-error.log
        Start-Sleep -Milliseconds 700
        foreach ($p in $services) { if ($p.HasExited) { throw 'Server failed. See native/build-web/*error.log' } }
        # Check the shared URL directly, even on a machine with an HTTP proxy.
        $probe = New-Object Net.WebClient
        try {
            $probe.Proxy=$null
            if ($probe.DownloadString($url) -notmatch 'CloudMeadow.js') { throw 'Unexpected web server' }
        } finally { $probe.Dispose() }
        $services | ForEach-Object { @{id=$_.Id; start=$_.StartTime.ToFileTimeUtc().ToString(); url=$url} } | ConvertTo-Json | Set-Content -Encoding UTF8 $state
    } catch {
        foreach ($p in $services) { if (!$p.HasExited) { $p.Kill() } }
        throw
    }
    Write-Host $url
    if (!$NoBrowser) { Start-Process $url }
} finally {
    Pop-Location
}
