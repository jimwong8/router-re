# wave10 w10-cover-plugins 覆盖报告

**任务 id**: w10-cover-plugins  
**脚本**: scripts/cover_plugins_e2e.sh（端口 9404，临时 mgmtd 实例）  
**执行时间**: 2026-12-08 05:18:46 CST  
**约束**: 未修改 mgmtd 任何 Go 代码（含 server.go），未 git commit；破坏性/下发类端点只测校验与门禁分支。

## 枚举与覆盖

| 组 | 脚本实测通过 / 用例数 | 备注 |
|---|---|---|
| plugins | 8 / 8 | 4 条路由全命中（列表/动作/log/version） |
| htb | 38 / 38 | 17 条路由全命中（usable-rate/root/config GET|POST/apply/smart-apply/class-stats/class-stats-diff/smart-plan/cleanup/POST|GET|PUT|DELETE htb/limit-rules/show/report） |
| dpi | 25 / 25 | 15 条路由全命中（rules GET|POST/marks GET|POST/classify/flows/apps/tracker-stats/classify-payload/mark-rules GET|POST/engine-status/engine/flow-stats/analyze-pcap） |
| **合计** | **71 / 71** | SKIP 6，FAIL 0 |

## 跳过的真实变更路径与原因

- plugins 真实 start/stop/disable：会拉起或停止现场系统服务，临时实例只测 unknown-plugin(11501/11507/11508)、unknown-action(11506)、非法 JSON(11500)。
- htb confirm=true 下发 / cleanup confirm=true：tc 会重建宿主机出口 qdisc 与整形树，按约束不 confirm；已测 dry-run、lo 接口拦截(10187/10190)、配置校验(10593)、classes 缺省(10182)、elapsed 校验(13502)。
- htb smart-plan 成功规划依赖 /proc/net/arp 的真实终端；无终端时合法返回 11017，脚本对两条分支都做了断言；smart-apply 在无存档时返回 11018。
- dpi rules/marks/mark-rules 有效规则会写 nft inet router_dpi 并可能联动 tc；只测非法规则(10043)、缺 app_ports(10054)、端口越界(10055)。
- dpi engine enabled=true 会启动 nfqueue 消费者并下发队列规则；只测 confirm 门禁(10602) 与配置校验(10603)。
- dpi/analyze-pcap 成功解析需真实 pcap 样本；空 body 被通用空体守卫 10528 先拦（handler 内 12001 不可达），非法格式走 12002；两条均已断言。

## 实测结果

```
plugins: 8 / 8
htb: 38 / 38
dpi: 25 / 25
PASS 71 / TOTAL 71 | SKIP 6 | FAIL 0
```

## 主控复核注记（2026-12-08）

主控复跑：通过 71/71（SKIP 6，FAIL 0），与报告一致；6 项 SKIP 均为真实下发类端点按约束只测守卫分支，理由成立。
