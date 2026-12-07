#!/usr/bin/env bash
set -uo pipefail

ROOT="/home/jimwong/projects/router-re"
LOGDIR="${ROOT}/logs"
LOGFILE="${LOGDIR}/all_e2e_gate.log"
mkdir -p "$LOGDIR"

ts() { date '+%Y-%m-%d %H:%M:%S'; }

# Step results: name | status | keyline
declare -a STEP_NAMES=()
declare -a STEP_STATUS=()
declare -a STEP_KEY=()

run_step() {
  local name="$1"; shift
  local cmd="$*"
  local code=0
  local out
  out=$(timeout 600s bash -c "$cmd" 2>&1) || code=$?
  # capture last non-empty line
  local keyline
  keyline=$(echo "$out" | grep -v '^$' | tail -n 1 || true)
  # determine status
  local status
  if [ "$code" -eq 0 ]; then status="PASS"; elif [ "$code" -eq 124 ]; then status="TIMEOUT"; else status="FAIL"; fi
  # if output contains FAIL and exit 0? treat as FAIL if "FAIL:" present
  if echo "$out" | grep -q "FAIL:"; then
    # if any FAIL token, mark FAIL unless code 0 and no FAIL? We'll mark FAIL
    status="FAIL"
  fi
  STEP_NAMES+=("$name")
  STEP_STATUS+=("$status")
  STEP_KEY+=("$keyline")
  # log
  {
    echo "===== $(ts) $name ====="
    echo "$out"
    echo "exit_code=$code status=$status"
    echo
  } >> "$LOGFILE"
  # print section header already done by caller? We'll print here
  echo "----- output -----"
  echo "$out"
  echo "exit_code=$code status=$status"
}

# Step 0: dependency check
echo "=== [0/4] 依赖检查 ==="
for dep in scripts/ipv6_e2e.sh scripts/p1_features_e2e.sh scripts/api_new_endpoints_e2e.sh; do
  if [ -f "${ROOT}/${dep}" ]; then
    echo "OK  ${dep}"
  else
    echo "SKIP ${dep} (缺失)"
  fi
done
echo

# Step 1: build + tests
echo "=== [1/4] 编译+全量测试 ==="
run_step "build+test" "cd ${ROOT}/mgmtd && CGO_ENABLED=1 go build ./... && CGO_ENABLED=1 go test ./internal/... -count=1"
echo

# Step 2: IPv6 E2E
echo "=== [2/4] IPv6 E2E ==="
if [ -f "${ROOT}/scripts/ipv6_e2e.sh" ]; then
  run_step "ipv6_e2e" "bash ${ROOT}/scripts/ipv6_e2e.sh"
else
  STEP_NAMES+=("ipv6_e2e"); STEP_STATUS+=("SKIP"); STEP_KEY+=("script missing")
  echo "SKIP: scripts/ipv6_e2e.sh 缺失"
fi
echo

# Step 3: P1 features E2E
echo "=== [3/4] P1 功能 E2E ==="
if [ -f "${ROOT}/scripts/p1_features_e2e.sh" ]; then
  run_step "p1_features_e2e" "bash ${ROOT}/scripts/p1_features_e2e.sh"
else
  STEP_NAMES+=("p1_features_e2e"); STEP_STATUS+=("SKIP"); STEP_KEY+=("script missing")
  echo "SKIP: scripts/p1_features_e2e.sh 缺失"
fi
echo

# Step 4: new endpoints E2E
echo "=== [4/4] 新端点 E2E ==="
if [ -f "${ROOT}/scripts/api_new_endpoints_e2e.sh" ]; then
  run_step "api_new_endpoints_e2e" "bash ${ROOT}/scripts/api_new_endpoints_e2e.sh"
else
  STEP_NAMES+=("api_new_endpoints_e2e"); STEP_STATUS+=("SKIP"); STEP_KEY+=("script missing")
  echo "SKIP: scripts/api_new_endpoints_e2e.sh 缺失"
fi
echo

# Summary
echo "================ 汇总 ================"
printf "%-28s | %-8s | %s\n" "步骤" "结果" "关键输出行"
for i in "${!STEP_NAMES[@]}"; do
  printf "%-28s | %-8s | %s\n" "${STEP_NAMES[$i]}" "${STEP_STATUS[$i]}" "${STEP_KEY[$i]}"
done
echo
FAIL_COUNT=0
for s in "${STEP_STATUS[@]}"; do
  if [ "$s" = "FAIL" ] || [ "$s" = "TIMEOUT" ]; then FAIL_COUNT=$((FAIL_COUNT+1)); fi
done
if [ "$FAIL_COUNT" -gt 0 ]; then
  echo "总结果: FAIL (${FAIL_COUNT} 步失败)"
  exit 1
else
  echo "总结果: PASS"
  exit 0
fi