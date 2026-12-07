#!/usr/bin/env python3
"""Full visual audit of router-re frontend routes."""
import os, re, json, time, base64, urllib.request, urllib.error, sys
from pathlib import Path

BASE = os.environ.get("BASE", "http://127.0.0.1:4173").rstrip("/")
OUT = Path("/tmp/visaud")
OUT.mkdir(parents=True, exist_ok=True)
DOCS = Path("/home/jimwong/projects/router-re/docs/visual-audit-full-2026-12-07.md")

# 1. prerequisite
try:
    urllib.request.urlopen(BASE, timeout=5).read()
except Exception as e:
    print("先起 mgmtd(9090)+vite preview(4173)")
    print(f"BASE {BASE} 不可达: {e}")
    sys.exit(2)

# 2. extract routes
router_text = Path("/home/jimwong/projects/router-re/web/src/router/index.ts").read_text()
paths = []
for m in re.finditer(r"path:\s*['\"]([^'\"]+)['\"]", router_text):
    p = m.group(1)
    if p == "/login":
        continue
    if ":" in p:
        continue
    if "cloud" in p.lower():
        continue
    if p not in paths:
        paths.append(p)

# 3. login
login_data = json.dumps({"username": "admin", "password": "admin123"}).encode()
req = urllib.request.Request(BASE + "/api/v1/auth/login", data=login_data, headers={"Content-Type": "application/json"})
with urllib.request.urlopen(req, timeout=10) as resp:
    token = json.loads(resp.read()).get("token", "")

# 4. playwright
from playwright.sync_api import sync_playwright

console_errors = {}
body_len = {}
elem_counts = {}
screens = {}
keywords_found = {}
visual_results = {}

def tailored_question(route):
    low = route.lower()
    if any(k in low for k in ["config", "settings", "edit", "add", "new", "form"]):
        return "页面是否包含输入框与保存按钮？是否有明显空白/重叠/缺失？"
    return "页面是否包含表格与数据区？是否有明显空白/重叠/缺失？"

def slice_image(path):
    from PIL import Image
    img = Image.open(path)
    w, h = img.size
    if h <= 1080:
        return [path]
    out = []
    for i in range(0, h, 1000):
        box = (0, i, w, min(i+1000, h))
        crop = img.crop(box)
        sp = str(OUT / (Path(path).stem + f"_slice{i}.png"))
        crop.save(sp)
        out.append(sp)
    return out

def vision_call(img_path, question):
    with open(img_path, "rb") as f:
        b64 = base64.b64encode(f.read()).decode()
    payload = {
        "model": "nvidia/nemotron-3.5-super-vl:free",
        "messages": [{"role": "user", "content": [
            {"type": "text", "text": question + " 只输出 JSON: {\"pass\":bool,\"blank\":bool,\"overlap\":bool,\"missing\":str,\"note\":str}"},
            {"type": "image_url", "image_url": {"url": "data:image/png;base64," + b64}},
        ]}],
        "max_tokens": 6000,  # 推理型视觉模型（nemotron super-vl）思考吃预算，300 会出现空正文→判定失效
    }
    data = json.dumps(payload).encode()
    r = urllib.request.Request("http://10.100.1.17:8085/v1/chat/completions", data=data, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(r, timeout=120) as resp:
            content = json.loads(resp.read())["choices"][0]["message"]["content"]
    except Exception as e:
        return {"pass": None, "blank": None, "overlap": None, "missing": "", "note": f"vision call failed: {e}"}
    m = re.search(r"\{.*\}", content, re.S)
    if m:
        try:
            return json.loads(m.group(0))
        except Exception:
            pass
    return {"pass": None, "blank": None, "overlap": None, "missing": "", "note": content[:200]}

PROG = Path("/tmp/visaud/progress.json")
progress = {}
if PROG.exists():
    try:
        progress = json.loads(PROG.read_text())
    except Exception:
        progress = {}

with sync_playwright() as pw:
    browser = pw.chromium.launch(headless=True)
    context = browser.new_context(viewport={"width": 1280, "height": 800})
    page = context.new_page()
    _console = []
    page.on("console", lambda msg: _console.append(msg.text) if msg.type == "error" else None)
    page.goto(BASE)
    page.evaluate(f"localStorage.setItem('router_token', '{token}')")
    import os as _os
    _max = int(_os.environ.get("MAX_ROUTES", "0"))
    _count = 0
    for route in paths:
        if _max and _count >= _max:
            break
        if route in progress:
            # restore
            body_len[route] = progress[route]["body"]
            elem_counts[route] = tuple(progress[route]["elem"])
            console_errors[route] = progress[route]["console"]
            keywords_found[route] = progress[route]["kw"]
            screens[route] = progress[route]["screen"]
            visual_results[route] = progress[route]["visual"]
            print(f"SKIP (done) {route}")
            continue
        _count += 1
        _console.clear()
        errs = []
        pass
        try:
            page.goto(BASE + route, wait_until="networkidle", timeout=30000)
            page.wait_for_timeout(2500)
        except Exception as e:
            _console.append(f"goto failed: {e}")
        text = page.inner_text("body") if False else page.locator("body").inner_text()
        body_len[route] = len(text)
        cards = page.locator(".el-card").count()
        tables = page.locator(".el-table").count()
        buttons = page.locator("button").count()
        elem_counts[route] = (cards, tables, buttons)
        kw = [k for k in ["加载失败", "500", "404", "未就绪"] if k in text]
        keywords_found[route] = kw
        slug = route.strip("/").replace("/", "_")
        if not slug:
            slug = "root"
        spath = str(OUT / (slug + ".png"))
        page.screenshot(path=spath, full_page=True)
        screens[route] = spath
        console_errors[route] = list(_console)
        # vision
        q = tailored_question(route)
        slices = slice_image(spath)
        vrs = [vision_call(s, q) for s in slices]
        # pass 三态：全 True→True；任一明确 False→False；有调用失败/解析失败→None(记 SKIP/ERR)
        _passes = [v.get("pass") for v in vrs]
        if any(p is False for p in _passes):
            _pass = False
        elif all(p is True for p in _passes):
            _pass = True
        else:
            _pass = None
        vr = {
            "pass": _pass,
            "blank": any(v.get("blank") is True for v in vrs),
            "overlap": any(v.get("overlap") is True for v in vrs),
            "missing": " | ".join(v.get("missing","") for v in vrs if v.get("missing")),
            "note": " | ".join(v.get("note","") for v in vrs if v.get("note")),
        }
        visual_results[route] = vr
        progress[route] = {
            "body": body_len[route],
            "elem": list(elem_counts[route]),
            "console": console_errors[route],
            "kw": keywords_found[route],
            "screen": screens[route],
            "visual": visual_results[route],
        }
        PROG.write_text(json.dumps(progress))
        print(f"{route}: body={body_len[route]} cards={cards} tables={tables} btns={buttons} console={len(_console)} visual={vr.get('pass')}", flush=True)
    browser.close()

# 5. write doc
lines = []
lines.append("# 全页面视觉审计 2026-12-07")
lines.append("")
lines.append(f"BASE={BASE}，路由总数 {len(paths)}")
lines.append("")
lines.append("| 路由 | 正文长度 | 元素数(card/table/btn) | 控制台错误数 | 视觉判定 | 备注 |")
lines.append("|------|----------|------------------------|--------------|----------|------|")
issues = []
for route in paths:
    cards, tables, buttons = elem_counts[route]
    vr = visual_results[route]
    verdict = "PASS" if vr.get("pass") is True else ("FAIL" if vr.get("pass") is False else "SKIP/ERR")
    note = vr.get("note", "")
    if vr.get("blank"):
        note = "BLANK " + note
        issues.append((route, "blank"))
    if vr.get("overlap"):
        note = "OVERLAP " + note
        issues.append((route, "overlap"))
    if keywords_found[route]:
        note = "keywords:" + ",".join(keywords_found[route]) + " " + note
    if console_errors[route]:
        note = f"console errors: {len(console_errors[route])} " + note
    lines.append(f"| {route} | {body_len[route]} | {cards}/{tables}/{buttons} | {len(console_errors[route])} | {verdict} | {note.strip()} |")

lines.append("")
lines.append("## 发现的问题")
if issues:
    for route, kind in issues:
        lines.append(f"- {route}: {kind}")
else:
    lines.append("无 blank/overlap 问题。")

lines.append("")
lines.append("## 复现命令")
lines.append("```bash")
lines.append("BASE=http://127.0.0.1:4173 PYTHONPATH='' /usr/bin/python3 scripts/full_visual_audit.py")
lines.append("```")
lines.append("")
lines.append("## 说明")
lines.append("判定来自真实运行的视觉模型返回；控制台错误与元素计数来自 Playwright。")

DOCS.write_text("\n".join(lines))
print(f"done routes={len(paths)} issues={len(issues)}")
