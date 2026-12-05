#!/usr/bin/env node
/**
 * 展示层假数据守卫。
 *
 * 三条规则都来自真实事故：
 *
 * 1. 配置回填的空 catch
 *    表单初始值是空的，加载失败后静默继续 → 用户以为"没配过" → 一保存
 *    就把真实配置覆盖成空。显示错误只是难看，这个是真损坏。
 *
 * 2. undefined.toFixed()
 *    字段缺失时抛 TypeError，整块渲染区域白掉。
 *
 * 3. 可缺失的测量值被 0 顶
 *    "延迟 0ms / 丢包 0.0%"会让用户以为测过，而不是没测。
 *
 * 关于实现：第 1 条最初用跨块的懒惰正则，结果把 Lb.vue / L7.vue 里
 * **内层** `catch (e) {}`（状态请求的 best-effort）误当成外层配置加载的
 * catch，报了 8 个全是假的问题。空 catch 必须靠括号配对判定，不能靠
 * 正则跨越嵌套。第 3 条也只认"确实表示测量值"的字段名——负载 0、流量 0
 * 是真实值，把它们改成"未知"是另一种错。
 *
 * 用法：
 *   node scripts/check-fake-data.mjs              扫描
 *   node scripts/check-fake-data.mjs --self-test  先验证规则本身
 */

import { readFileSync, readdirSync, statSync, writeFileSync, unlinkSync } from 'node:fs';
import { join, relative } from 'node:path';

const ROOT = new URL('../src/views/', import.meta.url).pathname;

// ---------- 通用：跳过字符串和注释，找配对的右括号 ----------
function matchBrace(src, openIdx) {
  let depth = 0;
  let i = openIdx;
  let inStr = null;
  let inLineComment = false;
  let inBlockComment = false;

  while (i < src.length) {
    const c = src[i];
    const next = src[i + 1];

    if (inLineComment) {
      if (c === '\n') inLineComment = false;
      i++;
      continue;
    }
    if (inBlockComment) {
      if (c === '*' && next === '/') { inBlockComment = false; i += 2; continue; }
      i++;
      continue;
    }
    if (inStr) {
      if (c === '\\') { i += 2; continue; }
      if (c === inStr) inStr = null;
      i++;
      continue;
    }
    if (c === '/' && next === '/') { inLineComment = true; i += 2; continue; }
    if (c === '/' && next === '*') { inBlockComment = true; i += 2; continue; }
    if (c === '"' || c === "'" || c === '`') { inStr = c; i++; continue; }

    if (c === '{') depth++;
    else if (c === '}') {
      depth--;
      if (depth === 0) return i;
    }
    i++;
  }
  return -1;
}

// 去掉注释和空白，判断块体是否"什么都没做"
function isEffectivelyEmpty(body) {
  const stripped = body
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\/\/[^\n]*/g, '')
    .trim();
  return stripped === '';
}

// ---------- 规则 1：配置加载函数里的空 catch ----------
const CONFIG_LOAD_FN = /(?:async\s+)?function\s+(load[A-Z]\w*|fetch[A-Z]\w*)\s*\(/g;
// 名字里出现这些词的，不是"会回填表单再保存"的配置加载：
// 列表/审计/告警/统计/状态这些失败时只是少显示一些内容，不会覆盖任何配置。
const NOT_CONFIG_FN = /(Stats|Stat|Candidates|Status|Ifaces|Interfaces|List|Logs|History|Hits|Metrics|Traffic|Audit|Alerts|Devices|Sessions)/;

function checkSilentConfigCatch(src) {
  const hits = [];

  for (const m of src.matchAll(CONFIG_LOAD_FN)) {
    const fnName = m[1];
    if (NOT_CONFIG_FN.test(fnName)) continue;

    const bodyOpen = src.indexOf('{', m.index);
    if (bodyOpen < 0) continue;
    const bodyClose = matchBrace(src, bodyOpen);
    if (bodyClose < 0) continue;
    const body = src.slice(bodyOpen, bodyClose);

    // 只认函数体顶层的 catch。
    //
    // 一开始遍历了函数里所有 catch，结果把 `try { ... } catch (e) {}`
    // 这种内层 best-effort（比如顺带取一次状态接口）也算进来，Lb/L7/RoutingPolicy
    // 三个文件全被误报——它们外层的 catch 其实都设了 error。
    // 判据只能是花括号深度：顶层 catch 的深度恰好是 1。
    let depth = 0;
    let topCatchIdx = -1;
    for (let i = 0; i < body.length; i++) {
      const c = body[i];
      if (c === '{') { depth++; continue; }
      if (c === '}') { depth--; continue; }
      if (c === 'c' && body.startsWith('catch', i) && depth === 1) {
        topCatchIdx = i;
        break;
      }
    }
    if (topCatchIdx < 0) continue;

    const braceAfter = body.indexOf('{', topCatchIdx);
    if (braceAfter < 0) continue;
    const endIdx = matchBrace(body, braceAfter);
    if (endIdx < 0) continue;
    const block = body.slice(braceAfter + 1, endIdx);

    if (!isEffectivelyEmpty(block)) continue;
    // 已经用 xxxLoadFailed 之类的标记处理过的，不再报
    if (/LoadFailed\s*\.\s*value\s*=\s*true/.test(body)) continue;

    hits.push({
      rule: 'config-load-silent',
      line: src.slice(0, bodyOpen + topCatchIdx).split('\n').length,
      msg: `${fnName}() 的 catch 是空的：加载失败后表单停在空默认值，保存会覆盖已有配置`,
    });
  }
  return hits;
}

// ---------- 规则 2：undefined.toFixed ----------
function checkToFixed(src) {
  const hits = [];
  // 只关心从对象上取的字段（row.x / res.data.x / summary.x），
  // 不关心函数参数（formatBytes(v) 里的 v 由调用方保证是数字）
  for (const m of src.matchAll(/\b([A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)+)\.toFixed\(/g)) {
    const recv = m[1];
    const ctx = src.slice(Math.max(0, m.index - 120), m.index + 30);
    if (/!= null|!== null|\?\?|\?\.|Number\(|parseFloat\(|isFinite/.test(ctx)) continue;
    hits.push({
      rule: 'tofixed-undefined',
      line: src.slice(0, m.index).split('\n').length,
      msg: `${recv}.toFixed() 前没有空值判断：字段缺失会抛 TypeError 白屏`,
    });
  }
  return hits;
}

// ---------- 规则 3：可缺失的测量值被 0 顶 ----------
const NULLABLE_FIELD = /(checked_at|latency|loss_pct|revenue|expire_at|last_seen|uptime_sec)/;
const ZERO_FALLBACK = /\(?\s*([\w$.?\[\]]+)\s*\|\|\s*0\s*\)?/g;

function checkZeroFallback(src) {
  const hits = [];
  for (const m of src.matchAll(ZERO_FALLBACK)) {
    const expr = m[1];
    if (!NULLABLE_FIELD.test(expr)) continue;
    hits.push({
      rule: 'zero-fallback',
      line: src.slice(0, m.index).split('\n').length,
      msg: `${expr} || 0 —— 这是测过才有值的字段，用 0 顶会让用户以为"测过且为零"`,
    });
  }
  return hits;
}

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    const s = statSync(p);
    if (s.isDirectory()) walk(p, out);
    else if (name.endsWith('.vue') || name.endsWith('.ts')) out.push(p);
  }
  return out;
}

function checkSource(src) {
  return [...checkSilentConfigCatch(src), ...checkToFixed(src), ...checkZeroFallback(src)];
}

function checkFile(path) {
  const src = readFileSync(path, 'utf8');
  const rel = relative(ROOT, path);
  return checkSource(src).map(h => ({ ...h, file: rel }));
}

// ---------- 自检：阳性对照 + 阴性对照 ----------
const FIXTURES = [
  {
    name: '[阳性] 配置加载的空 catch',
    code: `async function loadSmtp() {
  try { smtp.value.config = (await api.get('/x')).data; }
  catch { /* silent */ }
}`,
    expect: 'config-load-silent',
  },
  {
    name: '[阴性] 已标记 loadFailed',
    code: `async function loadSmtp() {
  try { smtp.value.config = (await api.get('/x')).data; }
  catch { smtpLoadFailed.value = true; }
}`,
    expect: null,
  },
  {
    name: '[阴性] 内层 best-effort 空 catch（曾经误报的就是它）',
    code: `async function loadLB() {
  try {
    cfg.value = (await api.get('/lb')).data;
    try { st.value = (await api.get('/lb/status')).data; } catch (e) {}
  } catch (e) { lbError.value = e.message; }
}`,
    expect: null,
  },
  {
    name: '[阴性] 统计类函数的空 catch',
    code: `async function loadStats() {
  try { stats.value = (await api.get('/stats')).data; } catch { /* ignore */ }
}`,
    expect: null,
  },
  {
    name: '[阳性] undefined.toFixed',
    code: `<span>{{ summary.revenue.toFixed(2) }}</span>`,
    expect: 'tofixed-undefined',
  },
  {
    name: '[阴性] 已判空',
    code: `<span>{{ row.amount != null ? row.amount.toFixed(2) : '—' }}</span>`,
    expect: null,
  },
  {
    name: '[阴性] 函数参数（由调用方保证数字）',
    code: `function fmtBytes(v) { return v.toFixed(1) + ' MB'; }`,
    expect: null,
  },
  {
    name: '[阳性] 检查时间用 0 顶',
    code: `<span>{{ (row.checked_at || 0) * 1000 }}</span>`,
    expect: 'zero-fallback',
  },
  {
    name: '[阴性] 负载为 0 是真实值',
    code: `<div>负载 {{ (s.load1 || 0).toFixed(2) }}</div>`,
    expect: null,
  },
  {
    name: '[阴性] 流量为 0 是真实值',
    code: `<div>{{ (row.rx_bytes || 0) }}</div>`,
    expect: null,
  },
];

function selfTest() {
  let pass = 0;
  const fails = [];
  for (const f of FIXTURES) {
    const tmp = `/tmp/__guard_${Math.random().toString(36).slice(2)}.vue`;
    writeFileSync(tmp, f.code);
    const hits = checkSource(readFileSync(tmp, 'utf8'));
    unlinkSync(tmp);
    const got = hits.length ? hits[0].rule : null;
    if (got === f.expect) {
      console.log(`  ✓ ${f.name}`);
      pass++;
    } else {
      console.log(`  ✗ ${f.name}  期望 ${f.expect || '无报警'}，实际 ${got || '无报警'}`);
      fails.push(f.name);
    }
  }
  console.log(`\n自检：${pass} 通过 / ${fails.length} 失败`);
  return fails.length === 0;
}

if (process.argv.includes('--self-test')) {
  process.exit(selfTest() ? 0 : 1);
}

const files = walk(ROOT);
let all = [];
for (const f of files) all = all.concat(checkFile(f));

if (!all.length) {
  console.log(`扫描 ${files.length} 个文件，未发现假数据写法。`);
  process.exit(0);
}

const TITLES = {
  'config-load-silent': '配置回填吞掉错误（保存会覆盖真实配置）',
  'tofixed-undefined': 'undefined.toFixed（会抛 TypeError 白屏）',
  'zero-fallback': '可缺失的测量值用 0 顶（显示成"测过且为零"）',
};

const byRule = {};
for (const h of all) (byRule[h.rule] ||= []).push(h);

for (const [rule, hits] of Object.entries(byRule)) {
  console.log(`\n${TITLES[rule] || rule} — ${hits.length} 处`);
  for (const h of hits) console.log(`  ${h.file}:${h.line}  ${h.msg}`);
}

console.log(`\n共 ${all.length} 处，分布在 ${new Set(all.map(h => h.file)).size} 个文件。`);
process.exit(1);
