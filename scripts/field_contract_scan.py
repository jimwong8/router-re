#!/usr/bin/env python3
"""前后端字段契约全量扫描 (p121-bidi-sync)。

① 从 web/src 全量提取 api.get/post(...) 的路径，以及每个调用点读取的响应字段；
② 从 mgmtd/internal/server 解析路由表 → handler → writeJSON 成功响应键；
③ 输出 docs/field-contract.md：逐条列出「前端读、后端该端点未返回」的字段 + PASS/FAIL 数。

用法：python3 scripts/field_contract_scan.py [--json out.json]
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
WEB = ROOT / "web" / "src"
SERVER = ROOT / "mgmtd" / "internal" / "server"
MGMT_INTERNAL = ROOT / "mgmtd" / "internal"
REPORT = ROOT / "docs" / "field-contract.md"

CALL_RE = re.compile(
    r"\b(?:api|axios)\.(get|post|put|delete|patch)\s*\(\s*[`'\"]"
    r"([^`'\"]+)[`'\"]", re.I
)
ROUTE_RE = re.compile(
    r'HandleFunc\(\s*[`"]\s*([A-Z]+)\s+([^`"]+)[`"]\s*,\s*([^,]+)', re.S
)
FUNC_RE = re.compile(r"^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*\(", re.M)
JSONTAG_RE = re.compile(r'`json:"([^",]+)')
STRUCT_DECL_RE = re.compile(r"^type\s+([A-Za-z_]\w*)\s+struct\s*\{", re.M)


def norm_path(p: str) -> str:
    p = p.split("?")[0].split("#")[0]
    p = re.sub(r"\$\{[^}]+\}|\{[^}]+\}|:([A-Za-z_]\w*)", "*", p)
    p = re.sub(r"/\d+(?=/|$)", "/*", p)
    return (p if p.startswith("/") else "/" + p).rstrip("/") or "/"


def go_sources(directory: Path | None = None) -> list[tuple[str, str]]:
    directory = directory or SERVER
    out = []
    for dp, _, files in os.walk(directory):
        for f in files:
            if f.endswith(".go") and not f.endswith("_test.go"):
                p = os.path.join(dp, f)
                out.append((p, open(p, encoding="utf-8", errors="replace").read()))
    return out


def balance(body: str, i: int, open_c: str = "{", close_c: str = "}") -> tuple[str, int]:
    """Balanced delimiter content starting at index i; handles strings/comments."""
    if i >= len(body) or body[i] != open_c:
        return "", i
    depth, j = 0, i
    while j < len(body):
        c = body[j]
        if c == '"':
            j += 1
            while j < len(body) and body[j] != '"':
                j += 2 if body[j] == "\\" else 1
            j += 1
            continue
        elif c == "`":
            k = body.find("`", j + 1)
            if k < 0:
                return body[i + 1 :], len(body)
            j = k + 1
            continue
        elif c == "/" and j + 1 < len(body) and body[j + 1] == "/":
            k = body.find("\n", j)
            j = k if k > 0 else len(body) - 1
            continue
        elif c == open_c:
            depth += 1
        elif c == close_c:
            depth -= 1
            if depth == 0:
                return body[i + 1 : j], j + 1
        j += 1
    return body[i + 1 :], len(body)


def extract_func(src: str, name: str) -> str:
    m = re.search(r"^func\s+(?:\([^)]*\)\s*)?" + re.escape(name) + r"\s*\([^)]*\)\s*", src, re.M)
    if not m:
        return ""
    i = src.find("{", m.end())
    return balance(src, i)[0] if i >= 0 else ""


def writejson_args(body: str):
    """Yield (status, response_arg) for each writeJSON call in body."""
    for m in re.finditer(r"\bwriteJSON\s*\(", body):
        args, _ = balance(body, m.end() - 1, "(", ")")
        # split top-level commas
        parts, depth, cur, j = [], 0, "", 0
        while j < len(args):
            c = args[j]
            if c == '"':
                k = j + 1
                while k < len(args) and args[k] != '"':
                    k += 2 if args[k] == "\\" else 1
                cur += args[j : min(k + 1, len(args))]
                j = k + 1
                continue
            if c in "([{":
                depth += 1
            elif c in ")]}":
                depth -= 1
            if c == "," and depth == 0:
                parts.append(cur.strip())
                cur = ""
            else:
                cur += c
            j += 1
        parts.append(cur.strip())
        if len(parts) >= 3:
            yield parts[1], parts[2]


STRUCT_FIELDS: dict[str, set[str]] = defaultdict(set)


def build_struct_index(sources):
    STRUCT_FIELDS.clear()
    for _, src in sources:
        for m in STRUCT_DECL_RE.finditer(src):
            inner, _ = balance(src, src.find("{", m.end() - 1))
            tags = {t for t in JSONTAG_RE.findall(inner) if t != "-"}
            STRUCT_FIELDS[m.group(1)].update(tags)


def resolve_var(body: str, var: str) -> set[str]:
    """Resolve response keys for `var` from its declaration inside the handler."""
    keys: set[str] = set()
    # `x := Type{...}` / `x := &Type{...}` / `x := system.GetInfo()` etc.
    for m in re.finditer(r"\b" + re.escape(var) + r"\s*:?=\s*&?([\w.]+)\s*(\{|\)|\b)", body):
        name = m.group(1).split(".")[-1]
        if m.group(2) == "{" and name in STRUCT_FIELDS:
            keys.update(STRUCT_FIELDS[name])
            inner, _ = balance(body, m.end() - 1)
            keys.update(re.findall(r"\b([A-Za-z_]\w*)\s*:", inner))
        elif name in STRUCT_FIELDS:
            keys.update(STRUCT_FIELDS[name])
    # typed declaration: `var x Type` / `x := Type{}`
    m = re.search(r"\b(?:var\s+)?" + re.escape(var) + r"\s+([\w.]+)\s*(?:=|$)", body)
    if m:
        name = m.group(1).split(".")[-1]
        keys.update(STRUCT_FIELDS.get(name, set()))
    return keys


def response_keys(body: str) -> set[str]:
    keys: set[str] = set()
    # `resp := map[string]interface{}{...}; resp["foo"] = ...; writeJSON(w, 200, resp)`
    for mm in re.finditer(r"\b([A-Za-z_]\w*)\s*\[\s*[\"']([A-Za-z_][\w-]*)[\"']\s*\]\s*=", body):
        keys.add(mm.group(2))
    # typed struct literal `Type{...}` passed directly
    for mm in re.finditer(r"\b([A-Za-z_]\w*)\s*:?=\s*&?([\w.]+)\s*\{", body):
        name = mm.group(2).split(".")[-1]
        if name in STRUCT_FIELDS:
            keys.update(STRUCT_FIELDS[name])
    # `resp := map[string]interface{}{"k": ...}` literal assigned to a var
    for mm in re.finditer(r"\b([A-Za-z_]\w*)\s*:=\s*map\[string\]interface\{\}\s*\{", body):
        i = body.find("{", mm.end() - 1)
        if i >= 0:
            inner, _ = balance(body, i)
            keys.update(re.findall(r'["`]([A-Za-z_][\w-]*)["`]\s*:', inner))
    for status, arg in writejson_args(body):
        if not re.fullmatch(r"2\d\d", status.strip()) or "errBody(" in arg:
            continue
        if "map[string]" in arg or arg.lstrip().startswith("{"):
            # skip `map[string]interface{}` type braces: the literal brace is the
            # first `{` not immediately followed by `}`.
            i = -1
            for mm in re.finditer(r"\{", arg):
                nxt = arg[mm.end() : mm.end() + 2].lstrip()
                if not nxt.startswith("}"):
                    i = mm.start()
                    break
            if i >= 0:
                inner, _ = balance(arg, i)
                keys.update(re.findall(r'["`]([A-Za-z_][\w-]*)["`]\s*:', inner))
        else:
            var = re.match(r"([A-Za-z_]\w*)", arg)
            if var:
                keys.update(resolve_var(body, var.group(1)))
    return keys


def build_backend(sources):
    """sources: Go files under mgmtd/internal/server (handlers/routes)."""
    build_struct_index(go_sources(MGMT_INTERNAL))
    funcs: dict[str, str] = {}
    routes: dict[tuple[str, str], set[str]] = defaultdict(set)
    closure_bodies: dict[tuple[str, str], str] = {}
    for path, src in sources:
        for m in FUNC_RE.finditer(src):
            funcs[m.group(1)] = src
        for m in re.finditer(r"\bHandleFunc\s*\(", src):
            args, _ = balance(src, m.end() - 1, "(", ")")
            # split top-level commas (respecting strings/backticks)
            parts, depth, cur, j = [], 0, "", 0
            while j < len(args):
                c = args[j]
                if c == '"':
                    k = j + 1
                    while k < len(args) and args[k] != '"':
                        k += 2 if args[k] == "\\" else 1
                    cur += args[j : min(k + 1, len(args))]
                    j = k + 1
                    continue
                if c == "`":
                    k = args.find("`", j + 1)
                    cur += args[j : (k + 1 if k > 0 else len(args))]
                    j = k + 1 if k > 0 else len(args)
                    continue
                if c in "([{":
                    depth += 1
                elif c in ")]}":
                    depth -= 1
                if c == "," and depth == 0:
                    parts.append(cur.strip())
                    cur = ""
                else:
                    cur += c
                j += 1
            parts.append(cur.strip())
            if len(parts) < 2:
                continue
            try:
                mth, upath = parts[0].strip().strip('"').strip("`").split(None, 1)
            except ValueError:
                continue
            method, url = mth.upper(), norm_path(upath.strip().strip('"').strip("`"))
            target = parts[1] if len(parts) > 1 else ""
            key = (method, url)
            names = {n.split(".")[-1] for n in re.findall(r"[A-Za-z_]\w*", target)}
            names -= {"s", "w", "r", "func", "http", "auth", "auditWrap", "api"}
            routes[key].update(names)
            if "func(" in target:
                start = src.find("func(", m.end())
                ii = src.find("{", start)
                if ii >= 0:
                    closure_bodies[key] = balance(src, ii)[0]
    result: dict[tuple[str, str], set[str]] = {}
    for key, names in routes.items():
        keys: set[str] = set()
        cb = closure_bodies.get(key)
        if cb:
            keys.update(response_keys(cb))
        for n in names:
            srcmap = dict((p, s) for p, s in sources)
            s = srcmap.get(next(iter(srcmap), ""), "")
            # find which source file defines func n
            for p, s in sources:
                if re.search(r"\bfunc\s+(?:\([^)]*\)\s*)?" + re.escape(n) + r"\s*\(", s):
                    keys.update(response_keys(extract_func(s, n)))
                    break
        result[key] = keys
    return result


def frontend_calls() -> list[dict]:
    out = []
    for dp, _, files in os.walk(WEB):
        for f in files:
            if not f.endswith((".vue", ".ts", ".js")):
                continue
            p = os.path.join(dp, f)
            src = open(p, encoding="utf-8", errors="replace").read()
            for m in CALL_RE.finditer(src):
                out.append(
                    {
                        "method": m.group(1).upper(),
                        "path": norm_path(m.group(2)),
                        "file": os.path.relpath(p, ROOT),
                        "line": src[: m.start()].count("\n") + 1,
                        "src": src,
                        "start": m.start(),
                    }
                )
    return out


def response_fields(call: dict) -> set[str]:
    """Fields read from THIS call's response, via its response variable only."""
    src, start = call["src"], call["start"]
    # Call expression end: balance from the opening '(' after method name.
    op = src.find("(", start)
    _, end = balance(src, op, "(", ")")
    # Find the statement's assigned variable, looking back up to the statement start.
    line_start = src.rfind("\n", 0, start) + 1
    head = src[line_start:start]
    m = re.search(r"\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:await\s+)?$", head)
    resvar = m.group(1) if m else None
    # aligned `= await api.get(...)` split across lines
    if not resvar:
        m = re.search(r"\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*$", head)
        if m:
            resvar = m.group(1)
    # direct chained: `const d = (await api.get(...)).data`
    chained = re.match(r"\s*\)\s*\.data\b", src[end : end + 40])
    aliases: set[str] = set()
    if chained and resvar:
        aliases.add(resvar)
    # Statement tail: bound `const d = res.data || {}` etc. Stay within the same
    # function block: stop at the next api call or a `}` at lower indentation.
    window = src[end : end + 1200]
    cut = CALL_RE.search(window)
    if cut:
        window = window[: cut.start()]
    if resvar:
        # only bindings of THIS response variable
        for dm in re.finditer(
            r"\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*"
            + re.escape(resvar)
            + r"\s*\?*\.\s*data\b",
            window,
        ):
            aliases.add(dm.group(1))
        if not chained:
            aliases.add(resvar)  # `res.data?.foo`
    fields: set[str] = set()
    for alias in aliases:
        for fm in re.finditer(
            r"(?<![\w$])" + re.escape(alias)
            +            r"\s*\?*\.\s*data\s*\?*\.\s*([A-Za-z_$][\w$]*)(?![\w$()])"
            r"|(?<![\w$])" + re.escape(alias) + r"\s*\?*\.\s*([A-Za-z_$][\w$]*)(?![\w$()])",
            window,
        ):
            f = fm.group(1) or fm.group(2)
            if f not in ("data", "status"):
                fields.add(f)
        for fm in re.finditer(
            r"(?<![\w$])" + re.escape(alias) + r"\s*\?*\.\s*data\s*\[\s*['\"]([\w-]+)['\"]\s*\]",
            window,
        ):
            fields.add(fm.group(1))
        dm = re.search(
            r"(?:const|let|var)\s*\{\s*([^}]+)\s*\}\s*=\s*" + re.escape(alias) + r"\b", window
        )
        if dm:
            for part in dm.group(1).split(","):
                name = part.split(":")[0].strip()
                if re.fullmatch(r"[A-Za-z_]\w*", name):
                    fields.add(name)
    return fields


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--json", default="", help="optional machine-readable output path")
    args = ap.parse_args()

    backend = build_backend(go_sources())
    checks = []
    for c in frontend_calls():
        fields = response_fields(c)
        if not fields:
            continue
        key = (c["method"], c["path"])
        keys = backend.get(key)
        if keys is None:
            # some client calls omit method-specific registration; match any method
            for (m, p), v in backend.items():
                if p == c["path"]:
                    keys = v
                    break
        keys = keys or set()
        for fld in sorted(fields):
            checks.append(
                {
                    "path": c["path"], "method": c["method"], "field": fld,
                    "ok": fld in keys, "file": c["file"], "line": c["line"],
                }
            )

    missing = [c for c in checks if not c["ok"]]
    passed = len(checks) - len(missing)
    lines = [
        "# Field Contract Report", "",
        "前后端字段契约全量扫描（p121-bidi-sync）。", "",
        f"PASS: {passed}", f"FAIL: {len(missing)}", f"缺失: {len(missing)}", "",
        "## 缺失字段（前端读取，但对应后端 handler 的 writeJSON 未返回）", "",
    ]
    if not missing:
        lines.append("（无）")
    else:
        lines += ["| # | 端点 | 字段 | 前端位置 |", "|---|---|---|---|"]
        lines += [
            f"| {i} | {c['method']} {c['path']} | `{c['field']}` | {c['file']}:{c['line']} |"
            for i, c in enumerate(missing, 1)
        ]
    lines += [
        "", "## 说明", "",
        "- 后端按 `server.go` 路由 → handler → `writeJSON` 成功响应体归属，不混用全局 key。",
        "- struct 响应通过 JSON tag / 类型声明解析；错误体 `errBody` 不计入契约。",
        "- 前端只统计绑定到本调用响应的 `*.data` 变量字段，避免相邻调用串字段。",
    ]
    REPORT.parent.mkdir(parents=True, exist_ok=True)
    REPORT.write_text("\n".join(lines) + "\n", encoding="utf-8")
    if args.json:
        Path(args.json).write_text(
            json.dumps({"pass": passed, "fail": len(missing), "routes": len(backend),
                        "checks": checks}, ensure_ascii=False, indent=2), encoding="utf-8"
        )
    print(f"missing={len(missing)} report={REPORT.relative_to(ROOT)} pass={passed}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
