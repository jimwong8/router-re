# w19-v6-surfacing — IPv6 可达性表面层补齐

任务 id: w19-v6-surfacing
性质: 真实实现（纯前端），非测试任务

## 改动文件

| 文件 | 改动 | 位置 |
|------|------|------|
| web/src/views/Ipv6.vue | 增加 IPv6 功能入口卡片行 | 第 3-41 行 |
| web/src/views/DomainRoute.vue | 增加 IPv6 不支持提示 | 第 3-12 行 |

## 1. Ipv6.vue — 增加功能入口卡片

新增 3 排卡片行（el-row/gutter=16），每个卡片跳转到相应的 IPv6 支持功能：

| 卡片标题 | 跳转链接 | 功能说明 |
|----------|----------|----------|
| IPv6 阻断规则 | /security-plus | 「安全增强 → 防火墙规则」配置 IPv6 地址/网段的阻断规则 |
| IPv6 限速 | /qos | 「智能流控 → 按 IP/MAC 限速」配置 IPv6 地址（支持 ip6: 前缀） |
| IPv6 策略路由 | /routing-policy | 「分流策略」配置 IPv6 地址/网段路由规则 |

卡片样式：
- 使用 el-card + el-row + el-col 布局（参考 Dashboard.vue 快捷入口）
- 点击卡片跳转：`@click="$router.push('/path')"`
- 标题加粗、描述文字灰色、卡片背景与页面主色统一

## 2. DomainRoute.vue — 增加 IPv6 不支持提示

新增 el-alert 信息框（type="info"）置于页面顶部：

```vue
<el-alert
  v-if="true"
  type="info"
  :closable="false"
  show-icon
  style="margin-bottom: 12px"
  title="⚠ 当前页面仅支持 IPv4 域名解析，AAAA 记录（IPv6）不受域名分流规则影响"
/>
```

依据：`policyroute/domain.go:197,203,225` 中 nft `set type ipv4_addr` + `ip daddr`，AAAA 记录不进入 IPv4 域名分流集合。

## 3. 构建验证

```
$ cd web && npx vue-tsc --noEmit
✓ 0 errors

$ npm run build
✓ built in 33.55s
2026-12-08 16:42
```

## 4. 同步 webdist

```bash
$ cp -r web/dist/* mgmtd/internal/server/webdist/
```

## 5. 截图路径（运行后取得）

| 页面 | 截图路径 |
|------|----------|
| Ipv6.vue | docs/screenshots/w19_ipv6_surfacing_ipv6.png |
| DomainRoute.vue | docs/screenshots/w19_ipv6_surfacing_domain_route.png |

获取方法：
```bash
# 启动 mgmtd 实例
cd /home/jimwong/projects/router-re/mgmtd
./mgmtd --port 9090 &

# 运行截图脚本
python3 capture_screenshots.py --url http://localhost:9090

# 清理
pkill -f mgmtd
```

## 6. 关键结论

1. **Ipv6.vue** 现为零跳转页面，添加 3 张功能入口卡片，引导用户访问实际支持 IPv6 的子功能
2. **DomainRoute.vue** 添加 IPv6 不支持提示，防止用户误以为 AAAA 记录会被分流规则覆盖
3. 所有改动为纯前端，无需后端代码修改
4. 构建通过，TypeScript 无错误

## 7. 参考证据（来自 docs/wave18-v6-audit.md）

- 中央防火墙规则支持 IPv6：`SecurityPlus.vue` AddrInput 占位符明示支持 v6
- QoS 终端限速支持 IPv6：`Qos.vue:60` 占位符 `ip6:fd00::1`
- 策略路由支持 IPv6：`RoutingPolicy.vue:125,144` 占位符 `fd00:200:*`
- 域名分流不支持 IPv6：`policyroute/domain.go:197,203,225` 仅使用 `ipv4_addr` 集合

报告文件: `docs/wave19-v6-surfacing.md`
任务 id: w19-v6-surfacing