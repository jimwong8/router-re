#!/usr/bin/env bash
# w14-ac-agent — AP 侧参考代理：从 mgmtd AC 拉 hostapd 片段 + 心跳上报。
#
# 用法：
#   AC_MAC=aa:bb:cc:dd:ee:01 AC_TOKEN=<设备token> \
#     [AC_BASE=http://127.0.0.1:9090] [AC_OUT=/tmp/hostapd-ac.conf] \
#     scripts/ac-agent.sh
#
# 环境变量：
#   AC_BASE  AC 服务基址（默认 http://127.0.0.1:9090）
#   AC_MAC   本 AP 的 MAC（必填，6 组十六进制）
#   AC_TOKEN X-AC-Token 请求头值（必填，管理员用 POST /api/v1/ac/token 设置）
#   AC_OUT   hostapd 片段落盘路径（默认 /tmp/hostapd-ac.conf）
#
# 四步：拉配置 → 写文件并报行数 → 心跳（本机 IP 取 hostname -I 第一个）→ 再拉配置比对。
# 失败一律非 0 退出，且不会把半截配置写进 AC_OUT（先写临时文件再原子 mv）。
set -euo pipefail

AC_BASE="${AC_BASE:-http://127.0.0.1:9090}"
AC_OUT="${AC_OUT:-/tmp/hostapd-ac.conf}"

die() { printf 'ac-agent: ERROR: %s\n' "$*" >&2; exit 1; }

: "${AC_MAC:=}"          # 必填，空则下面检查
: "${AC_TOKEN:=}"        # 必填
[ -n "$AC_MAC" ]   || die "AC_MAC 未设置"
[ -n "$AC_TOKEN" ] || die "AC_TOKEN 未设置"
command -v jq >/dev/null 2>&1 || die "缺少 jq，请先安装 jq（apt install jq）后再运行"
command -v curl >/dev/null 2>&1 || die "缺少 curl"

OUT_DIR="$(dirname -- "$AC_OUT")"
[ -d "$OUT_DIR" ] || die "输出目录不存在：$OUT_DIR"

BODY1="$(mktemp "${AC_OUT}.pull1.XXXXXX")"
BODY2="$(mktemp "${AC_OUT}.pull2.XXXXXX")"
NEWOUT="$(mktemp "${AC_OUT}.new.XXXXXX")"
HB="$(mktemp "${AC_OUT}.hb.XXXXXX")"
cleanup() { rm -f -- "$BODY1" "$BODY2" "$NEWOUT" "$HB"; }
trap cleanup EXIT

# 拉配置到 $1，回显 HTTP code 到 stdout（不把 curl 失败当成功）。
# 只发 X-AC-Token，不拼管理员 Bearer —— 设备侧独立鉴权。
pull_config() {
  local dest="$1" code
  code="$(curl -sS -o "$dest" -w '%{http_code}' \
        -H "X-AC-Token: $AC_TOKEN" \
        "$AC_BASE/api/v1/ac/config/$AC_MAC")" \
    || return 90
  printf '%s' "$code"
}

# ---- 步骤 1：拉配置（失败明确报错、非 0、不留残文件） ----
if ! code1="$(pull_config "$BODY1")"; then
  die "步骤1 拉取配置失败：网络/curl 错误（AC_BASE=$AC_BASE）"
fi
if [ "$code1" != "200" ]; then
  printf 'ac-agent: ERROR: 步骤1 拉取配置 HTTP %s，响应：%s\n' \
    "$code1" "$(tr -d '\n' < "$BODY1" | cut -c1-300)" >&2
  exit 91
fi
jq -e 'type == "object" and (.hostapd | type == "string")' "$BODY1" >/dev/null 2>&1 \
  || die "步骤1 响应缺少字符串字段 hostapd"
printf '步骤1: 配置拉取成功 (HTTP 200, mac=%s)\n' "$AC_MAC"

# ---- 步骤 2：写 hostapd 片段到 AC_OUT 并显示行数（原子替换） ----
jq -r '.hostapd' "$BODY1" > "$NEWOUT"
[ -s "$NEWOUT" ] || die "步骤2 hostapd 片段为空，拒绝写入"
nlines="$(wc -l < "$NEWOUT" | tr -d '[:space:]')"
mv -f -- "$NEWOUT" "$AC_OUT"
printf '步骤2: 已写入 %s（%s 行）\n' "$AC_OUT" "$nlines"

# ---- 步骤 3：心跳上报（本机 IP 取 hostname -I 第一个） ----
local_ip="$(hostname -I 2>/dev/null | awk '{print $1}')"
[ -n "$local_ip" ] || die "步骤3 无法从 hostname -I 取得本机 IP"
hb_body="$(printf '{"mac":"%s","ip":"%s"}' "$AC_MAC" "$local_ip")"
if ! hb_code="$(curl -sS -o "$HB" -w '%{http_code}' -X POST \
        -H "X-AC-Token: $AC_TOKEN" -H 'Content-Type: application/json' \
        -d "$hb_body" "$AC_BASE/api/v1/ac/heartbeat")"; then
  die "步骤3 心跳失败：网络/curl 错误"
fi
[ "$hb_code" = "200" ] || {
  printf 'ac-agent: ERROR: 步骤3 心跳 HTTP %s，响应：%s\n' \
    "$hb_code" "$(tr -d '\n' < "$HB" | cut -c1-300)" >&2
  exit 92
}
printf '步骤3: 心跳成功 (ip=%s, 服务端 online=%s)\n' \
  "$local_ip" "$(jq -r '.online // "unknown"' "$HB")"

# ---- 步骤 4：再拉一次配置；内容不变则静默，变了才提示 ----
if ! code2="$(pull_config "$BODY2")"; then
  die "步骤4 复拉配置失败：网络/curl 错误"
fi
[ "$code2" = "200" ] || die "步骤4 复拉配置 HTTP $code2"
jq -r '.hostapd' "$BODY2" > "$NEWOUT"
if cmp -s -- "$AC_OUT" "$NEWOUT"; then
  :  # 内容不变：按约定静默，不输出任何一行
else
  mv -f -- "$NEWOUT" "$AC_OUT"
  printf '步骤4: 配置在两次拉取之间发生变化，已刷新 %s（%s 行）\n' \
    "$AC_OUT" "$(wc -l < "$AC_OUT" | tr -d '[:space:]')"
fi
