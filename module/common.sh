#!/system/bin/sh
# ==============================================================================
# usque-ksu · 配置读取（唯一真值源）
#
# 从 配置.ini 读键值。键名支持 `|` 分隔的别名，先匹配到的生效。
# 与 AMY-V3 的 common.sh 同源，便于两个模块用同一份配置格式。
# ==============================================================================

read_kv() {
    _ini="${INI_FILE:-${MODDIR:-.}/配置.ini}"
    [ -f "$_ini" ] || _ini="/data/adb/modules/usque/配置.ini"
    [ -f "$_ini" ] || return 0
    awk -v pat="^[[:space:]]*($1)[[:space:]]*=" '
        $0 ~ pat {
            sub(pat, "")
            sub(/[#;].*$/, "")
            gsub(/^[[:space:]]+|[[:space:]]+$/, "")
            gsub(/^["'\''"]|["'\''"]$/, "")
            print
            exit
        }
    ' "$_ini" 2>/dev/null
}

# 检查某个键是否存在（只看键名，不看值）
has_kv() {
    _ini="${INI_FILE:-${MODDIR:-.}/配置.ini}"
    [ -f "$_ini" ] || return 1
    grep -qE "^[[:space:]]*($1)[[:space:]]*=" "$_ini" 2>/dev/null
}
