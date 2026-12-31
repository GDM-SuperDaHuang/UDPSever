@echo off
setlocal
echo Rebuilding the C++ web game and exporting settings and assets...
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0build-web.ps1" -Rebuild
if errorlevel 1 (
    echo Rebuild failed. Check the errors above.
    pause
    exit /b 1
)
echo Rebuild complete. Run start-lan.cmd or press Ctrl+F5 in your browser.
pause
exit /b 0
