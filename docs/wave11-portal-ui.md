# w11-portal-ui — Portal.vue SMS/WeChat gateway 配置区

## 改动点
只改 `web/src/views/Portal.vue` 一个文件。

1. **新增 6 字段到 cfg reactive 对象**：
   - `sms_configured: boolean` - SMS 是否已配置
   - `sms_webhook_url: string` - SMS Webhook URL
   - `sms_webhook_token: string` - SMS Token（secret，password 输入）
   - `sms_template: string` - SMS 模板
   - `wechat_configured: boolean` - WeChat 是否已配置
   - `wechat_appid: string` - WeChat AppID
   - `wechat_appsecret: string` - WeChat AppSecret（secret，password 输入）
   - `wechat_secret_set: boolean` - WeChat Secret 是否已设置
   - `gateway_timeout_sec: number` - 网关超时(秒)，0~120

2. **配置区表单**（在上网认证设置卡片中新增）：
   - **SMS网关 URL**：`el-input`，placeholder "留空不修改"；`el-tag` 显示已设置/未设置；`el-button type=danger` “清除”按钮
   - **SMS Token**：`el-input type=password`，placeholder "留空不修改"；`el-tag` 显示状态；“清除”按钮
   - **SMS 模板**：`el-input`，placeholder "留空不修改"；`el-tag` 显示状态
   - **WeChat AppID**：`el-input`，placeholder "留空不修改"；`el-tag` 显示状态
   - **WeChat AppSecret**：`el-input type=password`，placeholder "留空不修改"；`el-tag` 显示状态；“清除”按钮
   - **网关超时(秒)**：`el-input-number`，`:min=0` `:max=120`，默认 30

3. **三态提交策略**（saveConfig 中实现）：
   -  **留空不传**：表单中留空的 secret 字段从 payload 中省略，后端收到即「不改」现有配置
   -  **显式 Clear**：点击每个字段右侧的「清除」按钮，对应 `cleared` 标记置 `true`，payload 发送空串 `""`，后端收到即「清除」秘钥
   -  **有值覆盖**：输入真实值并提交，后端收到即「覆盖」配置
   -  清除按钮点击时会同步更新 `xxx_cleared: true` 标记，未点 Clear 且留空则从 payload 删除该字段

4. **保存后刷新状态**：`saveConfig` 中收到响应后通过 `Object.assign(cfg, res.data)` 刷新所有字段，并根据响应的布尔标记（`sms_configured`、`sms_token_set` 等）更新 UI 提示。

5. **型态说明**：
   - placeholder 按 `*_set` 布尔显示：已设置（绿色 tag）/未设置（黄色 tag）
   - 提交时留空的 secret 字段**省略不传**，绝不把空串当清除误发
   - 只有显式点击「清除」按钮才发空串用于清除

## Build 结果
- `npx vue-tsc --noEmit`：0 错误
- `npm run build`：成功，`built in 41.93s`，无 error，仅有体积较大的 chunk 警告（非阻碍）

## 报告文件
docs/wave11-portal-ui.md