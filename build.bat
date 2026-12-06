@echo off
chcp 65001 >nul
setlocal

rem ============================================================
rem  悬浮清单 · 一键构建
rem  需要 Go 1.21+，无需 CGO、无需任何第三方依赖。
rem ============================================================

cd /d "%~dp0"

rem 把 Go 的构建缓存指到当前目录，避免在受限环境下写 %LOCALAPPDATA% 失败。
set GOCACHE=%~dp0.gocache
set GOTMPDIR=%~dp0.gotmp
if not exist "%GOCACHE%" mkdir "%GOCACHE%"
if not exist "%GOTMPDIR%" mkdir "%GOTMPDIR%"
set CGO_ENABLED=0

rem -H windowsgui 让 PE 子系统为 GUI：双击运行时不弹出黑色控制台窗口。
echo [1/2] 编译 suspension.exe ...
go build -trimpath -ldflags "-s -w -H windowsgui" -o suspension.exe .
if errorlevel 1 (
    echo.
    echo 编译失败，请检查上面的错误信息。
    pause
    exit /b 1
)

echo [2/2] 完成。
echo.
echo 生成: %~dp0suspension.exe
echo 配置: %~dp0suspension.json  ^(首次运行后自动生成^)
echo.
pause
