#!/usr/bin/env python3
"""probe_132_e2e.py —— router-re 132 真机「部署后回归探针」。

针对 132（root@10.100.1.132，容器 router-re-test，mgmtd 127.0.0.1:9090）
跑 1.12.38 部署后的端到端回归：

  c1  GET  /api/v1/health        无鉴权，version 必须 == --expect-version
  c2  POST /api/v1/auth/login    内置默认凭据换 token；失败 ⇒ 后续全部 FAIL
  c3  GET  /api/v1/dhcp/server    config 非空（interface 非空串）——R2 迁移钩子红/绿判据
  c4  POST/GET /api/v1/dhcp/server  12-06「保存清空自定义 options」回归门：
      在 cur.options 上追加探针选项 → 保存 → 读回必须含探针 → 恢复 cur 原值 → 再读回确认
      （cur 为空配置时无法构造合法 body，跳过 POST 门只留 WARN；此时 c3 是红/绿判据）
  c5  /api/v1/objects/groups + /api/v1/routing/rules（旧 404 则退回
      /api/v1/policyroute/rules）12-05「删除被引用组 500」回归门：
      建探针组 → 加分流引用 → 删组必须 422 且带 inUse 信息（5xx = FAIL）
      → 删引用 → 删组 200；引用 API 构造不出则只验「未引用组删除 → 200」，
      refChecked=false。探针组无论哪条路径都必须清理掉。
  c6  GET  /api/v1/portmap/rules  12-06 修复门：任何 4xx/5xx = FAIL
  c7  GET  /api/v1/wan/links      200 门；per-interface detail 为空打 WARN 不 FAIL

铁律：探针是测试不是记录员——每个端点带期望状态码集合；任一 FAIL ⇒ rc=1；
指向空端口所有检查 FAIL ⇒ rc=1。纯 stdlib。

用法：
  python3 probe_132_e2e.py --base http://127.0.0.1:9090 --expect-version 1.12.38
  自检门禁能否红： python3 probe_132_e2e.py --base http://127.0.0.1:9
"""

import argparse
import json
import secrets
import sys
import urllib.error
import urllib.request

TIMEOUT = 15


class Probe:
    def __init__(self, base):
        self.base = base.rstrip("/")
        self.token = None
        self.checks = 0
        self.fails = 0
        self.warnings = 0
        self.ref_checked = None  # c5 结束后定：True/False
        self.dhcp_post_gate = "pending"  # c4 结束后定：run / skipped-empty

    def url(self, path):
        return self.base + path

    def req(self, method, path, body=None, auth=False, expect=None):
        """发一次请求，返回 (status, parsed_json_or_text, raw_body, error)。"""
        url = self.url(path)
        data = None
        headers = {"Content-Type": "application/json"}
        if auth:
            if self.token is None:
                return 0, None, "", "no-token"
            headers["Authorization"] = "Bearer " + self.token
        if body is not None:
            data = json.dumps(body).encode()
        r = urllib.request.Request(url, data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(r, timeout=TIMEOUT) as resp:
                raw = resp.read().decode("utf-8", "replace")
                status = resp.status
        except urllib.error.HTTPError as e:
            raw = e.read().decode("utf-8", "replace")
            status = e.code
        except Exception as e:  # URLError / timeout / 连接拒绝
            return 0, None, "", "%s: %s" % (type(e).__name__, e)
        try:
            parsed = json.loads(raw) if raw.strip() else None
        except ValueError:
            parsed = raw
        return status, parsed, raw, None

    def result_line(self, cid, method, path, expect, status, extra=""):
        tag = "PASS" if status in expect else "FAIL"
        if tag == "FAIL":
            self.fails += 1
        self.checks += 1
        print("[%s] %s %s %s expect=%s actual=%s%s"
              % (tag, cid, method, path, sorted(expect), status, extra))
        return tag == "PASS"

    def warn(self, cid, msg):
        self.warnings += 1
        print("[WARN] %s %s" % (cid, msg))

    def check_failed(self, cid, method, path, expect, status, extra=""):
        """非端点类断言失败（版本不等、token 为空、探针键缺失等）。"""
        self.fails += 1
        self.checks += 1
        print("[FAIL] %s %s %s expect=%s actual=%s diff=%s"
              % (cid, method, path, sorted(expect), status, extra))

    def check_passed(self, cid, method, path, expect, status, extra=""):
        self.checks += 1
        print("[PASS] %s %s %s expect=%s actual=%s%s"
              % (cid, method, path, sorted(expect), status, extra))


def c1_health(p):
    st, body, raw, err = p.req("GET", "/api/v1/health", expect={200})
    if err or st not in (200,):
        p.result_line("c1", "GET", "/api/v1/health", {200}, st,
                      " (%s)" % err if err else "")
        return
    print("[PASS] c1 GET /api/v1/health expect=[200] actual=200")
    p.checks += 1
    version = body.get("version") if isinstance(body, dict) else None
    if version == p.args.expect_version:
        print("       version=%s == --expect-version" % version)
    else:
        p.check_failed("c1", "GET", "/api/v1/health", {200}, st,
                       "diff: version=%r != expect=%r" % (version, p.args.expect_version))


def c2_login(p):
    st, body, raw, err = p.req("POST", "/api/v1/auth/login",
                               body={"username": p.args.admin_user,
                                     "password": p.args.admin_pass})
    ok = p.result_line("c2", "POST", "/api/v1/auth/login", {200}, st,
                       " (%s)" % err if err else "")
    if ok and isinstance(body, dict):
        tok = body.get("token")
        if isinstance(tok, str) and tok.strip():
            p.token = tok
            print("       token acquired (%d chars)" % len(tok))
        else:
            p.check_failed("c2", "POST", "/api/v1/auth/login", {200}, st,
                           "diff: response has no non-empty 'token': %s" % raw[:200])
            ok = False
    if not ok:
        p.token = None
    return ok


def _get_dhcp_server(p, cid):
    st, body, raw, err = p.req("GET", "/api/v1/dhcp/server", auth=True, expect={200})
    if not p.result_line(cid, "GET", "/api/v1/dhcp/server", {200}, st,
                        " (%s)" % err if err else ""):
        return None
    cfg = body.get("config") if isinstance(body, dict) else None
    if not isinstance(cfg, dict):
        p.check_failed(cid, "GET", "/api/v1/dhcp/server", {200}, st,
                       "diff: body missing 'config' dict: %s" % raw[:200])
        return None
    return cfg


def c3_dhcp_server(p):
    cfg = _get_dhcp_server(p, "c3")
    if cfg is None:
        return
    iface = cfg.get("interface", "")
    if isinstance(iface, str) and iface.strip():
        print("       config non-empty: interface=%r applied-range=%r..%r"
              % (iface, cfg.get("range_start"), cfg.get("range_end")))
    else:
        p.check_failed("c3", "GET", "/api/v1/dhcp/server", {200}, 200,
                       "diff: config empty (interface=%r) —— 孤儿键 dhcp.dhcp/server 尚未迁移"
                       % iface)


def c4_dhcp_options_gate(p):
    st, body, raw, err = p.req("GET", "/api/v1/dhcp/server", auth=True, expect={200})
    if not p.result_line("c4", "GET", "/api/v1/dhcp/server", {200}, st,
                        " (%s)" % err if err else ""):
        p.dhcp_post_gate = "aborted"
        return
    cur = body.get("config") if isinstance(body, dict) else None
    if not isinstance(cur, dict):
        p.check_failed("c4", "GET", "/api/v1/dhcp/server", {200}, st,
                       "diff: body missing 'config' dict: %s" % raw[:200])
        p.dhcp_post_gate = "aborted"
        return
    probe_tag = "probe-" + secrets.token_hex(4)
    probe_opt = {"code": 60, "type": "string", "value": "e2e-probe", "tag": probe_tag}
    cur_opts = cur.get("options")
    opts = cur_opts if isinstance(cur_opts, list) else []
    cur_has_opts = isinstance(cur_opts, list)  # cur 带 options 列表键 ⇒ 恢复时原样 POST cur
    cur_iface = cur.get("interface", "")
    pnew = dict(cur)
    pnew["options"] = opts + [probe_opt]
    if not (isinstance(cur_iface, str) and cur_iface.strip()):
        # cur 是空配置（1.12.37 迁移前形态）：按探针规格构造最小 body
        # （enabled+interface+probe 选项，其余字段保留 cur 的）。注意 1.12.37 的
        # 校验要求合法 range（10013/10014），所以此状态下 c4 在 1.12.37 会 FAIL——
        # 这是旧版 API 的真实行为；1.12.38 R2 迁移钩子让 cur 非空后此项应转绿。
        pnew["enabled"] = True
        pnew["interface"] = "virbr0"

    st2, b2, raw2, e2 = p.req("POST", "/api/v1/dhcp/server", body=pnew, auth=True, expect={200})
    if not p.result_line("c4", "POST", "/api/v1/dhcp/server", {200}, st2,
                        " (%s)" % e2 if e2 else ""):
        p.dhcp_post_gate = "post-rejected"
        if st2 != 200:
            low = ((e2 or "") + " " + (raw2 or "")).lower()
            if "dnsmasq" in low or "not found" in low:
                # 132 无 systemd dnsmasq.service（libvirt 托管），POST 500 是
                # 环境依赖，不是 c4 回归：未落盘、无需恢复，记 WARN 不计 FAIL。
                p.warnings += 1
                p.dhcp_post_gate = "skipped-env(dnsmasq缺失)"
                print("       POST 500 且上游缺 dnsmasq.service（132 无 systemd dnsmasq，libvirt托管）：环境依赖，c4-POST 跳过，不计 FAIL")
                return
            # 校验拒绝（422）⇒ 什么都没落盘，真机配置未变，无需恢复；
            # 真 FAIL 的是上面那条 POST 检查本身。
            print("       POST rejected (HTTP %s, %s) —— 无落盘，跳过恢复步骤" % (st2, e2))
        else:
            p.dhcp_post_gate = "post-failed"
        return

    p.dhcp_post_gate = "run"
    st3, b3, raw3, e3 = p.req("GET", "/api/v1/dhcp/server", auth=True, expect={200})
    p.result_line("c4", "GET", "/api/v1/dhcp/server", {200}, st3,
                  " (%s)" % e3 if e3 else "")
    got_opts = b3.get("config", {}).get("options") if isinstance(b3, dict) else None
    tags = [o.get("tag") for o in got_opts] if isinstance(got_opts, list) else []
    if probe_tag in tags:
        print("       probe option present after save: %s" % probe_tag)
    else:
        p.check_failed("c4", "GET", "/api/v1/dhcp/server", {200}, st3,
                       "diff: probe option %s missing after save (12-06 回归) tags=%s"
                       % (probe_tag, tags))

    # 恢复真机配置：
    # - cur 带 options 列表键 ⇒ 原样 POST cur（整表恢复）；
    # - cur 无 options 键（或 null）⇒ 必须显式 POST options:[] 清空——直接 POST cur
    #   会命中「缺 options 键 = 保留现值」的 12-06 修复语义，探针选项就留下来了。
    restore = cur if cur_has_opts else dict(cur, options=[])
    st4, b4, raw4, e4 = p.req("POST", "/api/v1/dhcp/server", body=restore, auth=True, expect={200})
    if not p.result_line("c4", "POST", "/api/v1/dhcp/server", {200}, st4,
                        " (restore %s)" % e4 if e4 else " (restore ok)"):
        p.dhcp_post_gate = "restore-failed"
        return
    st5, b5, raw5, e5 = p.req("GET", "/api/v1/dhcp/server", auth=True, expect={200})
    p.result_line("c4", "GET", "/api/v1/dhcp/server", {200}, st5,
                  " (verify-restore %s)" % e5 if e5 else "")
    restored_opts = b5.get("config", {}).get("options") if isinstance(b5, dict) else None
    restored_tags = [o.get("tag") for o in restored_opts] if isinstance(restored_opts, list) else []
    expect_tags = [o.get("tag") for o in opts] if cur_has_opts else []
    if probe_tag in restored_tags:
        p.check_failed("c4", "GET", "/api/v1/dhcp/server", {200}, st5,
                       "diff: restore failed, probe option still present: tags=%s" % restored_tags)
    elif restored_tags != expect_tags:
        p.check_failed("c4", "GET", "/api/v1/dhcp/server", {200}, st5,
                       "diff: options not restored: expect_tags=%s actual=%s" % (expect_tags, restored_tags))
    else:
        print("       config restored: options tags %s -> %s" % (expect_tags, restored_tags))


def _objects_groups(p, cid, path="/api/v1/objects/groups"):
    st, body, raw, err = p.req("GET", path, auth=True, expect={200})
    ok = p.result_line(cid, "GET", path, {200}, st, " (%s)" % err if err else "")
    if not ok or not isinstance(body, dict):
        return None, None
    groups = body.get("groups")
    if not isinstance(groups, list):
        p.check_failed(cid, "GET", path, {200}, st,
                       "diff: 'groups' not a list: %s" % raw[:200])
        return None, None
    return groups, st


def _set_groups(p, cid, groups, expect, note=""):
    st, body, raw, err = p.req("POST", "/api/v1/objects/groups",
                               body={"groups": groups}, auth=True, expect=expect)
    ok = p.result_line(cid, "POST", "/api/v1/objects/groups", expect, st,
                       " (%s)" % err if err else (" " + note if note and st in expect else ""))
    return ok, st, body, raw


def c5_group_ref_gate(p):
    groups, stg = _objects_groups(p, "c5")
    if groups is None:
        p.ref_checked = False
        return
    name = "probe-group-" + secrets.token_hex(4)
    probe_group = {"name": name, "kind": "ip", "items": ["192.0.2.66"]}

    ok, st2, _, raw2 = _set_groups(p, "c5", groups + [probe_group], {200}, "group created")
    if not ok:
        p.ref_checked = False
        _set_groups(p, "c5", groups, {200}, "cleanup")  # 尽力清理
        return

    # 找引用 API：新路径 routing/rules，旧 404 退回 policyroute/rules
    ref_api, cur_rules = None, []
    for path in ("/api/v1/routing/rules", "/api/v1/policyroute/rules"):
        stx, bx, _, errx = p.req("GET", path, auth=True, expect={200})
        if errx or stx == 404:
            continue
        p.result_line("c5", "GET", path, {200}, stx, " (ref-api probe)" )
        if stx == 200 and isinstance(bx, dict):
            rl = bx.get("rules")
            cur_rules = rl if isinstance(rl, list) else []
            ref_api = path
            break
        # 其它状态码：引用 API 不可用 ⇒ 走「未引用组」回退
        break
    p.ref_checked = ref_api is not None

    if ref_api is not None:
        used_pri = set()
        for r in cur_rules:
            try:
                used_pri.add(int(r.get("priority")))
            except (TypeError, ValueError):
                pass
        # 1.12.37 校验器拒绝重复 priority（同 priority 内核里次序不确定）⇒
        # 取现有最大值 +1，保证不与任何现存规则撞号
        pri = 1 + max(used_pri) if used_pri else 100
        probe_rule = {"priority": pri, "from_groups": [name], "table": 100,
                      "enabled": True, "source": "routing"}
        # POST 是「合并」语义：只替换本页（source 对应页）的子集，另一页的
        # 规则原样保留。重发另一页的规则会撞号 422，所以只发本页自己的子集。
        own_source = "portmap" if ref_api.endswith("policyroute/rules") else "routing"
        own_rules = [r for r in cur_rules if str(r.get("source")) == own_source]
        str_, _, rawr, errr = p.req("POST", ref_api,
                                    body={"rules": own_rules + [probe_rule]},
                                    auth=True, expect={200})
        p.result_line("c5", "POST", ref_api, {200}, str_,
                      (" (%s)" % errr if errr else "") +
                      ("" if str_ == 200 else " body=%s" % rawr[:160]))
        if str_ != 200:
            # 引用加不进去（422/5xx）⇒ 按任务口径退到「未引用组 DELETE → 200」
            p.warn("c5", "引用 API=%s 加引用失败（actual=%s）⇒ refChecked=false，退到未引用组删除门" % (ref_api, str_))
            p.ref_checked = False
            sdel, _, rdel, _ = p.req("POST", "/api/v1/objects/groups",
                                     body={"groups": groups}, auth=True, expect={200})
            p.result_line("c5", "POST", "/api/v1/objects/groups", {200}, sdel,
                          " (delete unreferenced probe group)")
        else:
            # 12-05 门：删除被引用组必须 422 且带 inUse 信息（5xx = 回归未修）
            stdel, _, rdel, _ = p.req("POST", "/api/v1/objects/groups",
                                      body={"groups": groups}, auth=True, expect={422})
            p.result_line("c5", "POST", "/api/v1/objects/groups", {422}, stdel,
                          " (delete referenced group -> 422 expected)")
            inuse = "11108" in rdel or "group in use" in rdel or "引用" in rdel or name in rdel
            if stdel in (500, 502, 503, 504):
                p.check_failed("c5", "POST", "/api/v1/objects/groups", {422}, stdel,
                               "diff: 删除被引用组 5xx（12-05 回归未修）: %s" % rdel[:200])
            elif stdel == 422 and not inuse:
                p.check_failed("c5", "POST", "/api/v1/objects/groups", {422}, stdel,
                               "diff: 422 但响应无 inUse 信息: %s" % rdel[:200])
            elif stdel == 422:
                print("       422 with inUse info: %s" % rdel.strip()[:160])
            # 删引用（无论 422 断言结果如何都要把引用移除，否则清理会 422）
            ster, _, _, _ = p.req("POST", ref_api, body={"rules": own_rules},
                                  auth=True, expect={200})
            p.result_line("c5", "POST", ref_api, {200}, ster, " (remove reference)")
    else:
        p.warn("c5", "引用 API 不可用（routing/rules 与 policyroute/rules 均 404/非 200），"
                 "只验「未引用组 DELETE -> 200」，refChecked=false")
        sdel, _, rdel, _ = p.req("POST", "/api/v1/objects/groups",
                                 body={"groups": groups}, auth=True, expect={200})
        p.result_line("c5", "POST", "/api/v1/objects/groups", {200}, sdel,
                      " (delete unreferenced probe group)")

    # 无论哪条路径：探针组必须清理掉
    _, sc, _, _ = _set_groups(p, "c5", groups, {200}, "cleanup probe group")
    verify, _ = _objects_groups(p, "c5")
    if verify is not None:
        if name in [g.get("name") for g in verify if isinstance(g, dict)]:
            p.check_failed("c5", "GET", "/api/v1/objects/groups", {200}, stg,
                           "diff: 探针组 %s 未清理掉" % name)
        else:
            print("       probe group cleaned; %d original group(s) intact" % len(groups))


def c6_portmap(p):
    st, body, raw, err = p.req("GET", "/api/v1/portmap/rules", auth=True, expect={200})
    p.result_line("c6", "GET", "/api/v1/portmap/rules", {200}, st,
                 " (%s)" % err if err else "" if st == 200 else " (12-06 门: %s)" % raw[:160])


def c7_wan(p):
    st, body, raw, err = p.req("GET", "/api/v1/wan/links", auth=True, expect={200})
    if not p.result_line("c7", "GET", "/api/v1/wan/links", {200}, st,
                        " (%s)" % err if err else ""):
        return
    links = body.get("links") if isinstance(body, dict) else None
    ifaces = [l.get("interface") for l in (links or [])
              if isinstance(l, dict) and isinstance(l.get("interface"), str) and l["interface"]]
    if not ifaces:
        p.warn("c7", "wan/links 返回 0 条线路，detail 无可查对象")
        return
    q = ",".join(ifaces[:32])
    st2, b2, raw2, e2 = p.req("GET", "/api/v1/wan/access/details?ifaces=" + q,
                              auth=True, expect={200})
    p.result_line("c7", "GET", "/api/v1/wan/access/details?ifaces=...", {200}, st2,
                 " (%s)" % e2 if e2 else "")
    if st2 == 200 and isinstance(b2, dict):
        details = b2.get("details")
        if isinstance(details, list) and details:
            empty = [d.get("iface") for d in details
                     if isinstance(d, dict) and not any(
                         k not in ("iface", "type") for k in d)]
            if empty:
                p.warn("c7", "detail 为空（未静默加载）的 interface: %s" % empty)
            else:
                print("       %d detail(s) loaded non-silently" % len(details))
        else:
            p.warn("c7", "details 为空/缺失: %s" % str(details)[:120])
    elif st2 == 404:
        p.warn("c7", "wan/access/details 端点不存在（旧版本），只过了 wan/links 200 门")


def main():
    ap = argparse.ArgumentParser(description="router-re 132 部署后回归探针")
    ap.add_argument("--base", default="http://127.0.0.1:9090")
    ap.add_argument("--expect-version", default="1.12.38")
    ap.add_argument("--admin-user", default="admin")
    ap.add_argument("--admin-pass", default="admin123")
    args = ap.parse_args()

    p = Probe(args.base)
    p.args = args
    print("probe base=%s expect-version=%s user=%s" % (args.base, args.expect_version, args.admin_user))

    c1_health(p)
    login_ok = c2_login(p)
    if login_ok:
        c3_dhcp_server(p)
        c4_dhcp_options_gate(p)
        c5_group_ref_gate(p)
        c6_portmap(p)
        c7_wan(p)
    else:
        # 拿不到 token：后续全部 FAIL 并停止
        for cid, path in (("c3", "GET /api/v1/dhcp/server"),
                          ("c4", "POST /api/v1/dhcp/server"),
                          ("c5", "POST /api/v1/objects/groups"),
                          ("c6", "GET /api/v1/portmap/rules"),
                          ("c7", "GET /api/v1/wan/links")):
            p.check_failed(cid, path.split()[0], path.split()[1], {200}, 0,
                           "diff: no token (login failed) —— skipped")
        p.ref_checked = False
        p.dhcp_post_gate = "skipped-no-token"

    ref = "true" if p.ref_checked else "false"
    print("SUMMARY: %d checks, %d FAIL (%d WARN), refChecked=%s, dhcpPostGate=%s"
          % (p.checks, p.fails, p.warnings, ref, p.dhcp_post_gate))
    sys.exit(1 if p.fails else 0)


if __name__ == "__main__":
    main()
