#!/usr/bin/env bash
# baseline-fingerprint.sh <平台根目录>
#
# 计算「本包 src/ 会覆盖的那些平台文件」的聚合指纹，用来判断你的树
# 与打包基线（见 UPSTREAM.md）是否一致：
#   逐文件取 SHA256 → "相对路径:哈希" → 按字节序排序 → 整体再取 SHA256。
# 指纹不同不代表不能用：只要 hooks/ANCHORS.md 的锚点符号都在，按 README
# 「版本不匹配」一节自行对齐即可。
set -euo pipefail
T=${1:?用法: baseline-fingerprint.sh <平台根目录>}
HERE="$(cd "$(dirname "$0")/.." && pwd)"
[ -f "$T/go.mod" ] || { echo "错误: $T 不是平台根目录(缺 go.mod)" >&2; exit 1; }
T="$(cd "$T" && pwd)"

cd "$HERE/src"
find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r rel; do
  if [ -f "$T/$rel" ]; then
    printf '%s:%s\n' "$rel" "$(sha256sum "$T/$rel" | cut -d' ' -f1)"
  fi
done | sha256sum | cut -d' ' -f1
