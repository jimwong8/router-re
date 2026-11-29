#!/usr/bin/env python3
"""永久禁止在本仓库重新引入无线 AC 控制器。

设计决定见 docs/permanent-decisions.md：AC/AP 分组/批量配置/Mesh/信道扫描
需要 CAPWAP/厂商协议与真实硬件验证，本项目只做本机 SSID/hostapd 渲染。

用法：python3 scripts/check_no_wireless_ac.py
退出码：0=干净，1=发现 AC 残留
"""
from __future__ import annotations

import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

FORBIDDEN_PATHS = [
    "mgmtd/internal/ac",
    "mgmtd/cmd/ac",
    "web/src/views/APManage.vue",
    "web/src/views/WirelessAC.vue",
    "web/src/views/Mesh.vue",
    "web/src/views/WirelessOptimize.vue",
]

# 路由必须以完整段边界结束，避免 /api/v1/accounts、/api/v1/acl 被误伤。
ROUTE_RE = re.compile(
    r'HandleFunc\(\s*"[A-Z]+ /api/v1/(?:wireless/ac|ac|ap)(?:/|\?|")'
)
IMPORT_RE = re.compile(r'"[^"]*/mgmtd/internal/ac"')


def main() -> int:
    bad: list[str] = []

    for rel in FORBIDDEN_PATHS:
        if os.path.exists(os.path.join(ROOT, rel)):
            bad.append(f"forbidden path exists: {rel}")

    wireless_dir = os.path.join(ROOT, "mgmtd/internal/wireless")
    if os.path.isdir(wireless_dir):
        for fn in sorted(os.listdir(wireless_dir)):
            if fn.startswith("ac") and fn.endswith(".go"):
                bad.append(f"forbidden wireless AC file: mgmtd/internal/wireless/{fn}")

    server_go = os.path.join(ROOT, "mgmtd/internal/server/server.go")
    if os.path.exists(server_go):
        text = open(server_go, encoding="utf-8", errors="replace").read()
        for m in ROUTE_RE.finditer(text):
            bad.append(f"forbidden AC/AP route: {m.group(0).strip()}")

    for dirpath, dirnames, files in os.walk(os.path.join(ROOT, "mgmtd")):
        dirnames[:] = [d for d in dirnames if d not in {"vendor", "webdist"}]
        for fn in files:
            if not fn.endswith(".go"):
                continue
            path = os.path.join(dirpath, fn)
            text = open(path, encoding="utf-8", errors="replace").read()
            for m in IMPORT_RE.finditer(text):
                bad.append(f"forbidden AC import in {os.path.relpath(path, ROOT)}")

    if bad:
        print("FAIL: 无线 AC 已永久取消，禁止重新引入：")
        for b in bad:
            print("  -", b)
        return 1

    print("ok: 无无线 AC/AP 控制器残留（设计永久取消）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
