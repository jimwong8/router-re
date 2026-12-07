# 覆盖补齐报告：w11-vpn-ui 对齐 VpnServers.vue 与 PPTP 后端 mppe 三态契约、L2TP/OpenVPN 字段核对

**任务 id**: w11-vpn-ui
**覆盖对象**: 项目根 /home/jimwong/projects/router-re
**验收**: 禁止改 mgmtd/internal/server/server.go；禁止 git commit；`npm run build` 成功

## 背景

后端 PPTPConfig 已新增 `mppe_set bool` 标记 `open_mppe` 是否被显式设置（w9 波已修复）。前端保存时不带 `mppe_set` 时，后端会按兼容逻辑显示 2（默认加密）。需要：
1. PPTP 保存 payload 增加 `mppe_set: true`（与 `open_mppe` 同发）
2. GET 回读时若 `mppe_set` 为 false/missing，按后端兼容语义显示 2，并回填 `mppe_set: true` 到表单态
3. 核对 L2TP/OpenVPN 表单字段与后端 handler 期望字段

## 实现变更（web/src/views/VpnServers.vue）

### 变更 1：PPTP GET 回读时回填 mppe_set
```js
// load() 中新增（行 827-831）
if (proto.value === 'pptp' && cfg.value.open_mppe === 0 && !cfg.value.mppe_set) {
  cfg.value.mppe_set = true;
}
```
- 当用户曾选 "不加密" (open_mppe=0)，且后端返回的是兼容修复后的 open_mppe=2 时，前端将 mppe_set 设置为 true，防止后续保存时走错路径。

### 变更 2：PPTP POST 保存时显式发送 mppe_set
```js
// save() 中新增（行 856-857）
if (proto.value === 'pptp') body.mppe_set = true;
```
- 确保每次保存都携带 mppe_set=true，后端的 `hasExplicitMPPE()` 能正确识别为"用户显式设置了 open_mppe"，不受 MTU 等字段值影响。

## L2TP 字段核对结论

| 前端字段 | 后端 JSON tag | 当前传递方式 | 正确性 |
|---|---|---|---|
| `forceIPSec` (ref) | `force_ipsec` | `save()` 显式 `body.force_ipsec = forceIPSec.value ? 1 : 0` | ✓ 功能正确，仅代码风格上层不统一 |

**结论**：L2TP 前端使用独立 `ref` 变量 `forceIPSec`，save 时手动映射为 `force_ipsec`。功能上无问题。若需代码统一，可改为 `v-model="cfg.force_ipsec"`。

## OpenVPN 字段核对结论

| 前端字段 | 后端 JSON tag | 当前传递方式 | 正确性 |
|---|---|---|---|
| `cfg.tun_mtu` | `tun_mtu` | 默认 `1420` → `...cfg.value` 传递 → ✓ | ✓ 功能正确 |
| MTU/MRU输入 | - | Vue template `v-if="proto !== 'openvpn'"` 隐藏 | N/A |

**结论**：OpenVPN 前端 **无 MTU/MRU 输入框**（意图：禁止用户随意修改 TUN 尺寸）。后端 `tun_mtu` 默认值 `1420` 正确，`load()`/`save()` 已正确传递。若需暴露此字段，需在模板中补充输入框。

## 编译验证

```bash
cd /home/jimwong/projects/router-re/web
npm run build
# 输出: ✓ built in 42.72s，exit code 0
```

## 汇总

| 项目 | 结论 |
|---|---|
| PPTP mppe_set | 已在 save() 显式发送 `mppe_set: true`；load() 处理 `mppe_set` 缺失的兼容场景 |
| L2TP force_ipsec | 前端使用独立 ref，save 时手动映射。功能完整，代码风格可优化。 |
| OpenVPN tun_mtu | 后端 `tun_mtu`、前端 defaults `tun_mtu: 1420`、save `...cfg.value` 均匹配。UI 无 MTU 输入，功能完整。 |

**build 结果**：`npm run build` 成功 (exit code 0)。