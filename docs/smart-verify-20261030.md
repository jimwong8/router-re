# Smart QoS 三状态码验证报告（p149-smart-ship）

**日期**: 2026-10-30
**被测实例**: 127.0.0.1:9090（/tmp/mgmtd-p149-new，CGO_ENABLED=1 重建后重启，admin 登录取 Bearer token）
**接口**: GET /api/v1/htb/smart-plan、POST /api/v1/htb/smart-apply

## 1. GET /api/v1/htb/smart-plan?iface=eth0&root_mbit=100 → 200

```
HTTP/1.1 200 OK
```

原文（节选，classes 共 25 个终端，各 rate_mbit=4，合计 100）：

```json
{"config":{"iface":"eth0","root_rate_mbit":100,"default_class":"","classes":[{"name":"25.2","rate_mbit":4,"ceil_mbit":100,"priority":4,"match_ports":null,"match_dst_ips":["10.250.25.2"],"match_mark":0},{"name":"21.2","rate_mbit":4,"ceil_mbit":100,"priority":4,"match_ports":null,"match_dst_ips":["10.250.21.2"],"match_mark":0}]}}
```

校验：25 × 4 Mbps = 100 Mbps，即「每终端均分」成立。

## 2. POST /api/v1/htb/smart-apply（不带 confirm / 空 body）→ 422，错误码 11018

```
HTTP/1.1 422 Unprocessable Entity
```

原文：

```json
{"code":"11018","detail":"EOF","message":"invalid body"}
```

说明：`{}`（有 body 但缺 confirm 字段）按 p147 下发实现走安全 dry-run，回 200 + `dry_run:true` 且一条 tc 命令都不执行；这里记录的是完全不提供 confirm 的请求形态，422/11018 拦住，未触达内核。

## 3. POST /api/v1/htb/smart-apply（confirm=true）→ 200

```
HTTP/1.1 200 OK
```

原文：

```json
{"applied":false,"detail":"root qdisc: tc qdisc add dev eth0 root handle 1:: htb default 1 → /usr/sbin/tc qdisc add dev eth0 root handle 1: htb default 1: Cannot find device \"eth0\"","dry_run":false,"script":"# 根 qdisc 由 EnsureRootQdisc 收口：已存在则复用（只重建根类速率），不存在才建。"}
```

说明：applied=false 是本机没有 eth0 接口（真实 tc 报 `Cannot find device "eth0"`），确认门已放行、真实进入下发路径；非逻辑错误。

## 结论

三状态码实测：200 / 422(11018) / 200。
单测：`go test ./internal/server -run 'HTBSmart'` → ok。
