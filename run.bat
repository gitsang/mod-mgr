@echo off
rem 直接启动（后端已内嵌前端）
cd /d "%~dp0backend"
start "" w3modmgr.exe %*
