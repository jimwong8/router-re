# w15-skill-hygiene — router-re-dev 技能瘦身与引用修复

- 任务 id: w15-skill-hygiene
- 时间: 2026-12-08 08:0x CST；未 git commit；仓库内仅新增本报告

## 字符数（前后）

| 项 | 迁移前 | 迁移后 |
|---|---|---|
| SKILL.md 字符数（python len，UTF-8 解码） | **101,121** | **76,825** |
| skill_manage 的计数口径 | 101,191（含自身 70 字符口径差） | ≤100,000 限制解除（patch 恢复可用，已实测） |
| 目标 ≤95,000 | 超标 | **达标**（余量 ~18K） |

## 附档清单

- 新增 `references/wave-history.md`（25,467 字符）：8 节波次流水/细节清单**逐字迁移**（无改写），正文每节留索引行指向该附档：
  1. Smoke test gotchas (real API shapes)
  2. Batch endpoint auditing pattern (p89-p92)
  3. Script writing pitfalls (p71/p77/p78)
  4. Feature audit / documentation verification pattern (p100)
  5. Verification script pattern (p116/p118/p119/p130 style)
  6. DHCPv6 server pattern (p128/p130/p131)
  7. 验证管线踩坑（verify_outputs.py，2026-10-29 p97-rmw-audit）
  8. DPI / 应用识别（nDPI + appid）（正文原有「细节见 references/dpi-appid.md」的指向保留在附档内）
- 保留并在正文（When to Use 引用清单）加索引行：`references/wave14-security.md`（经 skill_manage patch 落地）。

## 悬空引用核查结论（两条均为误报，附证据）

1. `references/api-coverage-audit.md`：正文原文是「`frontend-code-review` 的 `references/api-coverage-audit.md`」——**跨技能引用**，目标文件真实存在于 `~/.hermes/skills/frontend-code-review/references/api-coverage-audit.md`（已实测 exists=True）。在本技能目录内 grep 会误报 missing；不改文字，避免把正确的跨技能指向改错。
2. `assets/cloud-`：SKILL.md 中唯一命中是「Copying only `dist/cloud.html` + `dist/assets/cloud-*` leaves shared chunks missing」——这是**Vite 构建产物**的操作说明散文，不是技能目录内文件引用；技能目录本就没有 assets/ 需求。不删（删了反而丢构建知识）。
3. 全量程序化核查：正文引用的 22 个 `references/*.md` 中 21 个存在于本技能目录，唯一"缺失"即上述跨技能引用。

## 复读确认

- `skill_view(name='router-re-dev')` 复读成功：frontmatter/正文完整加载，8 个索引 stub 就位，`linked_files.references` 含 `references/wave-history.md`（第 1 位），无加载错误。

## 方法说明（诚实记录）

- skill_manage 对超限文件**硬拒绝一切 patch op**（实测报错：「SKILL.md content is 101,191 characters (limit: 100,000) … batch aborted」），而 full-rewrite 形态需把 ~77K 新正文经 LLM 手抄回传，逐字错风险不可接受。故 8 节迁移用 python 做字节级精确替换（迁移前逐块 assert 原文 in 原文、迁移后 assert 8/8 不在正文且 stub 就位；附档内容由内核 JSON 直接落盘，零上下文转抄）。
- 收缩后 skill_manage 恢复可用，**已实测**：wave14-security 索引行经 skill_manage patch 成功落地（operations_applied=1）。
- 校验：8/8 节逐字存在于附档、正文 0 残留、8 个索引 stub、wave14 行在位、附档 8 节标题齐全。
