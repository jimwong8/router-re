#!/usr/bin/env python3
"""错误码唯一性守卫。

背景：项目历史上有大量 errBody(<code>, ...) 被不同消息复用，客户端无法仅凭
code 区分错误。一次性重编号会破坏已有契约，因此采用基线策略：

- 当前已存在的冲突写入 scripts/error_code_baseline.json；
- 之后任何新增冲突（或既有冲突的消息集合变化）都会让检查失败；
- 新代码必须使用唯一 code，或在评审后显式更新基线。

用法：
  python3 scripts/error_code_unique_check.py            # 检查
  python3 scripts/error_code_unique_check.py --update   # 更新基线（需评审）
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
from collections import defaultdict

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
MGMTD = os.path.join(ROOT, "mgmtd")
BASELINE = os.path.join(ROOT, "scripts", "error_code_baseline.json")
PAT = re.compile(r'errBody\(\s*(\d{5})\s*,\s*("(?:[^"\\]|\\.)*"|`[^`]*`)')


def scan() -> dict[str, list[str]]:
    code_msg: dict[str, set[str]] = defaultdict(set)
    for dirpath, _, files in os.walk(MGMTD):
        for fn in files:
            if not fn.endswith(".go") or fn.endswith("_test.go"):
                continue
            path = os.path.join(dirpath, fn)
            text = open(path, encoding="utf-8", errors="replace").read()
            for m in PAT.finditer(text):
                code = m.group(1)
                msg = m.group(2).strip('"`')
                code_msg[code].add(msg)
    return {c: sorted(msgs) for c, msgs in code_msg.items() if len(msgs) > 1}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--update", action="store_true")
    args = ap.parse_args()

    conflicts = scan()
    if args.update:
        with open(BASELINE, "w", encoding="utf-8") as f:
            json.dump(conflicts, f, ensure_ascii=False, indent=2, sort_keys=True)
            f.write("\n")
        print(f"baseline updated: {len(conflicts)} legacy conflicts")
        return 0

    baseline = {}
    if os.path.exists(BASELINE):
        baseline = json.load(open(BASELINE, encoding="utf-8"))

    new = {c: msgs for c, msgs in conflicts.items() if c not in baseline}
    changed = {c: msgs for c, msgs in conflicts.items() if c in baseline and msgs != baseline[c]}
    fixed = {c: msgs for c, msgs in baseline.items() if c not in conflicts}

    if new or changed:
        print(f"FAIL: new={len(new)} changed={len(changed)} (legacy baseline={len(baseline)})")
        for c, msgs in sorted(new.items()):
            print(f"  NEW {c}: {msgs}")
        for c, msgs in sorted(changed.items()):
            print(f"  CHANGED {c}: {msgs} (baseline {baseline[c]})")
        return 1

    print(f"ok: no new error-code conflicts (legacy baseline={len(baseline)}, fixed={len(fixed)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
