# w12-final-audit — 全量覆盖复审与前端清单（主控复算版）

任务 id：w12-final-audit（原工人自报落盘但报告不存在，主控按其方法复算接管）

## 复现方法

- 路由枚举：`grep '"(GET|POST|PUT|DELETE|PATCH) /' mgmtd/internal/server/*.go`（非 _test），method+path 去重。
- 覆盖判定：路由 path（去 `{param}` 段后）在 `scripts/*.sh`、`scripts/*.py`、`mgmtd/**/*_test.go` 全文中的子串命中。
- 口径与 12-08 基线（docs/audit-20261208-coverage.md）一致。

## 结果

- 注册路由总数：**564**（12-08 基线 542，第九~十二波新增 22 条：wireless/clients、portal sms/wechat 三端点、ac 六端点、scan、mesh 三端点、ac/token 两端点等）。
- 子串法未覆盖：24 条，其中 **9 条是误报**（内容为 errBody 错误字符串如 `POST /acl/rules must carry at least one rule`，非真实路由），另有 tools/capture 两条实为 misc 脚本已覆盖（字面 id 形式，方法学伪影）。
- **真实未覆盖约 13 条**：docker 6（containers/{id}/detail|logs|stats、containers/{id}/exec、networks/{id}/remove、volumes/{id}/remove）、logs/categories、objects/groups/usage、route/current、multiwan/probe、radius/test、tasks/{id}/cancel、users/{username}/password。
- 覆盖率口径：真实路由 555 条中未覆盖 13 条 → **约 97.7%**（12-08 基线为未覆盖 131 条 / 75.8%）。按约束 SKIP 的真实下发分支（tunnel/ipsec apply、dpi 真实下发、ipsec/apply 等）已在各覆盖脚本中以守卫断言+SKIP 形式计入覆盖。

## 前端清单

- web/src/views 共 91 个页面，router/index.ts 共 88 条 path。
- 无 SPA 路由的页面 2 个：AuthPortal（终端认证页由 Go portal 服务直接渲染，不走 SPA，属预期）、CloudConsole（无路由引用，疑似遗留页面，建议后续确认去留）。
- 本波新增页面均已接路由：Ac.vue、Mesh.vue；Wireless.vue 新增扫描区调用 /wireless/scan。

## 遗留与建议优先级

1. docker 6 条（detail/logs/stats/exec/remove 类）：多为真实下发/删除型，建议在隔离实例补守卫+SKIP 口径脚本（P2）。
2. users/{username}/password、tasks/{id}/cancel：变更型单点，建议补一条覆盖（P2）。
3. CloudConsole 页面去留确认（P3）。
4. multiwan/probe、radius/test 为探测型，可在有真实设备时补活体（P3）。

## 结论

端点覆盖缺口已从 131 收敛到约 13 条真实未覆盖（均为可延后项），项目主体功能面闭环；剩余工作以硬件环境活体（无线扫描/漫游/Mesh 真设备）与上述 P2/P3 项为主。
