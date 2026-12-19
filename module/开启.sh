#!/system/bin/sh
# ==============================================================================
# usque-ksu · 启动（停机卡 · nativetun + 策略路由）
#
# 与 AMY-V3 的差别：本模块不做 eBPF 入站劫持，全部流量由 nativetun 的虚拟网卡
# 承接；usque 自己的隧道连接靠 SO_MARK 走物理网卡，不写回环规则、不动 iptables。
#
# 自回环防线只有一个判据：`--mark` 打上的那个 fwmark 值 + 现查的物理路由表。
# 进程异常退出时（kill -9）规则会残留 —— 关闭.sh 负责清掉。
# ==============================================================================
MODDIR="${0%/*}"
[ "$MODDIR" = "$0" ] && MODDIR="."
MODDIR="$(cd "$MODDIR" && pwd)"
export PATH="/data/adb/ap/bin:/data/adb/ksu/bin:/data/adb/magisk:/data/data/com.termux/files/usr/bin:$PATH:/system/bin:/system/xbin"

INI_FILE="$MODDIR/配置.ini"
if [ ! -f "$MODDIR/common.sh" ]; then
    echo "❌ 缺少 $MODDIR/common.sh"
    exit 1
fi
. "$MODDIR/common.sh"
if [ ! -f "$MODDIR/log.sh" ]; then
    echo "❌ 缺少 $MODDIR/log.sh"
    exit 1
fi
. "$MODDIR/log.sh"
log_init "开启.sh 启动"

# ---- 0. 前置检查（全部在任何修改之前完成）----
if [ ! -f "$INI_FILE" ]; then
    echo "❌ 缺少配置文件：$INI_FILE"
    exit 1
fi
if [ ! -x "$MODDIR/usque" ]; then
    echo "❌ 缺少核心可执行文件：$MODDIR/usque"
    exit 1
fi

SNI=$(read_kv 'SNI|sni|sni_address'); [ -z "$SNI" ] && SNI="mclient.alipay.com"
CONFIG_JSON=$(read_kv '配置|config'); [ -z "$CONFIG_JSON" ] && CONFIG_JSON="$MODDIR/config.json"
ROUTE_TABLE=$(read_kv '路由表|route_table'); [ -z "$ROUTE_TABLE" ] && ROUTE_TABLE=12345
MARK=$(read_kv 'mark|fwmark'); [ -z "$MARK" ] && MARK=0x1234
MTU=$(read_kv 'MTU|mtu'); [ -z "$MTU" ] && MTU=1280
IFACE=$(read_kv '网卡名|interface_name'); [ -z "$IFACE" ] && IFACE=""
AUTO_START=$(read_kv '开机自启|autostart'); [ -z "$AUTO_START" ] && AUTO_START="0"
HTTP2=$(read_kv 'HTTP2|http2'); [ -z "$HTTP2" ] && HTTP2=1
CONNECT_PORT=$(read_kv '连接端口|connect_port'); [ -z "$CONNECT_PORT" ] && CONNECT_PORT=443
IPV6=$(read_kv 'IPv6|ipv6|enable_ipv6'); [ -z "$IPV6" ] && IPV6=1
SOCK_BUF=$(read_kv '缓冲|sock_buf|sockbuf'); [ -z "$SOCK_BUF" ] && SOCK_BUF=4194304
OUTER_V6=$(read_kv '外层IPv6|outer_ipv6'); [ -z "$OUTER_V6" ] && OUTER_V6=1

log_i "=========================================="
log_i "   usque-ksu 启动 (停机卡 · WARP MASQUE)"
log_i "=========================================="
log_i "  配置       : $CONFIG_JSON"
log_i "  SNI        : $SNI"
log_i "  路由表     : $ROUTE_TABLE (mark $MARK)"
log_i "  隧道 IPv6  : $([ "$IPV6" = "1" ] && echo "启用（同时装 v6 捕获规则）" || echo "关闭（只装 v4 规则）")"
log_i "  MTU        : $MTU"
log_i "  传输       : $([ "$HTTP2" = "1" ] && echo 'HTTP/2 over TCP+TLS' || echo 'HTTP/3 over QUIC')"
log_i "  连接端口   : $CONNECT_PORT"
log_i "  socket 缓冲: $SOCK_BUF"
log_i "  外层地址族 : $([ "$OUTER_V6" = "1" ] && echo 'IPv6 优先（失败自动回退 IPv4）' || echo 'IPv4')"

log_i "  开机自启   : $AUTO_START"

# ---- 1. 清理残留（确保不在脏状态上启动）----
if ! sh "$MODDIR/关闭.sh" >/dev/null 2>&1; then
    log_e "残留清理失败，拒绝在脏状态上启动"
    exit 1
fi
log_i "残留清理完成"

# ---- 2. 拉起核心进程 ----
CLIENT_LOG="$MODDIR/client.log"
: > "$CLIENT_LOG"
{
    echo "===== usque-ksu 启动 $(date '+%Y-%m-%d %H:%M:%S') ====="
    echo "SNI=$SNI ROUTE_TABLE=$ROUTE_TABLE MARK=$MARK MTU=$MTU HTTP2=$HTTP2"
} >> "$CLIENT_LOG"

ARGS="nativetun -c '$CONFIG_JSON' --sni-address '$SNI' --route-table '$ROUTE_TABLE' --mark '$MARK' --mtu '$MTU' --connect-port '$CONNECT_PORT' --dns-rewrite"
[ "$HTTP2" = "1" ] && ARGS="$ARGS --http2"
[ -n "$IFACE" ] && ARGS="$ARGS --interface-name '$IFACE'"
[ "$IPV6" != "1" ] && ARGS="$ARGS --no-tunnel-ipv6"
[ "$SOCK_BUF" != "0" ] && ARGS="$ARGS --sock-buf '$SOCK_BUF'"
# 外层 IPv6 优先：v6 端点作主，v4 端点自动兜底（见 nativetun.go 的 fallback）
[ "$OUTER_V6" = "1" ] && ARGS="$ARGS --ipv6"
# 停机卡必然要 --no-pq：ClientHello 带 PQ 混合 key share 会顶到 1496B > MTU 1400
ARGS="$ARGS --no-pq"

if command -v setsid >/dev/null 2>&1; then
    su 0:0 -c "setsid '$MODDIR/usque' $ARGS </dev/null >> '$CLIENT_LOG' 2>&1 &"
else
    su 0:0 -c "nohup '$MODDIR/usque' $ARGS </dev/null >> '$CLIENT_LOG' 2>&1 &"
fi
sleep 1.5
PID=$(pgrep -f "$MODDIR/usque nativetun" | tail -1)
[ -z "$PID" ] && PID=$(pgrep -f "usque nativetun" | tail -1)
if [ -n "$PID" ]; then
    echo "$PID" > "$MODDIR/usque.pid"
fi
sleep 1.0

if [ -z "$PID" ] || ! kill -0 "$PID" 2>/dev/null; then
    log_e "核心进程启动失败，最新日志："
    tail -30 "$CLIENT_LOG" | while IFS= read -r _l; do log_f "    $_l"; done
    echo "  完整日志：$CLIENT_LOG"
    exit 1
fi
log_i "核心进程已就绪 (PID: $PID)"

# ---- 3. 确认 TUN 真起来了（这是唯一的入站手段）----
if ! ip link show "$([ -n "$IFACE" ] && echo "$IFACE" || echo usque)" >/dev/null 2>&1; then
    # 接口名由内核分配，按进程的 tun 名字再查一次
    TUN_NAME=$(ip -o link show 2>/dev/null | awk '{print $2}' | tr -d ':' | grep -E '^usque|^tun' | head -1)
    if [ -z "$TUN_NAME" ]; then
        log_e "没有看到 TUN 接口 —— 进程在跑但没有接管"
        tail -20 "$CLIENT_LOG" | while IFS= read -r _l; do log_f "    $_l"; done
        echo "  完整日志：$CLIENT_LOG"
        exit 1
    fi
fi
log_i "TUN 已建立"

# ---- 4. 抓一次路由状态进日志 ----
log_state

log_i "启动完成（WARP MASQUE over $([ "$HTTP2" = "1" ] && echo h2 || echo h3)）"
log_i "撤销关闭：sh $MODDIR/关闭.sh"
log_i "完整日志：$MODDIR/module.log / $MODDIR/client.log"
