@echo off
chcp 65001 >nul
cd /d "%~dp0"

python --version >nul 2>nul
if %errorlevel%==0 (
    python server.py
    goto :end
)

where uv >nul 2>nul
if %errorlevel%==0 (
    uv run --no-project python server.py
    goto :end
)

where py >nul 2>nul
if %errorlevel%==0 (
    py -3 server.py
    goto :end
)

echo 未检测到 Python 或 uv，正在直接用浏览器打开离线网页版...
start "" "%~dp0index.html"

:end
pause
