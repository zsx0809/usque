#!/system/bin/sh
# ==============================================================================
# usque-ksu · 开机自启（Magisk / KernelSU 通用）
# 铁律：默认不自启；只有 配置.ini 里 开机自启=1 且无 disable 标记才拉起
# ==============================================================================
MODDIR="${0%/*}"
[ "$MODDIR" = "$0" ] && MODDIR="."
MODDIR="$(cd "$MODDIR" && pwd)"
export PATH="/data/adb/ap/bin:/data/adb/ksu/bin:/data/adb/magisk:/data/data/com.termux/files/usr/bin:$PATH:/system/bin:/system/xbin"

sleep 6

if [ -f "$MODDIR/disable" ]; then
    echo "$(date '+%Y-%m-%d %H:%M:%S') [INFO] 模块已被 disable 标记禁用，跳过自启" >> "$MODDIR/module.log"
    exit 0
fi

AUTO_START="0"
if [ -f "$MODDIR/common.sh" ]; then
    . "$MODDIR/common.sh"
    AUTO_START="$(read_kv '开机自启|autostart')"
fi
[ -z "$AUTO_START" ] && AUTO_START="0"

if [ "$AUTO_START" != "1" ]; then
    echo "$(date '+%Y-%m-%d %H:%M:%S') [INFO] 开机自启已禁用 (开机自启=${AUTO_START})" >> "$MODDIR/module.log"
    exit 0
fi

if [ -f "$MODDIR/开启.sh" ]; then
    sh "$MODDIR/开启.sh" >> "$MODDIR/module.log" 2>&1
fi
