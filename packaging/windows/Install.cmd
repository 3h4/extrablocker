@echo off
rem Extra Blocker: install. Windows asks for an administrator, then the plan is shown
rem and nothing changes until you answer yes.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" -Pause
if errorlevel 1 pause
