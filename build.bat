@echo off
rem 一键构建（Windows）
cd /d "%~dp0"

echo == 1/4 构建前端 (Svelte/Vite) ==
pushd frontend
if not exist node_modules call npm install --no-audit --no-fund
call npm run build
popd

echo == 2/4 构建后端 (Go, 前端已 embed) ==
pushd backend
go build -o w3modmgr.exe .
popd

echo == 3/4 准备 Tauri sidecar ^(无控制台窗口版^) ==
if not exist src-tauri\binaries mkdir src-tauri\binaries
pushd backend
go build -ldflags="-s -w -H=windowsgui" -o ..\src-tauri\binaries\w3modmgr-server-x86_64-pc-windows-msvc.exe .
popd

echo == 4/4 构建 Tauri 桌面外壳 ^(需要 Rust + MSVC^) ==
where cargo >nul 2>nul
if %errorlevel%==0 (
  pushd src-tauri
  cargo build --release --features custom-protocol
  popd
) else (
  echo 未找到 cargo，跳过桌面外壳 ^(仅生成 Web 版^)
)

echo.
echo 完成：
echo   Web 版：backend\w3modmgr.exe                ^(默认 http://127.0.0.1:8787/^)
echo   桌面版：src-tauri\target\release\w3modmgr.exe
