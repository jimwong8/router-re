#!/bin/bash
# 构建 router-re 三个二进制，并把前端同步到两个内嵌目录。
# 两个目录必须一起同步：server/webdist 给 mgmtd，cloud/web 给 router-cloud，
# 只同步前者时云端控制台会继续用旧包，界面和源码对不上。
set -e
# pipefail 必须有：下面 `npm run build 2>&1 | tail -2` 这种写法，
# 没有 pipefail 时 set -e 只看管道最后一个命令（tail 总是成功），
# 构建失败会被当成成功继续往下走——部署出去的是旧前端，而脚本说"完成"。
set -o pipefail
cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION=${1:-$(git rev-parse --short HEAD)}

if [ "${SKIP_FAKE_DATA_CHECK:-0}" = "1" ]; then
  echo "== 跳过假数据检查（SKIP_FAKE_DATA_CHECK=1）"
else
echo "== 检查展示层假数据写法"
# 三条规则都来自真实事故（空 catch 覆盖配置、undefined.toFixed 白屏、
# 缺失值显示成 0）。先跑 --self-test 确认规则本身有效，再扫源码——
# 只跑源码不看自检，"0 处"可能是规则失效而不是代码干净。
cd "$ROOT/web"
node scripts/check-fake-data.mjs --self-test 2>&1 | tail -1
if ! node scripts/check-fake-data.mjs; then
  echo ""
  echo "构建中止：以上写法会被用户看成假数据，或让空表单覆盖真实配置。"
  echo "确认无误后可用 SKIP_FAKE_DATA_CHECK=1 ./scripts/build-all.sh 跳过。"
  exit 1
fi
fi

# 无论上面是否跳过检查，都必须进 web 目录再 build。
# 之前 cd 只在 if 分支里，SKIP_FAKE_DATA_CHECK=1 时 npm 在仓库根跑，
# 那里没有 package.json，构建失败却被管道吞掉，脚本继续"成功"。
cd "$ROOT/web"
echo "== 构建前端"
npm run build 2>&1 | tail -2
cd "$ROOT"

echo "== 同步到 mgmtd 内嵌目录"
rm -rf "$ROOT/mgmtd/internal/server/webdist"
cp -r "$ROOT/web/dist" "$ROOT/mgmtd/internal/server/webdist"

echo "== 同步到 router-cloud 内嵌目录"
rm -rf "$ROOT/mgmtd/internal/cloud/web/assets"
mkdir -p "$ROOT/mgmtd/internal/cloud/web/assets"
cp "$ROOT/web/dist/cloud.html" "$ROOT/mgmtd/internal/cloud/web/index.html"
# cloud.html 引用的不只是 cloud-*，还有共享的 index-* chunk，全部按引用复制
for f in $(grep -o 'assets/[^"]*' "$ROOT/web/dist/cloud.html" | sed 's|assets/||'); do
  cp "$ROOT/web/dist/assets/$f" "$ROOT/mgmtd/internal/cloud/web/assets/" 2>/dev/null || echo "  [warn] 缺文件 $f"
done

echo "== 构建二进制 (version=$VERSION)"
cd "$ROOT/mgmtd"
CGO_ENABLED=0 go build -ldflags "-X main.Version=$VERSION" -o /tmp/mgmtd-new ./cmd/mgmtd
CGO_ENABLED=0 go build -ldflags "-X main.Version=$VERSION" -o /tmp/router-cloud-new ./cmd/router-cloud
CGO_ENABLED=0 go build -ldflags "-X main.Version=$VERSION" -o /tmp/router-agent-new ./cmd/router-agent
# 从 iKuai 迁移配置用的一次性工具，不部署到设备，随构建产出备查
CGO_ENABLED=0 go build -o /tmp/ikuaiimport ./cmd/ikuaiimport

ls -l /tmp/mgmtd-new /tmp/router-cloud-new /tmp/router-agent-new | awk '{print $5, $NF}'
echo "== 完成"
