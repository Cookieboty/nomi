#!/usr/bin/env bash
# 无头构建带 Retina 背景图、卷标图标和固定 Finder 布局的 macOS DMG（不依赖 Finder GUI / AppleScript）。
# 用法：build-dmg.sh <Nomi.app> <icon.icns> <version> <out.dmg> <work_dir>
set -euo pipefail

BUNDLE="${1:?missing bundle}"
ICON_ICNS="${2:?missing icon.icns}"
VERSION="${3:?missing version}"
OUT_DMG="${4:?missing out.dmg}"
WORK="${5:?missing work_dir}"

HERE="$(cd "$(dirname "$0")" && pwd)"
VOLNAME="Nomi $VERSION"
SRC="$WORK/src"
RW_DMG="$WORK/rw.dmg"
MNT="$WORK/mnt"

rm -rf "$WORK"
mkdir -p "$SRC/.background" "$MNT"
WORK="$(cd "$WORK" && pwd -P)"
SRC="$WORK/src"
RW_DMG="$WORK/rw.dmg"
MNT="$WORK/mnt"

# 1. 原生 CoreGraphics 渲染 @1x + @2x PNG，再用 tiffutil 合成 Retina 多分辨率 TIFF
swift "$HERE/build-dmg-assets.swift" "$VERSION" "$WORK/bg.png" "$WORK/bg@2x.png"
/usr/bin/tiffutil -cathidpicheck "$WORK/bg.png" "$WORK/bg@2x.png" -out "$SRC/.background/background.tiff"

# 2. 放入应用包、Applications 软链与卷标图标
ditto "$BUNDLE" "$SRC/Nomi.app"
ln -s /Applications "$SRC/Applications"
cp "$ICON_ICNS" "$SRC/.VolumeIcon.icns"

# 3. 创建临时可写 HFS+ 镜像（hdiutil 在 CI macos-15 上偶尔报 Resource busy，最多重试 5 次）
rm -f "$RW_DMG" "$OUT_DMG"
for i in 1 2 3 4 5; do
  hdiutil create -volname "$VOLNAME" -srcfolder "$SRC" -fs HFS+ -format UDRW -ov "$RW_DMG" && break
  [ "$i" = 5 ] && exit 1
  echo "hdiutil create UDRW failed (attempt $i), retrying"
  sleep 10
done

# 4. 静默挂载读写卷，写入 .DS_Store、隐藏辅助文件并启用自定义卷标图标
DEV=""
cleanup_mnt() {
  if [ -n "$DEV" ]; then
    hdiutil detach "$DEV" -force -quiet 2>/dev/null || true
  elif [ -d "$MNT" ]; then
    hdiutil detach "$MNT" -force -quiet 2>/dev/null || true
  fi
}
trap cleanup_mnt EXIT

ATTACH_OUT="$(hdiutil attach "$RW_DMG" -readwrite -noverify -noautoopen -nobrowse -mountpoint "$MNT")"
printf '%s\n' "$ATTACH_OUT"
DEV="$(printf '%s\n' "$ATTACH_OUT" | awk '/^\/dev\// {print $1; exit}')"

python3 "$HERE/write-dsstore.py" "$MNT" "$VOLNAME"

if command -v SetFile >/dev/null 2>&1; then
  SetFile -a V "$MNT/.background" "$MNT/.VolumeIcon.icns" || true
  SetFile -a C "$MNT" || true
else
  # 备用：直接设置根目录 com.apple.FinderInfo 第 8 字节 kHasCustomIcon (0x04)
  xattr -wx com.apple.FinderInfo \
    "0000000000000000040000000000000000000000000000000000000000000000" "$MNT" || true
fi

sync
sleep 1
detached=0
for i in 1 2 3 4 5 6 7 8; do
  if [ "$i" -le 4 ]; then
    hdiutil detach "${DEV:-$MNT}" -quiet && { detached=1; break; }
  else
    hdiutil detach "${DEV:-$MNT}" -force && { detached=1; break; }
  fi
  sleep 2
done
[ "$detached" = 1 ] || { echo "hdiutil detach failed for ${DEV:-$MNT}" >&2; exit 1; }
trap - EXIT

# 5. 转为高压缩只读 UDZO DMG
for i in 1 2 3 4 5; do
  hdiutil convert "$RW_DMG" -format UDZO -imagekey zlib-level=9 -ov -o "$OUT_DMG" && break
  [ "$i" = 5 ] && exit 1
  echo "hdiutil convert UDZO failed (attempt $i), retrying"
  sleep 10
done

rm -rf "$WORK"
