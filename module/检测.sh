#!/system/bin/sh
# ==============================================================================
# usque-ksu · 状态与连通性自检
#
# 分三层，任一层失败都能定位到具体环节：
#   1. 本机层 —— 进程活着吗？TUN 起来了吗？策略路由装上了吗？
#   2. 通道层 —— MASQUE 隧道连上了吗？（看 client.log 的握手结果）
#   3. 出口层 —— HTTP / HTTPS / DNS / 出口 IP
#
# 【铁律】不用 ICMP 做判据：停机卡 ICMP 不免流且常被基站拦截（AMY knowledge/03）。
# ==============================================================================
MODDIR="${0%/*}"
[ "$MODDIR" = "$0" ] && MODDIR="."
MODDIR="$(cd "$MODDIR" && pwd)"
INI_FILE="$MODDIR/配置.ini"

if [ ! -f "$MODDIR/common.sh" ]; then
    echo "❌ 缺少 $MODDIR/common.sh"
    exit 1
fi
. "$MODDIR/common.sh"
if [ -f "$MODDIR/log.sh" ]; then
    . "$MODDIR/log.sh"
fi

export PATH="/data/adb/ap/bin:/data/adb/ksu/bin:/data/adb/magisk:/data/data/com.termux/files/usr/bin:$PATH:/system/bin:/system/xbin"

# 【不要用 echo -e】/system/bin/sh 是 mksh，它的 echo 不认 -e，会把 "-e " 和
# 转义序列原样打出来。颜色用 printf 的 %b 输出；不想要颜色时设 NO_COLOR=1。
if [ -n "${NO_COLOR:-}" ] || [ ! -t 1 ]; then
    GREEN=''; RED=''; YELLOW=''; CYAN=''; PLAIN=''
else
    GREEN='\033[32m'; RED='\033[31m'; YELLOW='\033[33m'; CYAN='\033[36m'; PLAIN='\033[0m'
fi
say() { printf '%b\n' "$*"; }

ROUTE_TABLE=$(read_kv '路由表|route_table'); [ -z "$ROUTE_TABLE" ] && ROUTE_TABLE=12345
MARK=$(read_kv 'mark|fwmark'); [ -z "$MARK" ] && MARK=0x1234
HTTP2=$(read_kv 'HTTP2|http2'); [ -z "$HTTP2" ] && HTTP2=1
IPV6=$(read_kv 'IPv6|ipv6|enable_ipv6'); [ -z "$IPV6" ] && IPV6=1
IFACE=$(read_kv '网卡名|interface_name')

say "${CYAN}==========================================${PLAIN}"
say "${CYAN}      usque-ksu 状态自检 (停机卡)          ${PLAIN}"
say "${CYAN}==========================================${PLAIN}"
say "路由表 : ${CYAN}$ROUTE_TABLE${PLAIN}    mark : ${CYAN}$MARK${PLAIN}    传输 : ${CYAN}$([ "$HTTP2" = "1" ] && echo h2 || echo h3)${PLAIN}"
echo "------------------------------------------"

FAIL=0
WARN=0

# ============================ 第 1 层：本机 ============================
say "${CYAN}[1/3] 本机层${PLAIN}"

PID="$(cat "$MODDIR/usque.pid" 2>/dev/null)"
if [ -n "$PID" ] && [ -d "/proc/$PID" ]; then
    say "  进程      : ${GREEN}● 运行中 (PID $PID)${PLAIN}"
    ALIVE=1
else
    PID2="$(pgrep -f "usque nativetun" | tail -1)"
    if [ -n "$PID2" ]; then
        say "  进程      : ${GREEN}● 运行中 (PID $PID2，pid 文件未更新)${PLAIN}"
        ALIVE=1
    else
        say "  进程      : ${RED}✖ 未运行${PLAIN}"
        ALIVE=0
        FAIL=1
    fi
fi

# TUN 是本架构唯一的入站手段 —— 没有它等于完全没有接管。
TUN_NAME=""
if [ "$ALIVE" = "1" ]; then
    # 【排除 tunl0】那是内核自带的 IPIP 隧道设备，不是我们的 TUN。
    TUN_NAME="$(ip -o link show 2>/dev/null | awk -F': ' '{print $2}' | grep -E '^(tun[0-9]|usque[0-9a-z]*)$' | head -1)"
    if [ -n "$TUN_NAME" ]; then
        say "  TUN 网卡  : ${GREEN}● $TUN_NAME 已建立${PLAIN}"
    else
        say "  TUN 网卡  : ${RED}✖ 未找到 tun 设备（进程活着但没有接管）${PLAIN}"
        FAIL=1
    fi
else
    say "  TUN 网卡  : ${YELLOW}○ 进程未运行，跳过${PLAIN}"
fi

# 策略路由三件套：mark 规则(8000) + 捕获规则(9000) + 表里的默认路由。
if [ "$ALIVE" = "1" ]; then
    if ip rule show 2>/dev/null | grep -qE "^8000:.*fwmark $MARK"; then
        say "  mark 规则 : ${GREEN}● 8000 已装（mark $MARK）${PLAIN}"
    else
        say "  mark 规则 : ${RED}✖ 8000 未装（自回环防线缺失）${PLAIN}"
        FAIL=1
    fi
    if ip rule show 2>/dev/null | grep -qE "^9000:.*lookup $ROUTE_TABLE"; then
        say "  捕获规则  : ${GREEN}● 9000 已装（lookup $ROUTE_TABLE）${PLAIN}"
    else
        say "  捕获规则  : ${RED}✖ 9000 未装（流量没进隧道）${PLAIN}"
        FAIL=1
    fi
    if ip route show table "$ROUTE_TABLE" 2>/dev/null | grep -q '^default'; then
        say "  TUN 默认路: ${GREEN}● 表 $ROUTE_TABLE 有默认路由${PLAIN}"
    else
        say "  TUN 默认路: ${RED}✖ 表 $ROUTE_TABLE 无默认路由${PLAIN}"
        FAIL=1
    fi
    if [ "$IPV6" = "1" ]; then
        if ip -6 rule show 2>/dev/null | grep -qE "^9000:.*lookup $ROUTE_TABLE"; then
            say "  IPv6 捕获 : ${GREEN}● 9000 已装${PLAIN}"
        else
            say "  IPv6 捕获 : ${YELLOW}○ 9000 未装（IPv6 不走隧道）${PLAIN}"
            WARN=$((WARN + 1))
        fi
    else
        say "  IPv6 捕获 : ${CYAN}○ 配置关闭（IPv6=0）${PLAIN}"
    fi
else
    say "  策略路由  : ${YELLOW}○ 进程未运行，跳过${PLAIN}"
fi

# ============================ 第 2 层：通道 ============================
echo "------------------------------------------"
say "${CYAN}[2/3] 通道层${PLAIN}"

if [ "$ALIVE" = "1" ]; then
    if [ -f "$MODDIR/client.log" ]; then
        if grep -q "Connected to MASQUE server" "$MODDIR/client.log" 2>/dev/null; then
            say "  MASQUE    : ${GREEN}● 已连上（client.log 有 Connected to MASQUE server）${PLAIN}"
        else
            say "  MASQUE    : ${RED}✖ 没有握手成功记录${PLAIN}"
            say "            ${YELLOW}看 client.log 尾部；常见原因：SNI 不对 / TLS 超 MTU / PIN 不匹配${PLAIN}"
            FAIL=1
        fi
        if grep -q "NOT post-quantum" "$MODDIR/client.log" 2>/dev/null; then
            say "  TLS 曲线  : ${GREEN}● P-256（已避开 MTU 1400 的 PQ 顶爆）${PLAIN}"
        else
            say "  TLS 曲线  : ${YELLOW}○ 未看到非 PQ 的握手记录${PLAIN}"
            WARN=$((WARN + 1))
        fi
    else
        say "  MASQUE    : ${YELLOW}○ 没有 client.log${PLAIN}"
        WARN=$((WARN + 1))
    fi
else
    say "  MASQUE    : ${YELLOW}○ 进程未运行，跳过${PLAIN}"
fi

# ============================ 第 3 层：出口与端到端连通性 ============================
echo "------------------------------------------"
say "${CYAN}[3/3] 出口与端到端连通性${PLAIN}"

if [ "$ALIVE" = "1" ]; then
    if ! command -v curl >/dev/null 2>&1; then
        say "  出口连通性: ${YELLOW}○ 系统缺少 curl，跳过端到端测试（代理链路已就位）${PLAIN}"
    else
        _http_code="$(curl -s -o /dev/null -w '%{http_code}' -m 8 http://www.baidu.com 2>/dev/null)"
        _http_final="$(curl -s -o /dev/null -w '%{http_code}' -L -m 8 http://www.baidu.com 2>/dev/null)"
        _https_code="$(curl -s -o /dev/null -w '%{http_code}' -m 8 https://www.baidu.com 2>/dev/null)"

        _http_ok=0; _https_ok=0; _http_redirect=0
        case "$_http_code" in
            200|204|206) _http_ok=1 ;;
            301|302|303|307|308)
                case "$_http_final" in
                    200|204|206) _http_ok=1 ;;
                    *) _http_redirect=1 ;;
                esac
                ;;
        esac
        case "$_https_code" in
            200|204|206|301|302|303|307|308) _https_ok=1 ;;
        esac

        # HTTP 通说明 IP 层隧道通；HTTPS 通才说明 DNS 也通（需要域名解析）
        if [ "$_http_ok" = "1" ] && [ "$_https_ok" = "1" ]; then
            say "  DNS 解析  : ${GREEN}● 正常（HTTPS 域名可访问）${PLAIN}"
        elif [ "$_http_ok" = "1" ] && [ "$_https_ok" = "0" ]; then
            say "  DNS 解析  : ${RED}✖ HTTPS 不通而 HTTP 通 —— 典型 DNS 问题${PLAIN}"
            say "            ${YELLOW}检查 --dns-rewrite 是否启用（开启.sh 自动带上）${PLAIN}"
            FAIL=1
        elif [ "$_http_ok" = "0" ] && [ "$_https_ok" = "0" ]; then
            say "  DNS 解析  : ${RED}✖ 失败（HTTP 与 HTTPS 均不可达）${PLAIN}"
            FAIL=1
        else
            say "  DNS 解析  : ${YELLOW}○ 仅 HTTPS 可用 / 仅 HTTP 可用，单协议异常${PLAIN}"
            WARN=$((WARN + 1))
        fi

        if [ "$_http_ok" = "1" ]; then
            if [ "$_http_code" = "200" ]; then
                say "  HTTP 连通 : ${GREEN}● 通 (HTTP 200)${PLAIN}"
            else
                say "  HTTP 连通 : ${GREEN}● 通 (HTTP $_http_code)${PLAIN}"
            fi
        elif [ "$_http_redirect" = "1" ]; then
            say "  HTTP 连通 : ${YELLOW}○ HTTP $_http_code 重定向 (最终 ${_http_final:-000})${PLAIN}"
            WARN=$((WARN + 1))
        else
            say "  HTTP 连通 : ${RED}✖ 失败 (状态码 ${_http_code:-000})${PLAIN}"
            FAIL=1
        fi

        if [ "$_https_ok" = "1" ]; then
            say "  HTTPS 连通: ${GREEN}● 通 (HTTP $_https_code)${PLAIN}"
        else
            say "  HTTPS 连通: ${RED}✖ 失败 (状态码 ${_https_code:-000})${PLAIN}"
            FAIL=1
        fi

        # 出口 IP（免费接口，几秒超时）
        _egress="$(curl -s -m 6 https://api.ipify.org 2>/dev/null | tr -d '\r\n')"
        if [ -n "$_egress" ]; then
            say "  代理出口IP: ${GREEN}● $_egress${PLAIN}"
        else
            say "  代理出口IP: ${YELLOW}○ 未取到${PLAIN}"
        fi
    fi
else
    say "  出口连通性: ${YELLOW}○ 进程未运行，跳过${PLAIN}"
fi

# ============================ 汇总 ============================
echo "------------------------------------------"
if [ "$FAIL" = "0" ] && [ "$WARN" = "0" ]; then
    say "整体判定 : ${GREEN}PASS${PLAIN}（全部通过）"
elif [ "$FAIL" = "0" ]; then
    say "整体判定 : ${YELLOW}PASS（含 $WARN 项警告）${PLAIN}"
else
    say "整体判定 : ${RED}FAIL${PLAIN}（请查看 $MODDIR/client.log）"
fi
exit "$FAIL"
