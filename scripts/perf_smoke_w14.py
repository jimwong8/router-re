#!/usr/bin/env python3
# w14-perf-smoke 测量主体：仅 Python 标准库，不装新包。
# 用法: perf_smoke_w14.py <BASE_URL> <TOKEN> <OUT_JSON>
# 规模克制：登录 50 + ssids 3 档×100 + health 200 = 550 请求（< 2000）
import http.client
import json
import math
import sys
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import urlsplit

BASE, TOKEN, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
_u = urlsplit(BASE)
HOST, PORT = _u.hostname or "127.0.0.1", _u.port or 80

_tls = threading.local()


def conn():
    c = getattr(_tls, "c", None)
    if c is None:
        c = http.client.HTTPConnection(HOST, PORT, timeout=10)
        _tls.c = c
    return c


def req(method, path, body=None, auth=True):
    """单请求：返回 (耗时ms, 是否200, 状态码/0)。连接按线程复用（keep-alive）。"""
    t0 = time.perf_counter()
    try:
        headers = {}
        if auth:
            headers["Authorization"] = f"Bearer {TOKEN}"
        payload = None
        if body is not None:
            payload = json.dumps(body)
            headers["Content-Type"] = "application/json"
        c = conn()
        c.request(method, path, body=payload, headers=headers)
        r = c.getresponse()
        r.read()
        ms = (time.perf_counter() - t0) * 1000
        return ms, (r.status == 200), r.status
    except Exception:
        try:
            conn().close()
        except Exception:
            pass
        _tls.c = None
        return (time.perf_counter() - t0) * 1000, False, 0


def pct(sorted_ms, p):
    if not sorted_ms:
        return 0.0
    idx = max(0, math.ceil(p / 100 * len(sorted_ms)) - 1)
    return round(sorted_ms[idx], 2)


def summarize(samples):
    ok = [ms for ms, good, _ in samples if good]
    errs = len(samples) - len(ok)
    s = sorted(ok)
    return {
        "n": len(samples),
        "ok": len(ok),
        "errors": errs,
        "err_rate_pct": round(errs / len(samples) * 100, 2) if samples else 0.0,
        "p50_ms": pct(s, 50),
        "p95_ms": pct(s, 95),
        "mean_ms": round(sum(ok) / len(ok), 2) if ok else 0.0,
    }


res = {}

# 1) 登录延迟：顺序 50 次（各自独立会话，临时实例无登录限流——已核 server.go:967 无 rate/lock 分支）
t0 = time.perf_counter()
samples = [req("POST", "/api/v1/auth/login",
               {"username": "admin", "password": "admin123"}, auth=False)
           for _ in range(50)]
res["login_seq50"] = summarize(samples)
res["login_seq50"]["wall_s"] = round(time.perf_counter() - t0, 2)

# 2) GET /api/v1/wireless/ssids 在 1/10/50 并发下的 p50/p95 与错误率（每档 100 请求）
for conc in (1, 10, 50):
    t0 = time.perf_counter()
    with ThreadPoolExecutor(max_workers=conc) as ex:
        futs = [ex.submit(req, "GET", "/api/v1/wireless/ssids") for _ in range(100)]
        samples = [f.result() for f in futs]
    key = f"ssids_c{conc}"
    res[key] = summarize(samples)
    res[key]["wall_s"] = round(time.perf_counter() - t0, 2)

# 3) /api/v1/health 顺序连打 200 次：只数错误
t0 = time.perf_counter()
samples = [req("GET", "/api/v1/health") for _ in range(200)]
res["health_seq200"] = summarize(samples)
res["health_seq200"]["wall_s"] = round(time.perf_counter() - t0, 2)

with open(OUT, "w") as f:
    json.dump(res, f, indent=1, ensure_ascii=False)

print(json.dumps(res, indent=1, ensure_ascii=False))
