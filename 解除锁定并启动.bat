@echo off
chcp 65001 >nul
cd /d "%~dp0"

echo 正在解除 suspension.exe 的「来自 Internet」标记...
powershell -NoProfile -ExecutionPolicy Bypass -Command "Unblock-File -LiteralPath '%~dp0suspension.exe'; $z = Get-Item -LiteralPath '%~dp0suspension.exe' -Stream Zone.Identifier -ErrorAction SilentlyContinue; if ($z) { Write-Host '仍然带标记 - 可能被安全软件锁定' } else { Write-Host '已解除锁定' }"

echo.
echo 正在启动悬浮清单...
start "" "%~dp0suspension.exe"
exit /b 0
