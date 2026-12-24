#!/usr/bin/env bash
# 一键构建：前端 → 后端 → （可选）Tauri sidecar
set -e
cd "$(dirname "$0")"

echo "== 1/3 构建前端 (Svelte/Vite) =="
cd frontend
if [ ! -d node_modules ]; then
  npm install --no-audit --no-fund
fi
npm run build
cd ..

echo "== 2/3 构建后端 (Go, 前端已 embed) =="
cd backend
go build -o w3modmgr.exe .
cd ..

echo "== 3/3 准备 Tauri sidecar =="
mkdir -p src-tauri/binaries
cp backend/w3modmgr.exe "src-tauri/binaries/w3modmgr-x86_64-pc-windows-msvc.exe" 2>/dev/null || true

echo
echo "完成：backend/w3modmgr.exe"
echo "运行：backend/w3modmgr.exe   （默认 http://127.0.0.1:8787/）"
