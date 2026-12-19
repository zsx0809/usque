#!/system/bin/sh
# ==============================================================================
# usque-ksu · 日志库
#
# log_i / log_w / log_e  → 终端 + module.log
# log_file_only          → 只写 module.log（详细输出用，不刷终端）
# log_cmd                → 终端只有一行摘要，命令输出只进日志
#
# 轮转：module.log 超过 256KB 时把旧文件挪成 module.log.1（只留一份）。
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

# 只写日志文件，不打印终端（详细诊断用）
log_f() {
    printf '%s [DETAIL] %s\n' "$(log_ts)" "$*" >> "$LOG_FILE"
}

log_i() {
    printf '%s [INFO] %s\n' "$(log_ts)" "$*" >> "$LOG_FILE"
    printf '%s\n' "$*"
}

log_w() {
    printf '%s [WARN] %s\n' "$(log_ts)" "$*" >> "$LOG_FILE"
    printf '  [!] %s\n' "$*"
}

log_e() {
    printf '%s [ERROR] %s\n' "$(log_ts)" "$*" >> "$LOG_FILE"
    printf '  [✖] %s\n' "$*"
}

# 跑一条命令：终端只打一行摘要，完整输出只进日志文件。
log_cmd() {
    _out=$("$@" 2>&1)
    _rc=$?
    log_f "\$ $* (rc=$_rc)"
    [ -n "$_out" ] && printf '%s\n' "$_out" | while IFS= read -r _l; do
        log_f "    $_l"
    done
    return $_rc
}

# 抓一次系统路由状态进日志（只写文件，终端不刷屏）。
log_state() {
    log_f "--- 路由状态 $(log_ts) ---"
    log_cmd ip rule show
    log_cmd ip -6 rule show
    log_cmd ip route show table "${ROUTE_TABLE:-12345}"
    log_cmd ip -6 route show table "${ROUTE_TABLE:-12345}"
}
