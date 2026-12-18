#!/system/bin/sh
# ==============================================================================
# usque-ksu · 日志库
#
# 单一真值：所有脚本输出都走 log_i / log_w / log_e，同时进终端与 module.log。
# 这样朋友手动跑 开启.sh 时既有回显，事后也能从 module.log 复查每一步。
#
# 轮转：module.log 超过 256KB 时把旧文件挪成 module.log.1（只留一份）。
# 不轮转的话，长时间运行会把模块目录撑爆，且 grep 定位变慢。
# ==============================================================================

LOG_MAX_BYTES=262144

log_init() {
    LOG_FILE="${MODDIR:-.}/module.log"
    if [ -f "$LOG_FILE" ]; then
        _sz=$(wc -c < "$LOG_FILE" 2>/dev/null || echo 0)
        case "$_sz" in
            ''|*[!0-9]*) ;;
            *) [ "$_sz" -gt "$LOG_MAX_BYTES" ] && mv -f "$LOG_FILE" "$LOG_FILE.1" ;;
        esac
    fi
    log_i "===== $1 ====="
}

log_ts() { date '+%Y-%m-%d %H:%M:%S'; }

log_i() {
    _line="$(log_ts) [INFO] $*"
    printf '%s\n' "$_line" >> "$LOG_FILE"
    printf '%s\n' "$*"
}

log_w() {
    _line="$(log_ts) [WARN] $*"
    printf '%s\n' "$_line" >> "$LOG_FILE"
    printf '%s\n' "  [!] $*"
}

log_e() {
    _line="$(log_ts) [ERROR] $*"
    printf '%s\n' "$_line" >> "$LOG_FILE"
    printf '%s\n' "  [✖] $*"
}

# 跑一条命令并把输出记进日志（终端只显示摘要行）。
log_cmd() {
    _out=$("$@" 2>&1)
    _rc=$?
    log_i "\$ $* (rc=$_rc)"
    [ -n "$_out" ] && printf '%s\n' "$_out" | while IFS= read -r _l; do
        log_i "    $_l"
    done
    return $_rc
}

# 抓一次系统路由状态进日志。定位"规则没装上 / 装错表 / 残留"全靠它。
log_state() {
    log_i "--- 路由状态 $(log_ts) ---"
    log_cmd ip rule show
    log_cmd ip -6 rule show
    log_cmd ip route show table "${ROUTE_TABLE:-12345}"
    log_cmd ip -6 route show table "${ROUTE_TABLE:-12345}"
}
