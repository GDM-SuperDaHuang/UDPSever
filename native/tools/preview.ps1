$ErrorActionPreference = 'Stop'
$dir = New-Item -ItemType Directory -Force "$PSScriptRoot/../build/preview"
$env:MEADOW_PREVIEW = $dir.FullName.Replace('\','/')
try {
    $before = Get-Date
    $game = Start-Process -FilePath "$PSScriptRoot/../release/CloudMeadow/CloudMeadow.exe" -WindowStyle Hidden -PassThru
    if (!$game.WaitForExit(20000)) {
        $game.Kill()
        throw 'Render test timed out'
    }
    $shots = 'title','guide','select','preview','practice','ward','fury','slam','sound','suction','cleanse','odor',
             'dash','pounce','hiss','ladder','climb','quake','rage','chew','strike','boost','stealth','counter','gold',
             'walk-hiss','walk-dragon','walk-rage','walk-rage-late','walk-chew','walk-stealth','walk-pounce',
             'walk-cleanse','walk-ward','walk-expired','six-rigs'
    foreach ($name in $shots) {
        $file = "$name.png"
        $image = Get-Item "$dir/$file"
        if ($image.LastWriteTime -lt $before -or !$image.Length) { throw "Missing snapshot: $file" }
    }
    Write-Host "Render test passed: $dir"
} finally {
    Remove-Item Env:MEADOW_PREVIEW -ErrorAction SilentlyContinue
}
