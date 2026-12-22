#!/usr/bin/env bash
# 模拟 Apple 返回值，验证拒绝、超时、贴票或 Gatekeeper 失败都会阻止发布。
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
script="$here/../packaging/mac/notarize.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export PATH="$work:$PATH" MAC_NOTARY_PROFILE=test MAC_KEYCHAIN="$work/test.keychain-db"
export TRACE="$work/events"
mkdir "$work/Nomi.app"
touch "$work/Nomi Installer.dmg"

cat > "$work/xcrun" <<'SH'
#!/usr/bin/env bash
set -eu
echo "$1 $2 $3" >> "$TRACE"
case "$1 $2" in
  'notarytool submit') test -f "$3"; echo '{"id":"test-id"}' ;;
  'notarytool wait')
    test "$3" = test-id
    test "$SCENARIO" != timeout
    printf '{"status":"%s"}\n' "$SCENARIO" ;;
  'notarytool log') test "$3" = test-id ;;
  'stapler staple'|'stapler validate') test "$2" != "${FAIL_AT:-}" ;;
  *) exit 2 ;;
esac
SH
cat > "$work/spctl" <<'SH'
#!/usr/bin/env bash
echo "spctl $*" >> "$TRACE"
test "${FAIL_AT:-}" != gatekeeper
SH
printf '#!/bin/sh\nexit 0\n' > "$work/codesign"
chmod +x "$work/xcrun" "$work/spctl" "$work/codesign"

export SCENARIO=Accepted
bash "$script" "$work/Nomi.app"
grep -q 'notarytool submit .*\.zip$' "$TRACE"
grep -Fxq "stapler staple $work/Nomi.app" "$TRACE"
grep -q 'spctl .*--type execute ' "$TRACE"
dmg="$work/Nomi Installer.dmg"
bash "$script" "$dmg"
grep -Fxq "notarytool submit $dmg" "$TRACE"
grep -Fxq "stapler validate $dmg" "$TRACE"
grep -q 'spctl .*--type open ' "$TRACE"

for status in Invalid 'In Progress' timeout; do
  : > "$TRACE"
  if SCENARIO="$status" bash "$script" "$dmg" > "$work/output" 2>&1; then exit 1; fi
  grep -Fxq 'notarytool log test-id' "$TRACE"
  if grep -q '^stapler' "$TRACE"; then exit 1; fi
done
for step in staple validate gatekeeper; do
  if FAIL_AT="$step" bash "$script" "$dmg" > "$work/output" 2>&1; then exit 1; fi
done
echo "Notarization checks passed"
