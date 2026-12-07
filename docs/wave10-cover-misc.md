# wave10-cover-misc — mgmtd misc 8 组端点 e2e 覆盖报告

任务 ID：w10-cover-misc
实例：127.0.0.1:9405（临时二进制 /home/jimwong/.hermes/cache/scratch/tmp.EwvXPApTnn/mgmtd，脚本启动，脚本结束即通过 trap 销毁；不碰生产端口 9090）
构建：CGO_ENABLED=1 go build -o /home/jimwong/.hermes/cache/scratch/tmp.EwvXPApTnn/mgmtd ./cmd/mgmtd（rc=0 才继续）
凭据：会话密钥与管理员口令运行期随机生成，仅注入本进程与子进程环境，未写入任何提交文件；日志与响应体敏感字段（code/password/token）已脱敏。

## 结论

总计：**PASS 51 / 51**（FAIL 0，SKIP 0）

| 组 | 端点数 | 检查数 | PASS | FAIL | SKIP |
|---|---|---|---|---|---|
| services | 4 | 6 | 6 | 0 | 0 |
| arp | 3 | 5 | 5 | 0 | 0 |
| appid | 4 | 5 | 5 | 0 | 0 |
| vms | 3 | 3 | 3 | 0 | 0 |
| tools | 7 | 9 | 9 | 0 | 0 |
| tasks | 4 | 6 | 6 | 0 | 0 |
| dns | 6 | 8 | 8 | 0 | 0 |
| voucher | 6 | 9 | 9 | 0 | 0 |

## 逐条实测结果

```text
PASS                                           → HTTP 200 [svc-status] | body={"services":[{"name":"ssh","enabled":true,"running":true},{"name":"telnet","enabled":false,"running":false},{"name":"ftp
PASS                                           → HTTP 200 [filesvc-get-ftp] | body={"conf":"# 由 mgmtd 生成，请勿手工编辑\nlisten=NO\nlisten_port=21\nanonymous_enable=NO\nlocal_enable=YES\nloca
PASS                                           → HTTP 422 [filesvc-get-unknown-kind] | body={"code":"*REDACTED*","detail":"只支持 ftp / samba / http","message":"unknown kind"}
PASS                                           → HTTP 422 [filesvc-post-unknown-kind] | body={"code":"*REDACTED*","detail":"只支持 ftp / samba / http","message":"unknown kind"}
PASS                                           → HTTP 400 [switch-invalid-json] | body={"code":"*REDACTED*","detail":"invalid character 'n' looking for beginning of object key string","message":"invalid JSON
PASS                                           → HTTP 422 [switch-unknown-service] | body={"code":"*REDACTED*","detail":"service must be one of: ssh, telnet, ftp, dnsmasq","message":"unknown service"}
PASS                                           → HTTP 200 [arp-list] | body={"bindings":[{"iface":"vgh204001802","ip":"10.250.21.2","mac":"46:0f:59:bc:ce:5f","state":"REACHABLE","bound":false},{"i
PASS                                           → HTTP 400 [arp-bind-bad-json] | body={"code":"*REDACTED*","detail":"invalid character 'n' looking for beginning of object key string","message":"invalid body
PASS                                           → HTTP 422 [arp-bind-empty] | body={"code":"*REDACTED*","detail":"bindings 数组不能为空","message":"empty bindings"}
PASS                                           → HTTP 422 [arp-bind-invalid-mac] | body={"failed":1,"ok":0,"results":[{"iface":"lo","ip":"203.0.113.77","mac":"zz:zz","ok":false,"error":"MAC \"zz:zz\" 格式�
PASS                                           → HTTP 422 [arp-unbind-missing] | body={"failed":1,"ok":0,"results":[{"iface":"lo","ip":"203.0.113.77","ok":false,"error":"ip neigh del: /usr/bin/ip neigh del 
PASS                                           → HTTP 200 [appid-stats] | body={"loaded":true,"note":"特征库只做「域名/SNI -\u003e 应用」映射。库为空时所有流量都会显示未识
PASS                                           → HTTP 200 [appid-categories] | body={"apps":[],"categories":[],"version":""}
PASS                                           → HTTP 422 [appid-lookup-missing-host] | body={"code":"*REDACTED*","detail":"请提供 host 参数，例如 ?host=www.bilibili.com","message":"host required"}
PASS                                           → HTTP 200 [appid-lookup-host-not-found] | body={"host":"www.baidu.com","matched":false,"normalized":"www.baidu.com"}
PASS                                           → HTTP 422 [appid-import-no-files] | body={"code":"*REDACTED*","detail":"没有解析到任何数据文件（每个文件一组，文件名即应用名）","messa
PASS                                           → HTTP 200 [vms-list] | body={"capability":{"has_device":true,"device_writable":true,"has_qemu":true,"qemu_binary":"/usr/bin/qemu-system-aarch64","ha
PASS                                           → HTTP 422 [vms-create-kvm-unavailable] | body={"code":"*REDACTED*","detail":"KVM 设备可用，但未安装 libvirt（virsh），无法管理虚机","message":"kvm u
PASS                                           → HTTP 422 [vms-action-kvm-unavailable] | body={"code":"*REDACTED*","detail":"KVM 设备可用，但未安装 libvirt（virsh），无法管理虚机","message":"kvm u
PASS                                           → HTTP 422 [subnet-missing-cidr] | body={"code":"*REDACTED*","detail":"cidr query param required","message":"missing cidr"}
PASS                                           → HTTP 200 [iperf-status] | body={"host":"","port":0,"duration":0,"protocol":"","bandwidth_bps":0,"bytes":0,"retransmits":0,"lost_percent":0,"jitter_ms":
PASS                                           → HTTP 400 [iperf-run-invalid-json] | body={"code":"*REDACTED*","detail":"invalid character 'b' looking for beginning of object key string","message":"invalid JSON
PASS                                           → HTTP 422 [iperf-run-invalid-config] | body={"code":"*REDACTED*","detail":"host contains illegal characters","message":"invalid iperf config"}
PASS                                           → HTTP 200 [capture-status] | body={"captures":[],"count":0}
PASS                                           → HTTP 422 [capture-start-missing-iface] | body={"code":"*REDACTED*","detail":"interface is required","message":"missing interface"}
PASS                                           → HTTP 422 [capture-start-invalid-iface] | body={"code":"*REDACTED*","detail":"网卡名 \"zz;name\" 非法：只允许字母数字和 - _ . : 且不超过 32 字符","
PASS                                           → HTTP 404 [capture-download-missing] | body={"code":"*REDACTED*","detail":"no such capture id","message":"capture not found"}
PASS                                           → HTTP 404 [capture-stop-missing] | body={"code":"*REDACTED*","detail":"no such capture id","message":"capture not found"}
PASS                                           → HTTP 200 [tasks-list] | body={"tasks":[],"total":0}
PASS                                           → HTTP 202 [tasks-submit] | body={"id":"task-1","type":"sleep","params":{"seconds":30},"state":"pending","progress":0,"created_at":"2026-12-08T06:43:50.2
PASS                                           → HTTP 200 [tasks-get] | body={"id":"task-1","type":"sleep","params":{"seconds":30},"state":"running","progress":0,"created_at":"2026-12-08T06:43:50.2
PASS                                           → HTTP 200 [tasks-cancel-running] | body={"id":"task-1","type":"sleep","params":{"seconds":30},"state":"cancelled","progress":0,"created_at":"2026-12-08T06:43:50
PASS                                           → HTTP 404 [tasks-get-missing] | body={"code":"*REDACTED*","detail":"no task with id nope-such-id","message":"task not found"}
PASS                                           → HTTP 409 [tasks-cancel-missing] | body={"code":"*REDACTED*","detail":"task \"nope-such-id\" not found","message":"cancel failed"}
PASS                                           → HTTP 200 [dns-config-get] | body={"config":{"upstreams":null,"hosts":null,"cache_size":0,"domain_needed":false,"bogus_priv":false,"enabled":false,"force_
PASS                                           → HTTP 400 [dns-config-invalid-json] | body={"code":"*REDACTED*","detail":"invalid character 'b' looking for beginning of object key string","message":"invalid body
PASS                                           → HTTP 422 [dns-config-validation] | body={"code":"*REDACTED*","detail":"at least one upstream is required when enabled","message":"validation failed"}
PASS                                           → HTTP 200 [dns-status] | body={"cache_size":0,"conf_exists":true,"conf_path":"/etc/dnsmasq.d/router-re-dnsproxy.conf","enabled":false,"force_proxy":fa
PASS                                           → HTTP 404 [dns-resolve-empty-name] | body={"code":"*REDACTED*","detail":"name must not be empty","message":"resolve failed"}
PASS                                           → HTTP 200 [multiline-get] | body={"config":{"lines":null,"enabled":false},"rendered":""}
PASS                                           → HTTP 200 [multiline-post-stored] | body={"applied":false,"config":{"lines":[{"line":"wan1","interface":"ens18","servers":["114.114.114.114"],"domains":null,"ena
PASS                                           → HTTP 200 [multiline-readback] | body={"config":{"lines":[{"line":"wan1","interface":"ens18","servers":["114.114.114.114"],"domains":null,"enabled":true}],"en
PASS                                           → HTTP 200 [voucher-list-initial] | body={"count":0,"unused":0,"used":0,"vouchers":[]}
PASS                                           → HTTP 200 [voucher-generate] | body={"generated":2,"note":"卡密明文只返回这一次，请立即保存；之后查询只能看到打码版本","voucher
PASS                                           → HTTP 200 [voucher-list-after-generate] | body={"count":2,"unused":2,"used":0,"vouchers":[{"code":"*REDACTED*","password":"*REDACTED*","minutes":60,"traffic_mb":0,"dev
PASS                                           → HTTP 422 [voucher-redeem-wrong] | body={"code":"*REDACTED*","detail":"卡号或卡密错误","message":"核销失败"}
PASS                                           → HTTP 422 [voucher-url-bad-scheme] | body={"code":"*REDACTED*","detail":"baseURL must use http or https scheme, got \"ftp\"","message":"invalid voucher url"}
PASS                                           → HTTP 422 [voucher-batch-validate-invalid] | body={"code":"*REDACTED*","detail":"invalid code \"ab\": must match [A-Za-z0-9_-]{4,64}","message":"invalid codes"}
PASS                                           → HTTP 200 [voucher-delete-code1] | body={"remaining":1,"removed":1}
PASS                                           → HTTP 200 [voucher-delete-code2] | body={"remaining":0,"removed":1}
PASS                                           → HTTP 200 [voucher-list-after-delete] | body={"count":0,"unused":0,"used":0,"vouchers":[]}
```

## 跳过项与原因

无跳过。全部 8 组 37 条注册端点均有对应守候/校验分支或闭环实测；
以下变更型分支**仅测门禁，未执行真实下发**：
- services/{name}：只测未知服务名 10505 与非法 JSON 10506，未切换 ssh/telnet/ftp/dnsmasq 启停
- services/filesvc/{kind}：只测未知 kind 11308/11300，未写入 /etc/{vsftpd,samba,lighttpd} 配置
- dns/config：只测非法体 10130 与校验失败 10131，未持久化、未重启 dnsmasq
- dns/multiline：apply=false，仅进内存存储，未写 /etc/dnsmasq.d/rr-multiline.conf
- arp/bindings POST/DELETE：只用不存在的测试网段（203.0.113.77）与非法 MAC，未执行 ip neigh replace/del
- tools/capture/start：只用非法接口名，未启动 tcpdump；download/stop 用不存在 id
- tools/iperf/run：只用非法主机名，未发起拨号
- vms：本宿主机无 virsh/libvirtd，create/action 走 11600/11604 门禁，未下发任何 libvirt 命令
- tasks：提交 sleep 30s 任务后立即取消，未留下残留任务
- voucher：生成的 2 张卡密全部在测期内删除，列表回退 count=0，无残留卡密

## 脚本说明
- 脚本入口：scripts/cover-misc_e2e.sh，运行方式：`bash scripts/cover-misc_e2e.sh`
- 失败非零退出；`bash -n` 语法检查通过；尾部无 heredoc 残行。
