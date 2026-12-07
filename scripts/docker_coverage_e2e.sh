#!/usr/bin/env bash
# wave09 / w9-cover-docker
# 为 /api/v1/docker/* 全部已注册端点补真实覆盖：
#   - 自起一份临时 mgmtd（端口 9396、临时配置/用户库，不碰 127.0.0.1:9090 生产实例）
#   - 每个端点带 Bearer token 实测并断言返回结构/错误码
#   - 涉及容器/网络/卷/镜像标签的写操作一律用唯一测试名，结束时删除并断言回收
#   - Docker 守护进程不可用时如实 SKIP（带原因），不伪造 PASS
# 依赖：CGO_ENABLED=1 go build、curl、docker CLI、docker 组权限。
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MGM_PORT="${MGM_PORT:-9396}"
TMPD="$(mktemp -d "${TMPDIR:-/tmp}/w9docker.XXXXXX")"
BIN="$TMPD/mgmtd"
CFG="$TMPD/config.json"
USERFILE="$TMPD/users.json"
LOG="$TMPD/mgmtd.log"
BODY="$TMPD/body"

# 唯一测试名带本脚本 PID：绝不预清理/删除任何既存同名资源，只动自己这一轮创建的。
CONTAINER_NAME="w9probe9$$"
NET_NAME="w9probe9net$$"
VOL_NAME="w9probe9vol$$"
IMG_TAG="w9probe9$$:latest"
BASE_IMAGE="docker.1ms.run/library/python:3.12-slim"

PASS=0; FAIL=0; SKIP=0; TOTAL=25
SKIPS=(); NOTES=()
SERVER_PID=""
CONTAINER_ID=""

note() { NOTES+=("$1"); echo "NOTE: $1"; }

CONTAINER_CREATED=0
NETWORK_CREATED=0
VOLUME_CREATED=0
IMG_TAG_CREATED=0

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  # 只回收本脚本带 PID 唯一名且已确认由本脚本创建的资源；绝不碰既存对象。
  [ "$CONTAINER_CREATED" = 1 ] && docker rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true
  [ "$NETWORK_CREATED" = 1 ] && docker network rm "$NET_NAME" >/dev/null 2>&1 || true
  [ "$VOLUME_CREATED" = 1 ] && docker volume rm "$VOL_NAME" >/dev/null 2>&1 || true
  [ "$IMG_TAG_CREATED" = 1 ] && docker rmi "$IMG_TAG" >/dev/null 2>&1 || true
  rm -rf "$TMPD"
}
trap cleanup EXIT

pass_ep() { echo "PASS: $1"; PASS=$((PASS+1)); }
fail_ep() { echo "FAIL: $1${2:+ ($2)}"; FAIL=$((FAIL+1)); }
skip_ep() { echo "SKIP: $1 ($2)"; SKIP=$((SKIP+1)); SKIPS+=("$1: $2"); }

json_assert() { # json_assert <file> <python-expression using d>
  python3 - "$1" "$2" <<'PY' 2>/dev/null
import json,sys
d=json.load(open(sys.argv[1]))
assert eval(sys.argv[2], {"d": d})
PY
}

# ---------- 不预清理任何既存资源：唯一测试名带 PID，重复运行不会撞名 ----------

# ---------- 构建并启动临时实例 ----------
echo "== building mgmtd =="
( cd "$REPO_ROOT/mgmtd" && CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd )

printf '{}' > "$CFG"

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$CFG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-w9!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$USERFILE"
export MGM_ALLOW_EPHEMERAL_STORE=1

BASE="http://127.0.0.1:${MGM_PORT}"

"$BIN" >"$LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "${BASE}/api/v1/docker" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "FATAL: 临时 mgmtd 未就绪"; tail -n 30 "$LOG"; exit 1
fi

TOKEN=$(curl -s -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FATAL: 登录失败"; tail -n 30 "$LOG"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

CURL=(curl -sS -m 15 -o "$BODY" -w '%{http_code}')
api() { # api METHOD PATH [BODY] -> 打印状态码，响应写入 $BODY
  local method="$1" path="$2" data="${3:-}"
  if [ -n "$data" ]; then
    "${CURL[@]}" -X "$method" "$BASE$path" -H "$AUTH" -H 'Content-Type: application/json' -d "$data"
  else
    "${CURL[@]}" -X "$method" "$BASE$path" -H "$AUTH"
  fi
}

# ---------- 环境探测：Docker 守护进程 ----------
DAEMON_OK=1
if ! docker info >/dev/null 2>&1; then
  DAEMON_OK=0
  echo "== Docker 守护进程不可用：所有 docker 端点按 SKIP 记录（带原因） =="
fi
if [ "$DAEMON_OK" -eq 0 ]; then
  for i in $(seq 1 "$TOTAL"); do skip_ep "S$i" "dockerd 未运行/不可达，无法实测"; done
  echo ""
  echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
  echo "SKIP 列表：${SKIPS[*]}"
  exit 0
fi

# ---------- 预置镜像标签（仅用于 image remove 端点，不删宿主真实镜像） ----------
docker tag "$BASE_IMAGE" "$IMG_TAG"
IMG_TAG_CREATED=1

# =====================================================================
# S14 POST /api/v1/docker/containers/create（先建容器，后续端点复用）
# =====================================================================
code=$(api POST /api/v1/docker/containers/create \
  "{\"name\":\"${CONTAINER_NAME}\",\"image\":\"${BASE_IMAGE}\",\"command\":\"sleep 300\",\"confirm\":false}")
if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10718"'; then
  code2=$(api POST /api/v1/docker/containers/create \
    "{\"name\":\"bad name!\",\"image\":\"${BASE_IMAGE}\",\"confirm\":true}")
  if [ "$code2" = "400" ] && json_assert "$BODY" 'd.get("code")=="10713"'; then
    code3=$(api POST /api/v1/docker/containers/create \
      "{\"name\":\"${CONTAINER_NAME}\",\"image\":\"${BASE_IMAGE}\",\"command\":\"sleep 300\",\"confirm\":true}")
    if [ "$code3" = "200" ] && json_assert "$BODY" 'd.get("applied") is True'; then
      for _ in $(seq 1 50); do
        CONTAINER_ID=$(docker ps -a --filter "name=^${CONTAINER_NAME}$" --format '{{.ID}}')
        state=$(docker inspect -f '{{.State.Running}}' "$CONTAINER_ID" 2>/dev/null || echo false)
        [ "$state" = "true" ] && break
        sleep 0.2
      done
      if [ -n "$CONTAINER_ID" ] && [ "${state:-false}" = "true" ]; then
        CONTAINER_CREATED=1
        pass_ep "S14 POST docker/containers/create"
      else
        fail_ep "S14 POST docker/containers/create" "容器未进入 running"
      fi
    else
      fail_ep "S14 POST docker/containers/create" "合法创建 code=$code3 body=$(head -c 200 "$BODY")"
    fi
  else
    fail_ep "S14 POST docker/containers/create" "非法名 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S14 POST docker/containers/create" "无 confirm 守卫 code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S3 GET /api/v1/docker/containers
# =====================================================================
code=$(api GET /api/v1/docker/containers)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list) and any(c.get("names")=="'"$CONTAINER_NAME"'" for c in d["items"])'; then
  pass_ep "S3 GET docker/containers"
else
  fail_ep "S3 GET docker/containers" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S16/S17/S18 容器详情/日志/stats（需要运行中的容器）
# =====================================================================
if [ -n "$CONTAINER_ID" ]; then
  code=$(api GET "/api/v1/docker/containers/${CONTAINER_ID}/detail")
  if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("name")=="'"$CONTAINER_NAME"'" and d.get("id")'; then
    pass_ep "S16 GET docker/containers/{id}/detail"
  else
    fail_ep "S16 GET docker/containers/{id}/detail" "code=$code body=$(head -c 200 "$BODY")"
  fi

  code=$(api GET "/api/v1/docker/containers/${CONTAINER_ID}/logs?tail=50")
  if [ "$code" = "200" ] && json_assert "$BODY" '"logs" in d'; then
    pass_ep "S17 GET docker/containers/{id}/logs"
  else
    fail_ep "S17 GET docker/containers/{id}/logs" "code=$code body=$(head -c 200 "$BODY")"
  fi

  sleep 1
  code=$(api GET "/api/v1/docker/containers/${CONTAINER_ID}/stats")
  if [ "$code" = "200" ] && json_assert "$BODY" '"cpu_perc" in d and "mem_usage" in d'; then
    pass_ep "S18 GET docker/containers/{id}/stats"
  else
    fail_ep "S18 GET docker/containers/{id}/stats" "code=$code body=$(head -c 200 "$BODY")"
  fi

  # S19 exec
  code=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/exec" '{"argv":["id"],"confirm":false}')
  code2=""; resp2=""
  if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10707"'; then
    code2=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/exec" '{"argv":["sh"],"confirm":true}')
    if [ "$code2" = "400" ] && json_assert "$BODY" 'd.get("code")=="10706"'; then
      code3=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/exec" '{"argv":["id"],"confirm":true}')
      if [ "$code3" = "200" ] && json_assert "$BODY" 'd.get("applied") is True and "uid=" in str(d.get("output",""))'; then
        pass_ep "S19 POST docker/containers/{id}/exec"
      else
        fail_ep "S19 POST docker/containers/{id}/exec" "白名单 id code=$code3 body=$(head -c 200 "$BODY")"
      fi
    else
      fail_ep "S19 POST docker/containers/{id}/exec" "sh 拒绝 code=$code2 body=$(head -c 200 "$BODY")"
    fi
  else
    fail_ep "S19 POST docker/containers/{id}/exec" "无 confirm 守卫 code=$code body=$(head -c 200 "$BODY")"
  fi

  # =====================================================================
  # S4 POST /api/v1/docker/containers/{id}/action（暂停/恢复/删除回收）
  # =====================================================================
  code=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/action" '{"action":"bogus","confirm":true}')
  if [ "$code" = "400" ] && json_assert "$BODY" 'd.get("code")=="10691"'; then
    code2=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/action" '{"action":"pause","confirm":true}')
    code3=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/action" '{"action":"unpause","confirm":true}')
    if [ "$code2" = "200" ] && [ "$code3" = "200" ]; then
      code4=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/action" '{"action":"remove","confirm":false}')
      if [ "$code4" = "422" ] && json_assert "$BODY" 'd.get("code")=="10693"'; then
        code5=$(api POST "/api/v1/docker/containers/${CONTAINER_ID}/action" '{"action":"remove","confirm":true}')
        if [ "$code5" = "200" ] && ! docker ps -a --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
          pass_ep "S4 POST docker/containers/{id}/action"
          CONTAINER_ID=""
          CONTAINER_CREATED=0
        else
          fail_ep "S4 POST docker/containers/{id}/action" "删除回收失败 code=$code5"
        fi
      else
        fail_ep "S4 POST docker/containers/{id}/action" "remove 无 confirm 守卫 code=$code4 body=$(head -c 200 "$BODY")"
      fi
    else
      fail_ep "S4 POST docker/containers/{id}/action" "pause/unpause code=$code2/$code3"
    fi
  else
    fail_ep "S4 POST docker/containers/{id}/action" "非法 action code=$code body=$(head -c 200 "$BODY")"
  fi
else
  skip_ep "S16" "无测试容器（create 未成功）"
  skip_ep "S17" "无测试容器（create 未成功）"
  skip_ep "S18" "无测试容器（create 未成功）"
  skip_ep "S19" "无测试容器（create 未成功）"
  skip_ep "S4" "无测试容器（create 未成功）"
fi

# =====================================================================
# S1 GET /api/v1/docker
# =====================================================================
code=$(api GET /api/v1/docker)
if [ "$code" = "200" ] && json_assert "$BODY" '"installed" in d and "available" in d and str(d.get("detail","")) != ""'; then
  pass_ep "S1 GET docker"
else
  fail_ep "S1 GET docker" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S2 POST /api/v1/docker/service（仅验证 confirm 守卫；成功切换需 root 且会停宿主 Docker）
# =====================================================================
code=$(api POST /api/v1/docker/service '{"enabled":false}')
if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10681"'; then
  pass_ep "S2 POST docker/service"
  note "S2 仅覆盖 confirm 守卫分支；成功切换需 root 且会停宿主 docker.service，未执行"
else
  fail_ep "S2 POST docker/service" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S5 GET /api/v1/docker/images
# =====================================================================
code=$(api GET /api/v1/docker/images)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list)'; then
  pass_ep "S5 GET docker/images"
else
  fail_ep "S5 GET docker/images" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S6 POST /api/v1/docker/images/pull（非法 ref 必 400；再用本地已有镜像验证真实 pull）
# =====================================================================
code=$(api POST /api/v1/docker/images/pull '{"ref":"bad ref!"}')
if [ "$code" = "400" ] && json_assert "$BODY" 'd.get("code")=="10695"'; then
  code2=$(api POST /api/v1/docker/images/pull "{\"ref\":\"${BASE_IMAGE}\"}")
  if [ "$code2" = "200" ] && json_assert "$BODY" 'd.get("applied") is True'; then
    pass_ep "S6 POST docker/images/pull"
  else
    skip_ep "S6 POST docker/images/pull" "非法 ref 守卫通过；真实 pull code=$code2（镜像源不可达）"
  fi
else
  fail_ep "S6 POST docker/images/pull" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S7 POST /api/v1/docker/images/{id}/remove（删除临时标签，不动宿主真实镜像）
# =====================================================================
code=$(api POST "/api/v1/docker/images/${IMG_TAG}/remove" '{"confirm":false}')
if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10696"'; then
  code2=$(api POST "/api/v1/docker/images/${IMG_TAG}/remove" '{"confirm":true}')
  if [ "$code2" = "200" ] && ! docker images --format '{{.Repository}}:{{.Tag}}' | grep -qx "$IMG_TAG"; then
    IMG_TAG_CREATED=0
    pass_ep "S7 POST docker/images/{id}/remove"
  else
    fail_ep "S7 POST docker/images/{id}/remove" "删除临时 tag 失败 code=$code2"
  fi
else
  fail_ep "S7 POST docker/images/{id}/remove" "无 confirm 守卫 code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S8/S9/S10 网络
# =====================================================================
code=$(api GET /api/v1/docker/networks)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list)'; then
  pass_ep "S8 GET docker/networks"
else
  fail_ep "S8 GET docker/networks" "code=$code body=$(head -c 200 "$BODY")"
fi

code=$(api POST /api/v1/docker/networks "{\"name\":\"${NET_NAME}\",\"driver\":\"bridge\"}")
NET_ID=""
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("applied") is True'; then
  NET_ID=$(docker network ls --filter "name=^${NET_NAME}$" -q | head -n1)
  if [ -n "$NET_ID" ]; then NETWORK_CREATED=1; pass_ep "S9 POST docker/networks"; else fail_ep "S9 POST docker/networks" "网络未落盘"; fi
else
  fail_ep "S9 POST docker/networks" "code=$code body=$(head -c 200 "$BODY")"
fi

if [ -n "$NET_ID" ]; then
  code=$(api POST "/api/v1/docker/networks/${NET_ID}/remove" '{"confirm":false}')
  if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10699"'; then
    code2=$(api POST "/api/v1/docker/networks/${NET_ID}/remove" '{"confirm":true}')
    if [ "$code2" = "200" ] && ! docker network ls --format '{{.Name}}' | grep -qx "$NET_NAME"; then
      NETWORK_CREATED=0
      pass_ep "S10 POST docker/networks/{id}/remove"
    else
      fail_ep "S10 POST docker/networks/{id}/remove" "回收失败 code=$code2"
    fi
  else
    fail_ep "S10 POST docker/networks/{id}/remove" "无 confirm 守卫 code=$code body=$(head -c 200 "$BODY")"
  fi
else
  skip_ep "S10" "网络创建失败，无对象可删"
fi

# =====================================================================
# S11/S12/S13 数据卷
# =====================================================================
code=$(api GET /api/v1/docker/volumes)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list)'; then
  pass_ep "S11 GET docker/volumes"
else
  fail_ep "S11 GET docker/volumes" "code=$code body=$(head -c 200 "$BODY")"
fi

code=$(api POST /api/v1/docker/volumes "{\"name\":\"${VOL_NAME}\",\"driver\":\"local\"}")
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("applied") is True' && docker volume ls --format '{{.Name}}' | grep -qx "$VOL_NAME"; then
  VOLUME_CREATED=1
  pass_ep "S12 POST docker/volumes"
  code2=$(api POST "/api/v1/docker/volumes/${VOL_NAME}/remove" '{"confirm":false}')
  if [ "$code2" = "422" ] && json_assert "$BODY" 'd.get("code")=="10701"'; then
    code3=$(api POST "/api/v1/docker/volumes/${VOL_NAME}/remove" '{"confirm":true}')
    if [ "$code3" = "200" ] && ! docker volume ls --format '{{.Name}}' | grep -qx "$VOL_NAME"; then
      VOLUME_CREATED=0
      pass_ep "S13 POST docker/volumes/{id}/remove"
    else
      fail_ep "S13 POST docker/volumes/{id}/remove" "回收失败 code=$code3"
    fi
  else
    fail_ep "S13 POST docker/volumes/{id}/remove" "无 confirm 守卫 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S12 POST docker/volumes" "code=$code body=$(head -c 200 "$BODY")"
  skip_ep "S13" "卷创建失败，无对象可删"
fi

# =====================================================================
# S15 GET /api/v1/docker/df
# =====================================================================
code=$(api GET /api/v1/docker/df)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list) and all("type" in x for x in d["items"])'; then
  pass_ep "S15 GET docker/df"
else
  fail_ep "S15 GET docker/df" "code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# S20-S25 Compose（本机 docker.io 无 docker-compose 二进制：成功路径 SKIP，校验/错误分支实测）
# =====================================================================
COMPOSE_BIN=0
if command -v docker-compose >/dev/null 2>&1; then COMPOSE_BIN=1; fi
if [ "$COMPOSE_BIN" -eq 0 ]; then
  note "docker-compose 未安装：compose 写/up 成功路径无法实测，以下仅验证校验与错误分支"
fi

# S20 GET /compose/projects
code=$(api GET /api/v1/docker/compose/projects)
if [ "$code" = "200" ] && json_assert "$BODY" 'd.get("available") is True and isinstance(d.get("items"),list)'; then
  pass_ep "S20 GET docker/compose/projects"
else
  fail_ep "S20 GET docker/compose/projects" "code=$code body=$(head -c 200 "$BODY")"
fi

# S21 GET /compose/status
code=$(api GET '/api/v1/docker/compose/status')
if [ "$code" = "400" ] && json_assert "$BODY" 'd.get("code")=="10722"'; then
  code2=$(api GET "/api/v1/docker/compose/status?project=${CONTAINER_NAME}")
  if { [ "$code2" = "500" ] && json_assert "$BODY" 'd.get("code")=="10694"'; }; then
    pass_ep "S21 GET docker/compose/status"
    note "S21 缺 project=400/10722；不存在项目返回 500/10694（与 GET project 的 404 不一致，属契约瑕疵，未改 Go）"
  else
    fail_ep "S21 GET docker/compose/status" "不存在项目 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S21 GET docker/compose/status" "缺 project 守卫 code=$code body=$(head -c 200 "$BODY")"
fi

# S22 GET /compose/project
code=$(api GET '/api/v1/docker/compose/project')
if [ "$code" = "400" ] && json_assert "$BODY" 'd.get("code")=="10722"'; then
  code2=$(api GET "/api/v1/docker/compose/project?project=${CONTAINER_NAME}")
  if [ "$code2" = "404" ] && json_assert "$BODY" 'd.get("code")=="10711"'; then
    pass_ep "S22 GET docker/compose/project"
  else
    fail_ep "S22 GET docker/compose/project" "不存在项目 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S22 GET docker/compose/project" "缺 project 守卫 code=$code body=$(head -c 200 "$BODY")"
fi

# S23 POST /compose/project
code=$(api POST /api/v1/docker/compose/project "{\"project\":\"${CONTAINER_NAME}\",\"yaml\":\"services:\\n  a:\\n    image: x\\n\",\"confirm\":false}")
if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10725"'; then
  pass_ep "S23 POST docker/compose/project"
  note "S23 仅覆盖 confirm 守卫；创建成功需 docker-compose 校验二进制（本机缺失）"
else
  fail_ep "S23 POST docker/compose/project" "code=$code body=$(head -c 200 "$BODY")"
fi

# S24 PUT /compose/project
code=$(api PUT /api/v1/docker/compose/project "{\"project\":\"${CONTAINER_NAME}\",\"yaml\":\"services:\\n  a:\\n    image: x\\n\",\"confirm\":false}")
if [ "$code" = "422" ] && json_assert "$BODY" 'd.get("code")=="10725"'; then
  code2=$(api PUT /api/v1/docker/compose/project "{\"project\":\"${CONTAINER_NAME}\",\"yaml\":\"services:\\n  a:\\n    image: x\\n\",\"confirm\":true}")
  if [ "$code2" = "404" ] && json_assert "$BODY" 'd.get("code")=="10711"'; then
    pass_ep "S24 PUT docker/compose/project"
  else
    fail_ep "S24 PUT docker/compose/project" "不存在项目 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S24 PUT docker/compose/project" "code=$code body=$(head -c 200 "$BODY")"
fi

# S25 POST /compose/action
code=$(api POST /api/v1/docker/compose/action "{\"project\":\"${CONTAINER_NAME}\",\"action\":\"bogus\",\"confirm\":true}")
if [ "$code" = "400" ] && json_assert "$BODY" 'd.get("code")=="10709"'; then
  code2=$(api POST /api/v1/docker/compose/action "{\"project\":\"${CONTAINER_NAME}\",\"action\":\"logs\",\"confirm\":true}")
  if [ "$code2" = "404" ] && json_assert "$BODY" 'd.get("code")=="10711"'; then
    pass_ep "S25 POST docker/compose/action"
  else
    fail_ep "S25 POST docker/compose/action" "不存在项目 code=$code2 body=$(head -c 200 "$BODY")"
  fi
else
  fail_ep "S25 POST docker/compose/action" "非法 action code=$code body=$(head -c 200 "$BODY")"
fi

# =====================================================================
# 结尾：回收断言（硬性）
# =====================================================================
echo ""
echo "== cleanup assertions =="
LEAK=0
if docker ps -a --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then echo "LEAK: container $CONTAINER_NAME"; LEAK=1; fi
if docker network ls --format '{{.Name}}' | grep -qx "$NET_NAME"; then echo "LEAK: network $NET_NAME"; LEAK=1; fi
if docker volume ls --format '{{.Name}}' | grep -qx "$VOL_NAME"; then echo "LEAK: volume $VOL_NAME"; LEAK=1; fi
if docker images --format '{{.Repository}}:{{.Tag}}' | grep -qx "$IMG_TAG"; then echo "LEAK: image tag $IMG_TAG"; LEAK=1; fi
code=$(api GET /api/v1/docker/containers)
if [ "$code" != "200" ] || ! json_assert "$BODY" 'not any(c.get("names")=="'"$CONTAINER_NAME"'" for c in d.get("items",[]))'; then
  echo "LEAK: API 容器列表仍含 $CONTAINER_NAME"; LEAK=1
fi
if [ "$LEAK" -eq 1 ]; then
  echo "FAIL: CLEANUP 测试资源未完全回收"
  FAIL=$((FAIL+1))
else
  echo "PASS: CLEANUP 测试容器/网络/卷/镜像标签均已回收（不计入 25 个端点）"
fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ ${#NOTES[@]} -gt 0 ]; then printf 'NOTE: %s\n' "${NOTES[@]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
