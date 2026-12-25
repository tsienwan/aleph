#!/usr/bin/env bash
# 用明确的文件清单签名，不把旧签名或多余文件当成程序。
set -euo pipefail
: "${UPDATE_KEY:?未配置发布公钥}"
: "${ALEPH_RELEASE_KEY:?未配置发布私钥}"
files=(dist/aleph_linux_amd64 dist/aleph_linux_arm64 dist/aleph_darwin_amd64 dist/aleph_darwin_arm64)
for file in "${files[@]}"; do test -s "$file"; done
go run ./tools/relsign sign "${files[@]}"
for file in "${files[@]}"; do
  go run ./tools/relsign verify "$UPDATE_KEY" "$file"
done
# Windows 只提供手动下载，不参与自动更新。
test -s dist/aleph_windows_amd64.exe
(cd dist && sha256sum aleph_* > SHA256SUMS)
