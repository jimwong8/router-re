# 新页面视觉验收报告（2026-12-07）

真实浏览器（Playwright/Chromium 1440×916）+ 视觉模型（网关 nvidia/nemotron-3.5-super-vl:free）判定。
后端为本次构建的 mgmtd（127.0.0.1:9090），前端为 `vite preview` 服务生产 `dist`，登录后逐页截图。

## 结果：5/5 通过

| 页面 | 路由 | 判定 | 视觉模型看到的真实元素 |
|---|---|---|---|
| IPsec 角色预设 | `/ipsec/role` | PASS | 角色 / 中心(Hub) / 分支(Spoke) / 本端地址 / 对端地址 / 位于 NAT 后 / 生成配置 |
| WireGuard 客户端 | `/wg/client` | PASS | 名称 / 服务端公钥 / Endpoint / 客户端地址 / DNS / 生成 |
| 备份与恢复 | `/backup` | PASS | 导出备份 / 导入校验 / 模块 dhcp..vpn / 口令 / 导出 / 校验 / 仅校验，不会写入配置 |
| 限速实时速率 | `/qos/live-rate` | PASS | 接口 / 自动刷新(5s) / 立即刷新 / 最后更新 / **no htb classes on eth0**（真实后端数据） |
| 端口组/地址组 | `/firewall/groups` | PASS | 端口组 / 地址组 / 展开预览 / 新增组 / 保存 / 暂无端口组 / 暂无地址组 |

`/qos/live-rate` 显示 `no htb classes on eth0` 说明**前端→proxy→后端→解析**链路真实打通，不是静态占位。

## 视觉验收抓到的真 bug（已修）

1. **备份页提示标签压住顶栏按钮**
   原实现 `position:fixed; top:12px; right:12px; z-index:1000`，与右上角「修改密码」按钮重叠。
   改为内容流首行 `<el-alert type="warning">`，重新截图确认「没有重叠、布局正常」。

## 复现方法

```bash
# 1. 后端（proxy 目标固定 9090）
cd mgmtd && CGO_ENABLED=1 go build -o /tmp/mgv ./cmd/mgmtd
MGM_ADDR=127.0.0.1:9090 MGM_CONFIG_FILE=/tmp/c.json MGM_ADMIN_PASSWORD=admin123 /tmp/mgv &
# 2. 前端生产构建 + preview
cd web && npm run build && npx vite preview --port 4173 --host 127.0.0.1 &
# 3. 注入 token 后逐页截图，再送视觉模型判定
python3 ~/.hermes/cache/scratch/shot_pages.py
```

## 已知局限

- 视觉模型对「是否存在某文案」判断稳定，但对位置/重叠的判断需要二次人工复核（本次 backup 就是它先报「重叠」，再确认属实）。
- 视觉模型偶发返回空（rate limit），重试即可；fw_groups 第二次才 PASS。
