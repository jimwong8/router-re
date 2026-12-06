#!/bin/sh
# 校验 mgmtd/scripts/pppoe-wan@.service 与 scripts/pppoe-wan@.service 逐字节一致。
#
# wanaccess 用 go:embed 嵌 mgmtd/scripts 下那份（go:embed 不能跨包目录），
# 而部署/文档引用的都是仓库根 scripts 下那份。两份内容一旦分叉，真机上
# 装的 unit 就和仓库里看到的不一样——这正是这次要修的问题，所以给它
# 加一道机械检查，而不是靠人记得两边一起改。
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
a="$root/scripts/pppoe-wan@.service"
b="$root/mgmtd/internal/wanaccess/scripts/pppoe-wan@.service"

for f in "$a" "$b"; do
	if [ ! -f "$f" ]; then
		echo "缺少 $f" >&2
		exit 1
	fi
done

if ! cmp -s "$a" "$b"; then
	echo "pppoe-wan@.service 两份副本不一致，真机安装的不是仓库里那份：" >&2
	echo "  $a" >&2
	echo "  $b" >&2
	echo "修复：cp '$a' '$b'" >&2
	diff -u "$a" "$b" >&2 || true
	exit 1
fi
echo "ok: pppoe-wan@.service 两份副本一致"
