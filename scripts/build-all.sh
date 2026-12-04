#!/bin/bash
# 构建 router-re 三个二进制，并把前端同步到两个内嵌目录。
# 两个目录必须一起同步：server/webdist 给 mgmtd，cloud/web 给 router-cloud，
# 只同步前者时云端控制台会继续用旧包，界面和源码对不上。
set -e
cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION=${1:-$(git rev-parse --short HEAD)}

echo "== 构建前端"
cd "$ROOT/web" && npm run build 2>&1 | tail -2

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

ls -l /tmp/mgmtd-new /tmp/router-cloud-new /tmp/router-agent-new | awk '{print $5, $NF}'
echo "== 完成"
