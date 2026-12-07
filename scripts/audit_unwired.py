#!/usr/bin/env python3
"""Read-only audit of mgmtd/internal packages for unwired (unreferenced) exports."""
import argparse
import json
import os
import re
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MGMTD = ROOT / "mgmtd"
INTERNAL = MGMTD / "internal"

EXCLUDE_PKGS = {"server"}
FUNC_RE = re.compile(r"^func\s+([A-Z]\w*)")
TYPE_RE = re.compile(r"^type\s+([A-Z]\w*)")


def is_excluded_name(name: str) -> bool:
    if name.startswith("Err"):
        return True
    if name in ("init", "main"):
        return True
    if name.endswith("Test") or "_test" in name:
        return True
    return False


def collect_files():
    out = []
    for dirpath, _, names in os.walk(MGMTD):
        for n in names:
            if not n.endswith(".go") or n.endswith("_test.go"):
                continue
            p = Path(dirpath) / n
            try:
                content = p.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            out.append((str(p.relative_to(ROOT)), content))
    return out


def main():
    t0 = time.time()
    ap = argparse.ArgumentParser()
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()

    files = collect_files()

    packages = sorted(
        d for d in os.listdir(INTERNAL)
        if (INTERNAL / d).is_dir() and d not in EXCLUDE_PKGS
    )

    pkg_symbols = {}  # pkg -> {name: set(relpaths)}
    for pkg in packages:
        pdir = INTERNAL / pkg
        syms = {}
        for dirpath, _, names in os.walk(pdir):
            for n in names:
                if not n.endswith(".go") or n.endswith("_test.go"):
                    continue
                fp = Path(dirpath) / n
                rel = str(fp.relative_to(ROOT))
                try:
                    lines = fp.read_text(encoding="utf-8", errors="replace").splitlines()
                except OSError:
                    continue
                for line in lines:
                    for rx in (FUNC_RE, TYPE_RE):
                        m = rx.match(line)
                        if m:
                            name = m.group(1)
                            if is_excluded_name(name):
                                continue
                            syms.setdefault(name, set()).add(rel)
        if syms:
            pkg_symbols[pkg] = syms

    results = {}
    for pkg, syms in pkg_symbols.items():
        unwired = []
        any_ref = False
        for name, def_files in syms.items():
            cnt = 0
            for rel, content in files:
                if rel in def_files:
                    continue
                cnt += content.count(name)
            if cnt > 0:
                any_ref = True
            else:
                unwired.append(name)
        results[pkg] = {
            "symbol_count": len(syms),
            "unwired_symbols": sorted(unwired),
            "any_ref": any_ref,
        }

    whole_unwired = sorted(
        (pkg for pkg, r in results.items() if not r["any_ref"]),
    )
    symbol_unwired_pkgs = sorted(
        (pkg for pkg, r in results.items() if r["any_ref"] and r["unwired_symbols"]),
    )

    elapsed = time.time() - t0

    if args.json:
        out = {
            "whole_unwired": [
                {"package": p, "symbol_count": results[p]["symbol_count"],
                 "unwired_count": len(results[p]["unwired_symbols"])}
                for p in whole_unwired
            ],
            "symbol_unwired": [
                {"package": p, "symbols": results[p]["unwired_symbols"][:10],
                 "total": len(results[p]["unwired_symbols"])}
                for p in symbol_unwired_pkgs
            ],
            "elapsed_sec": round(elapsed, 3),
        }
        print(json.dumps(out, ensure_ascii=False, indent=2))
        return

    print("# mgmtd/internal 未接线审计")
    print()
    print(f"扫描包数: {len(results)}  整包未接线: {len(whole_unwired)}  "
          f"符号未接线包数: {len(symbol_unwired_pkgs)}  耗时: {elapsed:.2f}s")
    print()
    print("## 整包未接线")
    print()
    print("| 包 | 导出符号数 | 未接线符号数 |")
    print("|---|---:|---:|")
    for p in whole_unwired:
        r = results[p]
        print(f"| {p} | {r['symbol_count']} | {len(r['unwired_symbols'])} |")
    print()
    print("## 符号未接线")
    print()
    for p in symbol_unwired_pkgs:
        r = results[p]
        syms = r["unwired_symbols"][:10]
        print(f"### {p}（{len(r['unwired_symbols'])} 个，列前 {len(syms)} 个）")
        for s in syms:
            print(f"- {s}")
        print()


if __name__ == "__main__":
    main()
