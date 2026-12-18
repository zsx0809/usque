#!/usr/bin/env bash
# ==============================================================================
# usque-ksu · 构建脚本
# 目标：android/arm64（Bionic，CGO_ENABLED=0 静态自包含）
#
# 本机没有 go1.27.5（go.mod 要求），所以优先走 GitHub Actions 取产物。
# ==============================================================================
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

OUT="${OUT:-$ROOT/dist/usque}"
mkdir -p "$(dirname "$OUT")"

echo "==> 交叉编译 android/arm64"
CGO_ENABLED=0 GOOS=android GOARCH=arm64 \
    GOTOOLCHAIN=local go build -trimpath -ldflags "-s -w" -o "$OUT" .
echo "==> 产物：$OUT"
file "$OUT" | sed 's/^/    /'
ls -l "$OUT"
