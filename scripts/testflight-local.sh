#!/usr/bin/env bash
# Envia o app ao TestFlight a partir deste Mac, sem gastar a cota do GitHub Actions.
#
#   scripts/testflight-local.sh              # versão calculada (scripts/next-version.sh)
#   scripts/testflight-local.sh 1.0.0        # versão escolhida à mão
#   scripts/testflight-local.sh --no-upload  # assina e grava o .ipa, sem enviar nem criar tag
#
# Precisa: Xcode com a sua conta da Apple (Settings → Accounts), o app criado na App Store
# Connect e o time em `DEVELOPMENT_TEAM` (ios/project.yml) ou em APPLE_TEAM_ID. O passo a
# passo está em docs/going-live.md. É a mesma receita do `ios-testflight.yml`: mudou um, mude
# o outro.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() { echo "error: $*" >&2; exit 1; }

UPLOAD=1 CHOSEN=""
for arg in "$@"; do
  case $arg in
    --no-upload) UPLOAD=0 ;;
    -*) fail "unknown option: $arg" ;;
    *) CHOSEN=$arg ;;
  esac
done

command -v xcodegen >/dev/null || fail "install XcodeGen: brew install xcodegen"
TEAM=${APPLE_TEAM_ID:-$(sed -nE 's/^ *DEVELOPMENT_TEAM: *"?([A-Z0-9]*)"?.*/\1/p' ios/project.yml | head -n 1)}
[ -n "$TEAM" ] || fail "no Apple team: fill in DEVELOPMENT_TEAM in ios/project.yml or export APPLE_TEAM_ID"

git fetch -q --tags origin
if [ "$UPLOAD" = 1 ]; then
  # A tag diz de qual commit o build saiu: com a árvore suja, ou fora da main, ela mentiria.
  [ -z "$(git status --porcelain)" ] || fail "there are uncommitted changes"
  [ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || fail "go to the latest main first"
fi
[ "$(git rev-parse --is-shallow-repository)" = false ] || fail "shallow checkout: run 'git fetch --unshallow'"

if [ -z "$(git tag --list 'app-v*')" ]; then
  VERSION=${CHOSEN:-0.1.0} # o primeiro envio
else
  VERSION=$(./scripts/next-version.sh "$CHOSEN")
fi
BUILD=$(git rev-list --count HEAD)
OUT=$(mktemp -d)
echo "version $VERSION, build $BUILD; logs in $OUT"

# O log do xcodebuild é enorme: fica no arquivo, e só o fim aparece quando falha.
step() {
  local name=$1; shift
  echo "$name..."
  if ! "$@" >"$OUT/$name.log" 2>&1; then
    grep -E 'error:|error ' "$OUT/$name.log" | sort -u | head -n 20 >&2 || true
    if grep -qE 'No Accounts|Failed to Use Accounts' "$OUT/$name.log"; then
      fail "Xcode has no Apple account: Xcode → Settings → Accounts → +"
    fi
    fail "$name failed; the whole log is in $OUT/$name.log"
  fi
}

cd ios
xcodegen generate --quiet
# Arquiva sem assinar, grava as permissões e só então exporta: sem o passo do meio o app sai
# sem notificações, e sem erro em lugar nenhum.
step archive xcodebuild -project Starter.xcodeproj -scheme Starter \
  -destination 'generic/platform=iOS' -archivePath "$OUT/app.xcarchive" \
  CODE_SIGNING_ALLOWED=NO MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD" archive
APP="$OUT/app.xcarchive/Products/Applications/Starter.app"
step entitlements codesign --force --sign - --generate-entitlement-der \
  --entitlements App/Starter.entitlements "$APP"
codesign -d --entitlements - --xml "$APP" 2>/dev/null | grep -q '<key>aps-environment</key>' \
  || fail "the app would go out without notifications"

DESTINATION=$([ "$UPLOAD" = 1 ] && echo upload || echo export)
cat >"$OUT/options.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>method</key><string>app-store-connect</string>
  <key>destination</key><string>$DESTINATION</string>
  <key>teamID</key><string>$TEAM</string>
  <key>signingStyle</key><string>automatic</string>
  <key>manageAppVersionAndBuildNumber</key><false/>
  <key>uploadSymbols</key><true/>
</dict>
</plist>
PLIST
step "$DESTINATION" xcodebuild -exportArchive -archivePath "$OUT/app.xcarchive" \
  -exportPath "$OUT/export" -exportOptionsPlist "$OUT/options.plist" -allowProvisioningUpdates

if [ "$UPLOAD" = 0 ]; then
  echo "ok: signed, not uploaded: $(ls "$OUT"/export/*.ipa)"
  exit 0
fi
# Só depois do envio aceito: envio que falhou não queima número.
git tag "app-v$VERSION"
git push -q origin "refs/tags/app-v$VERSION"
echo "ok: $VERSION ($BUILD) uploaded; the App Store Connect takes some minutes to process it"
