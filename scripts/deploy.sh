#!/usr/bin/env bash
# ==============================================================================
# usque-ksu · 部署脚本（单向推送，源码只有一份）
#
# 红线：不自动执行 开启.sh（那会全局抢网）；本脚本只拷文件，不碰网络。
# ==============================================================================
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MODDIR="${MODDIR:-/data/adb/modules/usque-ksu}"
BIN_DST="$MODDIR/usque"
BIN_SRC="${BIN_SRC:-$ROOT/dist/usque}"

[ -f "$BIN_SRC" ] || {
    echo "❌ 未找到产物（$BIN_SRC）" >&2
    echo "   先跑：sh scripts/build.sh，或用 CONFIG_JSON 从 CI 取" >&2
    exit 1
}
[ -d "$MODDIR" ] || { echo "❌ 模块目录不存在：$MODDIR" >&2; exit 1; }

# 产物必须是 aarch64 Android 可执行（ELF 64-bit LSB, aarch64）
ELF_INFO="$(file -b "$BIN_SRC" 2>/dev/null || true)"
case "$ELF_INFO" in
    *aarch64*|*ARM\ aarch64*) ;;
    *) echo "❌ 产物架构不对（$ELF_INFO），需要 aarch64" >&2; exit 1 ;;
esac

echo "==> 推送模块脚本（配置除外，配置是用户资产，绝不覆盖）"
for f in module.prop service.sh 开启.sh 关闭.sh 检测.sh; do
    [ -f "$ROOT/module/$f" ] && install -m 755 "$ROOT/module/$f" "$MODDIR/$f"
done
for f in common.sh log.sh; do
    [ -f "$ROOT/module/$f" ] && install -m 644 "$ROOT/module/$f" "$MODDIR/$f"
done

echo "==> 首次部署时若缺少 配置.ini，则从模板生成"
if [ ! -f "$MODDIR/配置.ini" ]; then
    install -m 644 "$ROOT/module/配置.ini.example" "$MODDIR/配置.ini"
    echo "    已从模板生成 $MODDIR/配置.ini（请朋友确认内容）"
fi

echo "==> 推送二进制"
install -m 755 "$BIN_SRC" "$BIN_DST"

# WARP 私钥在 config.json 里 —— 不要覆盖、不要打印
if [ ! -f "$MODDIR/config.json" ]; then
    echo "    [!] 还没有 $MODDIR/config.json"
    echo "        需要先用 usque register 注册一次（或从已注册的 config.json 复制）"
fi

echo "==> 自检"
file "$BIN_DST" | sed 's/^/    /'
echo "✅ 部署完成（未启动；请手动 sh $MODDIR/开启.sh）"
