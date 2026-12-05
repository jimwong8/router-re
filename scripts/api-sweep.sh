#!/bin/bash
# 设备 API 体检：把无参数 GET 路由全打一遍，只对**异常**报警。
#
# 为什么需要这个：101 个模块、220 个 GET 路由，任何一个路径写错、依赖的
# 服务没起、handler panic，都不会有人立刻发现——除非有人正好点到那个页面。
# 这个脚本是"部署后跑一遍"的常规检查。
#
# 判据的分层很重要：
#   2xx         正常
#   400/422     多半是"缺参数"的正常拒绝，不是故障 —— 不报警
#   404         路由可能写错了（注册了但 handler 路径不符）—— 报警
#   5xx         真的坏了 —— 报警
#
# 用法：
#   ./scripts/api-sweep.sh                 # 用默认设备
#   HOST=10.100.1.132 ./scripts/api-sweep.sh

set -uo pipefail

HOST="${HOST:-10.100.1.132}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10)

# 从源码提取无参数 GET 路由，保证和设备上跑的是同一份代码
# 脚本可能在仓库根也可能在别处调用，按脚本自身位置定位源码目录
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="${ROOT}/mgmtd/internal/server"
[ -d "$SRC" ] || { echo "找不到 $SRC" >&2; exit 2; }

ROUTES_TMP=$(mktemp "${TMPDIR:-/tmp}/routes.XXXXXX")
trap 'rm -f "$ROUTES_TMP"' EXIT

grep -rhoE '"GET /api/v1/[a-z0-9/_-]+"' --include='*.go' "$SRC" \
    | sed 's/.*"GET //; s/"$//' | sort -u > "$ROUTES_TMP"

TOTAL=$(wc -l < "$ROUTES_TMP")
[ "$TOTAL" -gt 0 ] || { echo "没提取到路由，检查是否在项目根目录运行" >&2; exit 2; }

echo "==> 体检 $HOST，$TOTAL 条无参数 GET 路由"

timeout 60 scp "${SSH_OPTS[@]}" "$ROUTES_TMP" "root@${HOST}:/tmp/api-routes.txt" >/dev/null 2>&1 || {
    echo "上传路由清单失败" >&2; exit 1
}

timeout 280 ssh "${SSH_OPTS[@]}" "root@${HOST}" 'bash -s' <<'REMOTE'
set -uo pipefail
UP=$(grep '^MGM_ADMIN_USER=' /etc/router-re/agent.env | cut -d= -f2-)
PP=$(grep '^MGM_ADMIN_PASSWORD=' /etc/router-re/agent.env | cut -d= -f2-)
TOK=$(curl -s -m 8 -X POST http://127.0.0.1:9090/api/v1/auth/login \
    -H 'content-type: application/json' \
    -d "{\"username\":\"$UP\",\"password\":\"$PP\"}" \
    | python3 -c 'import sys,json;print(json.load(sys.stdin).get("token",""))')
[ -n "$TOK" ] || { echo "登录失败"; exit 1; }

ok=0; client=0; notfound=0; server=0; routed=0
NF=(); SV=(); RT=()
while IFS= read -r route; do
    [ -z "$route" ] && continue
    code=$(curl -s -m 8 -o /tmp/sweep.b -w '%{http_code}' \
        -H "Authorization: Bearer $TOK" "http://127.0.0.1:9090${route}")
    case "$code" in
        2*)            ok=$((ok+1)) ;;
        400|422)       client=$((client+1)) ;;
        404)
            # 区分两种 404：路由根本没注册（Go 默认文本页）vs 资源不存在
            # （我们自己的 JSON 错误体）。前者是缺陷，后者是正常。
            if head -c 1 /tmp/sweep.b 2>/dev/null | grep -q '{'; then
                notfound=$((notfound+1))
            else
                routed=$((routed+1)); RT+=("$route")
            fi
            ;;
        5*)            server=$((server+1)); SV+=("$code $route :: $(head -c 100 /tmp/sweep.b | tr -d '\n')") ;;
        *)             server=$((server+1)); SV+=("$code $route") ;;
    esac
done < /tmp/api-routes.txt

echo "  2xx        $ok"
echo "  400/422    $client  （缺参数，正常）"
echo "  404 资源   $notfound  （JSON 错误体，资源不存在，正常）"
echo "  404 路由   $routed  （纯文本，说明路由没注册）"
echo "  5xx/其它   $server"

if [ ${#RT[@]} -gt 0 ]; then
    echo
    echo "  == 404 路由缺失（注册的路径和实际访问的不符）"
    printf '    %s\n' "${RT[@]}" | head -20
fi
if [ ${#SV[@]} -gt 0 ]; then
    echo
    echo "  == 5xx（真的坏了）"
    printf '    %s\n' "${SV[@]}" | head -20
    exit 1
fi
remain=$((routed + server))
[ "$remain" -eq 0 ] && echo && echo "  结论：全部正常" || exit 1
REMOTE
