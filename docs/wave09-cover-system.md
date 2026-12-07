# w9-cover-system — system 组端点覆盖脚本

任务 id：w9-cover-system
脚本：`scripts/system_coverage_e2e.sh`（自起实例端口 9397，临时配置）

## 主控接管说明

原派发工人（p4，另有 pQ 重领双跑）在本任务耗时逾 70 分钟仍无脚本落盘，主控打断其 turn 并接管编写本脚本，先手动探针确认全部 19 端点的真实响应形状与错误码，再据实写断言并实跑。双跑工人已通知停止，任务由主控结算。

## 覆盖结果

- GET 组 8/8：disks（`"disks"`）、files（200 或 11220 存储根不可用的环境分支）、info（hostname）、kernel-params（bbr）、processes（top）、services（units）、time（config）、timezones。
- POST 组 11 端点 / 13 检查：reboot 空 body 守卫 10528 + confirm:false 门禁 10487；disks/format 不存在设备 11206、mount 11202、partition 空守卫、umount 挂载点越界 11204；files/kernel-params/time/upgrade 空 body 守卫；processes/kill 不存在 pid 仍先过 confirm 门禁 10401；services/action 非法 action 10382 + 不存在单元 applied:false（真实 systemctl 错误）。
- 合计：通过 21 / 共 21（SKIP 0，FAIL 0），主控实跑确认。

## 安全红线（脚本内建）

- 全程**从未发送 confirm:true**；reboot / kill 只断言门禁拒绝分支。
- 磁盘类只用不存在设备 `/dev/w9probe-nonexistent`，format/mount 在设备存在性校验处即被拒（11206/11202），不触碰任何真实磁盘。
- upgrade 只测空 body 守卫，不发任何升级参数。
- services/action 只用不存在单元与非法 action，不启停任何真实服务。

## 结论

system 组 19 端点全部有真实 HTTP 行为断言（含守卫/门禁分支），高危端点的确认门禁经实测有效（reboot 10487、kill 10401、空 body 10528 前置拦截）。未改 Go 代码。
