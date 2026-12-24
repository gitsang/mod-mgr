@echo off
rem 一键构建（Windows）
cd /d "%~dp0"

echo == 1/3 构建前端 (Svelte/Vite) ==
pushd frontend
if not exist node_modules call npm install --no-audit --no-fund
call npm run build
popd

echo == 2/3 构建后端 (Go, 前端已 embed) ==
pushd backend
go build -o w3modmgr.exe .
popd

echo == 3/3 准备 Tauri sidecar ==
if not exist src-tauri\binaries mkdir src-tauri\binaries
copy /y backend\w3modmgr.exe "src-tauri\binaries\w3modmgr-x86_64-pc-windows-msvc.exe" >nul

echo.
echo 完成：backend\w3modmgr.exe
echo 运行：backend\w3modmgr.exe    ^(默认 http://127.0.0.1:8787/^)
