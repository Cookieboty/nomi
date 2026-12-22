#!/usr/bin/env bash
# app 用临时 ZIP 提交，票据贴回原 app。DMG 直接提交并贴票。
set -euo pipefail
target="${1:?usage: notarize.sh <Nomi.app|installer.dmg>}"
auth=(--keychain-profile "${MAC_NOTARY_PROFILE:?missing notarytool profile}")
if [ -n "${MAC_KEYCHAIN:-}" ]; then auth+=(--keychain "$MAC_KEYCHAIN"); fi

redact_cert_cn() {
  sed -E \
    -e 's/^((Authority|origin)=Developer ID Application: ).*(\([A-Z0-9]+\))/\1<redacted> \3/' \
    -e 's/^((Authority|origin)=Developer ID Application: )([^<].*)/\1<redacted>/'
}

case "$target" in
  *.app)
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    upload="$tmp/Nomi.zip"
    ditto -c -k --sequesterRsrc --keepParent "$target" "$upload"
    ;;
  *.dmg) upload="$target" ;;
  *) echo "Unsupported notarization target: $target" >&2; exit 2 ;;
esac

# 先输出提交 ID，超时后仍可向 Apple 查询。命令成功也必须核对审核结果。
submission=$(xcrun notarytool submit "$upload" "${auth[@]}" --no-wait --output-format json)
id=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' <<<"$submission")
echo "Apple notarization: $(basename "$target") ($id)"
if ! result=$(xcrun notarytool wait "$id" "${auth[@]}" --timeout 45m --output-format json) ||
   ! python3 -c 'import json,sys; sys.exit(json.load(sys.stdin)["status"] != "Accepted")' <<<"$result"; then
  echo "::error::Notarization failed ($id): $result"
  xcrun notarytool log "$id" "${auth[@]}" || true
  exit 1
fi

xcrun stapler staple "$target"
xcrun stapler validate "$target"
case "$target" in
  *.app)
    codesign --verify --deep --strict --verbose=2 "$target"
    spctl --assess --type execute --verbose=4 "$target" 2>&1 | redact_cert_cn
    ;;
  *.dmg)
    codesign --verify --strict --verbose=2 "$target"
    spctl --assess --type open --context context:primary-signature --verbose=4 "$target" 2>&1 | redact_cert_cn
    ;;
esac
