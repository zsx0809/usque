#!/system/bin/sh
# ==============================================================================
# usque-ksu · 关闭并还原
#
# 清理三件事：
#   1. 停进程（usque nativetun）
#   2. 撤掉残留的 ip rule（进程被 kill -9 时无法自己清理）
#   3. 撤掉 TUN 的默认路由
#
# 【为什么第 2 步必须有】进程正常退出会自己移除规则，但 kill -9 不行。
# 规则留着 = 所有流量继续被指向一个不存在的 dev → 全机断网。
# ==============================================================================
MODDIR="${0%/*}"
[ "$MODDIR" = "$0" ] && MODDIR="."
MODDIR="$(cd "$MODDIR" && pwd)"
export PATH="/data/adb/ap/bin:/data/adb/ksu/bin:/data/adb/magisk:/data/data/com.termux/files/usr/bin:$PATH:/system/bin:/system/xbin"

INI_FILE="$MODDIR/配置.ini"
if [ -f "$MODDIR/common.sh" ]; then
    . "$MODDIR/common.sh"
fi
if [ -f "$MODDIR/log.sh" ]; then
    . "$MODDIR/log.sh"
    log_init "关闭.sh"
else
    log_i() { printf '%s\n' "$*"; }
fi
ROUTE_TABLE=$(read_kv '路由表|route_table'); [ -z "$ROUTE_TABLE" ] && ROUTE_TABLE=12345
MARK=$(read_kv 'mark|fwmark'); [ -z "$MARK" ] && MARK=0x1234
IFACE=$(read_kv '网卡名|interface_name')

log_i "=========================================="
log_i "   停止 usque-ksu 并还原网络"
log_i "=========================================="

# ---- 1. 停进程 ----
if [ -f "$MODDIR/usque.pid" ]; then
    PID="$(cat "$MODDIR/usque.pid" 2>/dev/null)"
    if [ -n "$PID" ] && [ -d "/proc/$PID" ]; then
        CMD="$(tr '\0' ' ' < "/proc/$PID/cmdline" 2>/dev/null)"
        case "$CMD" in
            *usque*nativetun*) kill "$PID" 2>/dev/null ;;
        esac
    fi
    rm -f "$MODDIR/usque.pid"
fi
pkill -f "$MODDIR/usque nativetun" 2>/dev/null || true
pkill -f "usque nativetun" 2>/dev/null || true

i=0
while [ "$i" -lt 3 ] && pgrep -f "usque nativetun" >/dev/null 2>&1; do
    sleep 1
    i=$((i + 1))
done
if pgrep -f "usque nativetun" >/dev/null 2>&1; then
    log_w "未响应 TERM，强制终止 (SIGKILL)"
    pkill -9 -f "$MODDIR/usque nativetun" 2>/dev/null || true
    pkill -9 -f "usque nativetun" 2>/dev/null || true
    sleep 1
fi

# ---- 2. 清残留路由规则 ----
# 只删我们自己建的：mark 规则（优先级 8000）与捕获规则（9000）。
# 按 preference 匹配，不按 table —— mark 规则的 table 是现查的物理表号
# （netd 重启会换），写死表号就删不掉，残留下来等于全机断网。
if command -v ip >/dev/null 2>&1; then
    ip rule del preference 8000 2>/dev/null || true
    ip -6 rule del preference 8000 2>/dev/null || true
    ip rule del preference 9000 2>/dev/null || true
    ip -6 rule del preference 9000 2>/dev/null || true
    # 表里的默认路由
    ip route flush table "$ROUTE_TABLE" 2>/dev/null || true
    ip -6 route flush table "$ROUTE_TABLE" 2>/dev/null || true
fi

if pgrep -f "usque nativetun" >/dev/null 2>&1; then
    log_e "关闭未完成（进程仍在）"
    exit 1
fi

log_i "已停止 usque-ksu 并还原（无进程、无残留规则）。"
