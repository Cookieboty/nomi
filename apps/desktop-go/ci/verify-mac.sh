#!/usr/bin/env bash
# mac 安装包验证：签名信息、Info.plist、dmg 安装 → 启动 → 桌面角色窗口出现（只看显示，不触发动作）、nomi:// 注册。
# 应用内原地更新（-mac.zip）在 desktop-go-package.yml 的打包任务里用 updates 包的真实代码验证。
# 用法：verify-mac.sh [--static-only] <dmg> <输出目录>
set -u
STATIC_ONLY=0
if [ "${1:-}" = "--static-only" ]; then
  STATIC_ONLY=1
  shift
fi
DMG=$1; OUT=$2; mkdir -p "$OUT"; OUT=$(cd "$OUT" && pwd); R="$OUT/report.md"; ok=1
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$HERE/../../.." && pwd)"
MNT=""
TMP_APP_DIR=""
IN_CODEBLOCK=0
REPORT_PRINTED=0

redact_cert_cn() {
  sed -E \
    -e 's/^((Authority|origin)=Developer ID Application: ).*(\([A-Z0-9]+\))/\1<redacted> \3/' \
    -e 's/^((Authority|origin)=Developer ID Application: )([^<].*)/\1<redacted>/' \
    -e 's/(subject\.CN\] = ")[^"]*(")/\1<redacted>\2/g'
}

run_checked_redacted() {
  local out rc
  out=$("$@" 2>&1)
  rc=$?
  if [ -n "$out" ]; then
    printf '%s\n' "$out" | redact_cert_cn >> "$R"
  fi
  return "$rc"
}

cleanup() {
  if [ -n "$MNT" ]; then
    hdiutil detach "$MNT" -quiet 2>/dev/null || true
  fi
  if [ -n "$TMP_APP_DIR" ]; then
    rm -rf "$TMP_APP_DIR"
  fi
  if [ "$IN_CODEBLOCK" = 1 ]; then
    echo '```' >> "$R"
  fi
  if [ "$REPORT_PRINTED" = 0 ] && [ -f "$R" ]; then
    cat "$R" >&2
  fi
}
trap cleanup EXIT

{ echo "### mac: $(basename "$DMG") ($(stat -f%z "$DMG") bytes)"; } >> "$R"
if [ "${MAC_NOTARIZE:-}" = 1 ]; then
  # 在新的 runner 上复验下载的成品，不能依赖打包机的公证缓存。
  run_checked_redacted xcrun stapler validate "$DMG" || exit 1
  run_checked_redacted spctl --assess --type open --context context:primary-signature --verbose=4 "$DMG" || exit 1
fi
MNT=$(hdiutil attach -nobrowse -readonly "$DMG" | awk -F'\t' '/\/Volumes\//{print $NF}' | tail -1)
[ -n "$MNT" ] && [ -d "$MNT/Nomi.app" ] || exit 1
if [ "$STATIC_ONLY" = 1 ]; then
  TMP_APP_DIR=$(mktemp -d)
  APP="$TMP_APP_DIR/Nomi.app"
else
  APP=/Applications/Nomi.app
  [ ! -e "$APP" ] || { echo "Refusing to overwrite $APP" >&2; exit 1; }
fi
ditto "$MNT/Nomi.app" "$APP" || exit 1
hdiutil detach "$MNT" -quiet || exit 1
MNT=""
SIGN_INFO=$(codesign -dv --verbose=4 "$APP" 2>&1)
IN_CODEBLOCK=1
{
  echo '```'; echo '$ codesign -dv --verbose=4'; printf '%s\n' "$SIGN_INFO" | grep -v '^Hash\|CDHash=\|CandidateCDHash' | redact_cert_cn
  echo '$ codesign --verify --deep --strict'; codesign --verify --deep --strict --verbose=2 "$APP" 2>&1
  echo '$ codesign -d --entitlements :-'; codesign -d --entitlements - --xml "$APP" 2>/dev/null | plutil -p - 2>&1
} >> "$R"
if [ "${MAC_NOTARIZE:-}" = 1 ] && [ -n "${MAC_TEAM_ID:-}" ]; then
  if ! printf '%s\n' "$SIGN_INFO" | grep -qx "TeamIdentifier=$MAC_TEAM_ID"; then
    echo "ERROR: TeamIdentifier does not match $MAC_TEAM_ID" >> "$R"
    exit 1
  fi
fi
if [ "${MAC_NOTARIZE:-}" = 1 ]; then
  run_checked_redacted xcrun stapler validate "$APP" || exit 1
  run_checked_redacted spctl --assess --type execute --verbose=4 "$APP" || exit 1
fi
ARCHS=$(lipo -archs "$APP/Contents/MacOS/Nomi" 2>&1)
{
  echo '$ du -sh'; du -sh "$APP"
  echo '$ lipo -archs'; printf '%s\n' "$ARCHS"
  echo '```'
} >> "$R"
IN_CODEBLOCK=0
case "$(basename "$DMG")" in
  *-arm64.dmg) WANT_ARCH=arm64 ;;
  *) WANT_ARCH=x86_64 ;;
esac
if [ "$ARCHS" != "$WANT_ARCH" ]; then
  echo "ERROR: expected arch $WANT_ARCH, got $ARCHS" >> "$R"
  ok=0
fi
codesign --verify --deep --strict "$APP" || ok=0
keys() { plutil -convert json -o - "$1" | python3 -c 'import json,sys; d=json.load(sys.stdin); [print(k, "=", json.dumps(d[k], ensure_ascii=False)) for k in sorted(d)]'; }
INFO_FILE="$OUT/info-go.txt"
if [ "$STATIC_ONLY" = 1 ]; then
  INFO_FILE="$OUT/info-$(basename "$DMG" .dmg).txt"
fi
keys "$APP/Contents/Info.plist" > "$INFO_FILE"
for k in CFBundleIdentifier CFBundleName CFBundleURLTypes LSApplicationCategoryType NSMicrophoneUsageDescription; do
  grep -q "^$k " "$INFO_FILE" || { echo "Info.plist 缺 $k" | tee -a "$R"; ok=0; }
done
if [ "$STATIC_ONLY" = 1 ]; then
  [ $ok = 1 ] && echo "**mac static verify ($(basename "$DMG")): PASS**" >> "$R" || echo "**mac static verify ($(basename "$DMG")): FAIL**" >> "$R"
  REPORT_PRINTED=1
  cat "$R"; [ $ok = 1 ]
  exit $?
fi
# CI 里启动应用前关掉自动检查更新：否则每次验收都会读 Release 的 latest-go.json，算进下载量
mkdir -p "$HOME/Library/Application Support/Nomi" && echo '{"version":1,"autoCheck":false}' > "$HOME/Library/Application Support/Nomi/update-settings.json"
# 新装默认不显示桌面角色：这里打开它，验收的是角色窗口（透明窗口）能正常出来
# 新装默认零内置角色且不显示桌面角色：放入仓库测试夹具 characters/test-dummy 并打开 showMascot，验收角色窗口（透明窗口）能正常出来
if [ -d "$REPO_ROOT/characters/test-dummy" ]; then
  rm -rf "$HOME/Library/Application Support/Nomi/character-pack"
  cp -R "$REPO_ROOT/characters/test-dummy" "$HOME/Library/Application Support/Nomi/character-pack"
fi
printf '%s\n' '{"defaultView":"mascot","closeMain":"hide","showMascot":true}' > "$HOME/Library/Application Support/Nomi/startup.json"
# 启动（open = Finder 双击同路径）→ 桌面角色窗口 330x355

open -a "$APP"
PID=""
WID=""
for _ in $(seq 1 60); do
  PID=$(pgrep -x Nomi | head -1)
  if [ -n "${PID}" ] && WID=$(cd "$HERE/.." && swift ci/mac-window.swift id "${PID}" 330x355 2>"$OUT/windows.txt"); then
    sleep 2
    break
  fi
  sleep 1
done
screencapture -x "$OUT/mac-launch-fullscreen.png"
if [ -n "${PID}" ] && [ -n "${WID}" ]; then
  screencapture -x -o -l"${WID}" "$OUT/mac-mascot.png"; (cd "$HERE/.." && swift ci/mac-window.swift alpha "$OUT/mac-mascot.png") > "$OUT/mac-mascot-alpha.txt"
  echo "启动：PID ${PID}，桌面角色窗口 ${WID} 已显示（截图 mac-mascot.png；中心像素 $(tail -1 "$OUT/mac-mascot-alpha.txt")）" >> "$R"
else
  echo "启动失败或未找到桌面角色窗口（pid=${PID}）" >> "$R"; [ -f "$OUT/windows.txt" ] && cat "$OUT/windows.txt" >> "$R"; ok=0
fi
# nomi:// 由 LaunchServices 指向本应用
swift - >> "$R" 2>&1 <<'SW' || true
import AppKit
let u = NSWorkspace.shared.urlForApplication(toOpen: URL(string: "nomi://ping")!)
print("nomi:// handler → \(u?.path ?? "none")")
SW
pkill -x Nomi; sleep 2
[ $ok = 1 ] && echo "**mac verify: PASS**" >> "$R" || echo "**mac verify: FAIL**" >> "$R"
REPORT_PRINTED=1
cat "$R"; [ $ok = 1 ]
