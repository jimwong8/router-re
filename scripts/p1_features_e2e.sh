#!/usr/bin/env bash
set -euo pipefail

ROOT='/home/jimwong/projects/router-re'
TMPD=$(mktemp -d)
trap 'rm -rf "$TMPD"' EXIT

if [ ! -d "$ROOT/mgmtd" ]; then
  printf 'FAIL: ROOT/mgmtd 不存在: %s\n' "$ROOT" >&2
  exit 2
fi

PASS_N=0
SKIP_N=0
FAIL_N=0

ms_now() { date +%s%3N; }

finish() {
  local id="$1" name="$2" status="$3" start="$4" detail="${5:-}"
  local ms=$(( $(ms_now) - start ))
  case "$status" in
    PASS) PASS_N=$((PASS_N + 1)) ;;
    SKIP) SKIP_N=$((SKIP_N + 1)) ;;
    FAIL) FAIL_N=$((FAIL_N + 1)) ;;
  esac
  printf '%s %-6s %-10s 耗时 %d.%03ds\n' "$id" "$status" "$name" "$((ms / 1000))" "$((ms % 1000))"
  if [ -n "$detail" ]; then printf '       %s\n' "$detail"; fi
  return 0
}

dump_tail() {
  local log="$1" n="${2:-15}"
  if [ -s "$log" ]; then tail -n "$n" "$log" 2>/dev/null | sed 's/^/       /' || true; fi
  return 0
}

cd "$ROOT/mgmtd"

# S1 ovpn: Revoke / CRL
start=$(ms_now)
if [ -f "$ROOT/mgmtd/internal/ovpn/revoke.go" ]; then
  if CGO_ENABLED=1 go test ./internal/ovpn/ -run 'Revoke|CRL' -count=1 > "$TMPD/s1.log" 2>&1; then
    finish S1 ovpn PASS "$start"
  else
    finish S1 ovpn FAIL "$start" 'go test ./internal/ovpn/ -run Revoke|CRL 失败'
    dump_tail "$TMPD/s1.log"
  fi
else
  finish S1 ovpn SKIP "$start" 'internal/ovpn/revoke.go 不存在'
fi

# S2 ipsec: Role
start=$(ms_now)
if [ -f "$ROOT/mgmtd/internal/ipsec/role.go" ]; then
  if CGO_ENABLED=1 go test ./internal/ipsec/ -run 'Role' -count=1 > "$TMPD/s2.log" 2>&1; then
    finish S2 ipsec PASS "$start"
  else
    finish S2 ipsec FAIL "$start" 'go test ./internal/ipsec/ -run Role 失败'
    dump_tail "$TMPD/s2.log"
  fi
else
  finish S2 ipsec SKIP "$start" 'internal/ipsec/role.go 不存在'
fi

# S3 backup: Backup / Encrypt
start=$(ms_now)
if [ -f "$ROOT/mgmtd/internal/storage/backup.go" ]; then
  if CGO_ENABLED=1 go test ./internal/storage/ -run 'Backup|Encrypt' -count=1 > "$TMPD/s3.log" 2>&1; then
    finish S3 backup PASS "$start"
  else
    finish S3 backup FAIL "$start" 'go test ./internal/storage/ -run Backup|Encrypt 失败'
    dump_tail "$TMPD/s3.log"
  fi
else
  finish S3 backup SKIP "$start" 'internal/storage/backup.go 不存在'
fi

# S4 dhcpv6: V6Server
start=$(ms_now)
if [ -f "$ROOT/mgmtd/internal/dhcp/v6server.go" ]; then
  if CGO_ENABLED=1 go test ./internal/dhcp/ -run 'V6Server' -count=1 > "$TMPD/s4.log" 2>&1; then
    finish S4 dhcpv6 PASS "$start"
  else
    finish S4 dhcpv6 FAIL "$start" 'go test ./internal/dhcp/ -run V6Server 失败'
    dump_tail "$TMPD/s4.log"
  fi
else
  finish S4 dhcpv6 SKIP "$start" 'internal/dhcp/v6server.go 不存在'
fi

# S5 build
start=$(ms_now)
if CGO_ENABLED=1 go build ./... > "$TMPD/s5.log" 2>&1; then
  finish S5 build PASS "$start"
else
  finish S5 build FAIL "$start" 'go build ./... 失败'
  dump_tail "$TMPD/s5.log" 30
fi

# S6 four-package full test (only packages that exist)
start=$(ms_now)
pkgs=()
for p in ovpn ipsec storage dhcp; do
  if [ -d "$ROOT/mgmtd/internal/$p" ]; then pkgs+=("./internal/$p/"); fi
done
if [ "${#pkgs[@]}" -gt 0 ]; then
  if CGO_ENABLED=1 go test "${pkgs[@]}" -count=1 > "$TMPD/s6.log" 2>&1; then rc=0; else rc=$?; fi
  while IFS= read -r line; do
    case "$line" in
      ok*|FAIL*|'?'*) printf '       %s\n' "$line" ;;
    esac
  done < "$TMPD/s6.log"
  if [ "$rc" -eq 0 ]; then
    finish S6 四包全测 PASS "$start" "${#pkgs[@]} 个包"
  else
    finish S6 四包全测 FAIL "$start" "${#pkgs[@]} 个包，rc=$rc"
    dump_tail "$TMPD/s6.log" 30
  fi
else
  finish S6 四包全测 SKIP "$start" '四个包均不存在'
fi

# S7 IPv6 regression: chained gate
start=$(ms_now)
if [ -f "$ROOT/scripts/ipv6_e2e.sh" ]; then
  cd "$ROOT"
  if bash scripts/ipv6_e2e.sh > "$TMPD/s7.log" 2>&1; then rc=0; else rc=$?; fi
  while IFS= read -r line; do
    case "$line" in
      通过*|FAIL*) printf '       %s\n' "$line" ;;
    esac
  done < "$TMPD/s7.log"
  if [ "$rc" -eq 0 ] && grep -Eq '^通过 12([[:space:]]|$)' "$TMPD/s7.log"; then
    finish S7 IPv6回归 PASS "$start" "rc=$rc"
  else
    finish S7 IPv6回归 FAIL "$start" "rc=$rc 或输出未含独立行'通过 12 ...'"
    dump_tail "$TMPD/s7.log" 30
  fi
else
  finish S7 IPv6回归 SKIP "$start" 'scripts/ipv6_e2e.sh 不存在'
fi

echo ''
printf '通过 %d / 共 7（SKIP %d，FAIL %d）\n' "$PASS_N" "$SKIP_N" "$FAIL_N"
if [ "$FAIL_N" -gt 0 ]; then exit 1; fi
exit 0
