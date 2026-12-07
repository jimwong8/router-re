# w10-web-band — Wireless.vue SSID band 字段接入

## 改动点
只改 `web/src/views/Wireless.vue` 一个文件。

1. **SSID 新增 band 默认值**：`newSSID` 初始化为 `{ name: '', security: 'wpa2', password: '', vlan: 10, enabled: true, band: '2.4g' }`，保证新增条目默认 2.4GHz，旧数据无 band 时渲染 `2.4g` 保持向后兼容。

2. **编辑表单加 band 下拉**：在添加 SSID 表单中新增 `<el-form-item label="频段">`，包含三个选项 `2.4GHz / 5GHz / 6GHz`，对应值 `2.4g / 5g / 6g`。

3. **列表展示 band 列**：在 `<el-table>` 中新增 `<el-table-column prop="band" label="频段" width="100">`，模板中使用 `{{ row.band || '2.4g' }}` 兼容老数据（band 为空时显示 2.4g）。

4. **保存时透传 band**：`submitSSIDs` 中的 map 函数增加 `band: s.band`，确保前端选取的 band 字段随 POST /api/v1/wireless/ssids 发送至后端。

## Build 结果
- `npx vue-tsc --noEmit`：0 错误（类型检查通过）
- `npm run build`：成功，`built in 34.60s`，无警告中断

## 报告文件
docs/wave10-web-band.md