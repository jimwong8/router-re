#!/usr/bin/env python3
"""API 输入模糊测试 + 边界值。

覆盖两层：
  * STRICT —— 本轮新增端点（p112-p115：tools/iperf、tools/capture、frp、tasks、
    ha、auth/sms、auth/wechat、webfilter/apply、acl/mac-filter、security/mac）。
    这些端点对畸形输入只允许 4xx（少数文档化的 401/409/503 配置态），
    出现 2xx 或 5xx 都算 FAIL。
  * LEGACY —— 早期 10 个端点，保留 8 类畸形输入做回归；2xx 记为 ACCEPTED
    （已知缺少严格校验），只有 5xx/栈泄露/XSS/连接失败算 FAIL。

断言核心：任何端点、任何畸形输入都不得出现 5xx、Go 栈、panic 或 XSS 反射。
"""
import json, time, urllib.request, urllib.error, urllib.parse
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DOC = ROOT / "docs" / "api-fuzz-test.md"
BASE = "http://127.0.0.1:9090"

# (path, primary_field, skip_empty_object)
STRICT = [
    ("/api/v1/tools/iperf/run", "host", False),
    ("/api/v1/tools/capture/start", "interface", False),
    ("/api/v1/frp/config", "server_addr", False),
    ("/api/v1/frp/apply", "server_addr", False),  # body 被忽略，期望 422（未配置）
    ("/api/v1/tasks", "params", False),           # 不用 type，避免把垃圾任务真的入队
    ("/api/v1/ha/config", "peer_url", True),      # {} 是合法的“清空配置”
    ("/api/v1/ha/sync", "peer_url", True),        # body 被忽略，未配置对端 → 400
    ("/api/v1/ha/import", "config", True),        # 无 X-HA-Secret → 401
    ("/api/v1/auth/sms/send", "phone", False),
    ("/api/v1/auth/sms/verify", "phone", False),
    ("/api/v1/auth/sms/config", "url", True),     # {} 是合法的“清空配置”
    ("/api/v1/auth/wechat/config", "appid", True),
    ("/api/v1/auth/wechat/login", "code", False),
    ("/api/v1/webfilter/apply", "rules", False),
    ("/api/v1/acl/mac-filter", "mode", False),
    ("/api/v1/security/mac", "mode", False),
]

LEGACY = [
    ("/api/v1/portal/authorize", "mac"),
    ("/api/v1/voucher/generate", "count"),
    ("/api/v1/ddns/records", "name"),
    ("/api/v1/linkcheck/targets", "host"),
    ("/api/v1/qos/limits", "name"),
    ("/api/v1/firewall/rules", "name"),
    ("/api/v1/nat/rules", "name"),
    ("/api/v1/policy/timeschedule", "name"),
    ("/api/v1/firmware/confirm", "hash"),
    ("/api/v1/acl/rules", "name"),
]

# 只读端点：GET 查询参数模糊 + 无副作用的 POST 可达性
REACH = [
    ("GET", "/api/v1/tools/iperf/status"),
    ("GET", "/api/v1/tools/capture/status"),
    ("POST", "/api/v1/tools/capture/fuzz-nonexistent/stop"),
    ("GET", "/api/v1/tools/capture/fuzz-nonexistent/download"),
    ("GET", "/api/v1/frp/config"),
    ("GET", "/api/v1/frp/status"),
    ("GET", "/api/v1/tasks"),
    ("GET", "/api/v1/tasks/fuzz-nonexistent"),
    ("POST", "/api/v1/tasks/fuzz-nonexistent/cancel"),
    ("GET", "/api/v1/ha/config"),
    ("GET", "/api/v1/ha/status"),
    ("GET", "/api/v1/auth/sms/config"),
    ("GET", "/api/v1/auth/wechat/config"),
    ("GET", "/api/v1/webfilter/apply-status"),
    ("GET", "/api/v1/acl/mac-filter"),
    ("GET", "/api/v1/security/mac"),
    ("POST", "/api/v1/frp/stop"),
]

STACK_MARKERS = ["goroutine", "runtime error", "panic"]


def login():
    req = urllib.request.Request(
        BASE + "/api/v1/auth/login",
        data=json.dumps({"username": "admin", "password": "admin123"}).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    return json.load(urllib.request.urlopen(req))["token"]


def cases(field, skip_empty=False):
    """8 类畸形 payload（bytes + content-type），字段名跟端点主参数对齐。"""
    out = []
    if not skip_empty:
        out.append(("empty_object", b"{}"))
    out.append(("spaces", b"   \t\n  "))
    out.append(("huge_1mb", b'{"' + field.encode() + b'":"' + b"A" * (1024 * 1024) + b'"}'))
    nested = "{" + '"a":' * 100 + '"x"' + "}" * 100
    out.append(("deep_nest", nested.encode()))
    out.append(("wrong_type", json.dumps({field: 12345}).encode()))
    out.append(("unicode_emoji", json.dumps({field: "测试🎉😀"}, ensure_ascii=False).encode()))
    out.append(("sql_injection", json.dumps({field: "' OR '1'='1", "value": "; DROP TABLE users;--"}).encode()))
    out.append(("control_chars", b'{"' + field.encode() + b'":"a\x00\x01\x02\x1f\x7f"}'))
    out.append(("array_body", b"[]"))
    return out


def request(method, path, token, body=None, query=""):
    url = BASE + path + query
    req = urllib.request.Request(url, data=body, method=method)
    req.add_header("Authorization", "Bearer " + token)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return r.status, r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode("utf-8", "replace")
    except Exception as e:  # 连接失败 / 超时
        return 0, str(e)


def judge(status, raw, strict):
    stack = any(m in raw for m in STACK_MARKERS)
    xss = "<script" in raw.lower()
    is4xx = 400 <= status < 500
    is2xx = 200 <= status < 300
    dangerous = status == 0 or status >= 500 or stack or xss
    if strict:
        ok = is4xx and not stack and not xss
        cls = "PASS" if ok else "FAIL"
    else:
        ok = not dangerous
        cls = "PASS" if ok else "FAIL"
        if is2xx and not dangerous:
            cls = "ACCEPTED"
    return {"status": status, "stack": stack, "xss": xss, "dangerous": dangerous,
            "strict4xx": is4xx, "ok": ok, "cls": cls, "snippet": raw[:120].replace("\n", " ")}


def main():
    token = login()
    results = []

    for path, field, skip_empty in STRICT:
        for name, body in cases(field, skip_empty):
            st, raw = request("POST", path, token, body)
            # sms/send：未配置网关时 503 是文档化行为（不是 500/崩溃）
            allowed_config = (path == "/api/v1/auth/sms/send" and st == 503)
            r = judge(st, raw, strict=not allowed_config)
            r.update({"ep": path, "case": name, "mode": "POST-strict"})
            results.append(r)

    for path, field in LEGACY:
        for name, body in cases(field):
            st, raw = request("POST", path, token, body)
            r = judge(st, raw, strict=False)
            r.update({"ep": path, "case": name, "mode": "POST-legacy"})
            results.append(r)

    queries = ["",
               "?limit=abc&offset=-1",
               "?x=" + urllib.parse.quote("测试🎉'; DROP TABLE users;--"),
               "?x=" + "A" * 4000]
    for method, path in REACH:
        for q in queries:
            st, raw = request(method, path, token, b"" if method == "POST" else None, q)
            r = judge(st, raw, strict=False)  # 只读端点 2xx 正常
            r.update({"ep": path, "case": (method + " " + (q[:24] or "no-query")), "mode": "REACH"})
            results.append(r)

    total = len(results)
    passed = sum(1 for r in results if r["cls"] == "PASS")
    accepted = sum(1 for r in results if r["cls"] == "ACCEPTED")
    failed = sum(1 for r in results if r["cls"] == "FAIL")
    status5xx = sum(1 for r in results if r["status"] >= 500)
    status500 = sum(1 for r in results if r["status"] == 500)
    status4xx = sum(1 for r in results if r["strict4xx"])
    status2xx = sum(1 for r in results if 200 <= r["status"] < 300)
    stack_leak = sum(1 for r in results if r["stack"])
    xss_leak = sum(1 for r in results if r["xss"])
    conn_fail = sum(1 for r in results if r["status"] == 0)
    strict_total = sum(1 for r in results if r["mode"] == "POST-strict")

    print(f"SUMMARY: total={total} strict={strict_total} PASS={passed} ACCEPTED={accepted} "
          f"FAIL={failed} 4xx={status4xx} 2xx={status2xx} 5xx={status5xx} 500={status500} "
          f"stack={stack_leak} xss={xss_leak} conn_fail={conn_fail}")

    lines = []
    lines.append("# API 输入模糊测试报告")
    lines.append("")
    lines.append(f"> 生成: {time.strftime('%Y-%m-%d %H:%M:%S')}")
    lines.append("")
    lines.append(f"- 用例总数: {total}（其中新增端点严格 4xx 断言 {strict_total} 条）")
    lines.append(f"- PASS: {passed}, ACCEPTED(2xx，仅 LEGACY/REACH): {accepted}, FAIL: {failed}")
    lines.append(f"- HTTP 4xx: {status4xx}, HTTP 2xx: {status2xx}, HTTP 5xx: {status5xx}, HTTP 500: {status500}, 连接失败: {conn_fail}")
    lines.append(f"- Go 栈泄露: {stack_leak}, XSS 反射: {xss_leak}")
    lines.append("")
    lines.append("## 覆盖端点")
    lines.append("")
    lines.append("- STRICT(POST, 只允许 4xx): " + ", ".join(p for p, _, _ in STRICT))
    lines.append("- REACH(GET/POST, 无 5xx): " + ", ".join(f"{m} {p}" for m, p in REACH))
    lines.append("- LEGACY(POST, 回归): " + ", ".join(p for p, _ in LEGACY))
    lines.append("")
    lines.append("| # | 模式 | 端点 | 畸形输入 | 状态 | 判定 | 栈 | XSS | 片段 |")
    lines.append("|---|------|------|----------|------|------|-----|-----|------|")
    for i, r in enumerate(results, 1):
        lines.append(f"| {i} | {r['mode']} | {r['ep']} | {r['case']} | {r['status']} | {r['cls']} | "
                     f"{'Y' if r['stack'] else '-'} | {'Y' if r['xss'] else '-'} | {r['snippet'][:80]} |")
    lines.append("")
    bads = [r for r in results if r["cls"] == "FAIL"]
    if bads:
        lines.append("## FAIL 详情")
        lines.append("")
        for r in bads:
            lines.append(f"### {r['mode']} {r['ep']} / {r['case']} (HTTP {r['status']})")
            lines.append("")
            lines.append("```")
            lines.append(r["snippet"])
            lines.append("```")
            lines.append("")
    lines.append("## 结论")
    lines.append("")
    if failed == 0 and status5xx == 0 and stack_leak == 0 and xss_leak == 0:
        lines.append(f"{total} 条用例无 5xx、无 500、无 Go 栈泄露、无 XSS 反射；"
                     f"新增端点 {strict_total} 条全部返回 4xx，LEGACY/REACH 有 {accepted} 条 2xx（既有宽容校验，非本轮回归）。")
    else:
        lines.append("存在 FAIL 用例，需排查（见上）。")
    lines.append("")
    DOC.parent.mkdir(parents=True, exist_ok=True)
    DOC.write_text("\n".join(lines))
    print(f"report: {DOC}")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
