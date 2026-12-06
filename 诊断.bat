@echo off
setlocal
cd /d "%~dp0"
title Suspension Diagnostics

echo ================================================
echo  Suspension - Startup Diagnostics
echo ================================================
echo  Dir: %~dp0
echo.

echo [1/4] Killing old processes...
taskkill /f /im suspension.exe >nul 2>&1
ping -n 2 127.0.0.1 >nul
echo       done
echo.

echo [2/4] Cleaning old log...
if exist "suspension.log" del /f /q "suspension.log" >nul 2>&1
echo       done
echo.

echo [3/4] Starting suspension.exe ...
start "" "%~dp0suspension.exe"
ping -n 7 127.0.0.1 >nul
echo       done
echo.

echo [4/4] Results:
echo.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0diag.ps1"

echo.
pause
