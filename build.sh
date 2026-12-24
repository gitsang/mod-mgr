#!/usr/bin/env bash
# 一键构建：前端 → 后端 → Tauri sidecar → （可选）Tauri 桌面外壳
set -e
cd "$(dirname "$0")"

echo "== 1/4 构建前端 (Svelte/Vite) =="
cd frontend
if [ ! -d node_modules ]; then
  npm install --no-audit --no-fund
fi
npm run build
cd ..

echo "== 2/4 构建后端 (Go, 前端已 embed) =="
cd backend
go build -o w3modmgr.exe .
cd ..

echo "== 3/4 准备 Tauri sidecar（无控制台窗口版）=="
mkdir -p src-tauri/binaries
cd backend
go build -ldflags="-s -w -H=windowsgui" \
  -o ../src-tauri/binaries/w3modmgr-server-x86_64-pc-windows-msvc.exe .
cd ..

echo "== 4/4 构建 Tauri 桌面外壳（需要 Rust + MSVC）=="
if command -v cargo >/dev/null 2>&1; then
  (cd src-tauri && cargo build --release --features custom-protocol)
  echo "桌面版：src-tauri/target/release/w3modmgr.exe"
else
  echo "未找到 cargo，跳过桌面外壳（仅生成 Web 版）"
fi

echo
echo "完成："
echo "  Web 版：backend/w3modmgr.exe                （默认 http://127.0.0.1:8787/）"
echo "  桌面版：src-tauri/target/release/w3modmgr.exe"
