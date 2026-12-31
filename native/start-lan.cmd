@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0web.ps1" start -Lan
if errorlevel 1 pause
