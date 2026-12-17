@echo off
chcp 65001 >nul
echo Memasang DevStack ke C:\DevStack ...
"%~dp0devstack.exe" install
echo.
echo Selesai. Buka terminal BARU lalu jalankan:
echo   devstack setup
echo   devstack start
pause
