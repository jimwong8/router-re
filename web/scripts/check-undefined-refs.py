#!/usr/bin/env python3
"""检查 .vue 里对 X.value 的引用，X 是否真的被声明过。

为什么需要这个：vue-tsc 不在门禁里跑（太慢），而 vite build 用 esbuild，
**不检查未定义的标识符**。所以 `LoadFailed.value = true` 这种在 6 个文件里
写了 88 处、却从没 `const LoadFailed = ref(false)` 的代码，build 完全通过，
一进浏览器就 ReferenceError。这不是理论风险——真的发生过。

判据：在一个 .vue 的 <script setup> 里，对某个标识符取 .value，
但该文件既没有 `const/let/var X =`，也不是 import 进来的，就是未声明。

已知会误报的情况（本脚本主动排除）：
- `this.props.value` / 链式 `a.b.value`：只在「裸标识符」或「?.」后才当目标
- 对象字面量的 key：`{ value: 1 }` 中的 value
- 模板里的 $event、$slots 等 Vue 内置
"""
import re
import sys
from pathlib import Path

DECL_RE = re.compile(r'\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=')
# for (const x of arr) / for (const [k,v] of ...) —— 循环变量也是声明，漏掉会误报
FOR_OF_RE = re.compile(r'for\s*\(\s*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s+of\b')
FOR_IN_RE = re.compile(r'for\s*\(\s*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s+in\b')
FUNC_PARAM_RE = re.compile(r'(?:function\s+[\w$]*\s*|\(|,)\s*([A-Za-z_$][\w$]*)\s*(?=[:,)=])')
IMPORT_RE = re.compile(r'import\s*\{([^}]*)\}')
# 裸标识符后面直接 .value 或 ?.value（排除 a.b.value 这种链式）
USE_RE = re.compile(r'(?<![\w$.])([A-Za-z_$][\w$]*)\??\.value\b')

VUE_BUILTIN = {'this', '$event', '$slots', '$props', '$emit', '$refs', 'window', 'document'}


def script_block(text: str) -> str:
    m = re.search(r'<script[^>]*setup[^>]*>(.*?)</script>', text, re.S)
    if m:
        return m.group(1)
    m = re.search(r'<script[^>]*>(.*?)</script>', text, re.S)
    return m.group(1) if m else ''


def declared_names(script: str) -> set:
    names = set(DECL_RE.findall(script))
    names |= set(FOR_OF_RE.findall(script))
    names |= set(FOR_IN_RE.findall(script))
    names |= set(FUNC_PARAM_RE.findall(script))
    for grp in IMPORT_RE.findall(script):
        for part in grp.split(','):
            parts = part.strip().split()
            if not parts:
                continue
            # `foo as bar` -> bar；`foo` -> foo
            names.add(parts[-1].replace('type ', ''))
    # import X from '...' 和 import * as X
    names |= set(re.findall(r'import\s+([A-Za-z_$][\w$]*)\s+from', script))
    names |= set(re.findall(r'import\s+\*\s+as\s+([A-Za-z_$][\w$]*)', script))
    return names


def scan(path: Path):
    text = path.read_text(encoding='utf-8', errors='replace')
    script = script_block(text)
    if not script:
        return []
    # script 块在文件中的起始行，用于把脚本内偏移换算成编辑器里看到的行号
    m = re.search(r'<script[^>]*>', text)
    base_line = text[:m.start()].count('\n') if m else 0
    decl = declared_names(script)
    bad = []
    for m in USE_RE.finditer(script):
        name = m.group(1)
        if name in VUE_BUILTIN or name in decl:
            continue
        # 排除对象字面量 key 位置：前面紧跟 { 或 , 且后面是 :
        start = m.start()
        before = script[max(0, start - 1):start]
        if before in '{,':
            after_name = script[m.end(1):]
            if re.match(r'\s*:', after_name):
                continue
        line = base_line + script[:start].count('\n') + 1
        bad.append((line, name))
    return bad


def main(argv):
    root = Path(argv[1]) if len(argv) > 1 else Path('src')
    if not root.is_dir():
        root = Path('web/src')
    files = sorted(root.rglob('*.vue'))
    total = 0
    for f in files:
        for line, name in scan(f):
            print(f"{f}:{line}: {name}.value 但 {name} 在 <script setup> 里没有声明")
            total += 1
    if total:
        print(f"\n✗ {total} 处对未声明标识符取 .value（浏览器会 ReferenceError，但 build 不会报）")
        return 1
    print(f"✓ {len(files)} 个 .vue：没有未声明的 .value 引用")
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv))
