#!/usr/bin/env bash
# O projeto novo nasce verde: copia o repositório para uma pasta temporária, troca os nomes por
# nomes em português e roda nele as regras do CI. Não mexe nesta pasta.
set -euo pipefail
cd "$(dirname "$0")/.."

WORK=$(mktemp -d)
trap 'rm -rf "$WORK" "$WORK.again"' EXIT
git ls-files -z --cached --others --exclude-standard | while IFS= read -r -d '' file; do
  if [ -e "$file" ]; then printf '%s\0' "$file"; fi
done | tar --null -T - -cf - | tar -xf - -C "$WORK"
# O dicionário do lang-check, para não baixar de novo.
if [ -d .cache/lang-check ]; then mkdir -p "$WORK/.cache" && cp -R .cache/lang-check "$WORK/.cache/"; fi

cd "$WORK"
git init -q -b main
git add -A
git -c user.name=test -c user.email=test@example.com commit -qm "template"
# O nome vai codificado porque o lang-check lê também este arquivo.
./scripts/rename-project.sh "$(echo UMOjbyBkZSBDYXNh | base64 -d)" paodecasa br.com.padaria.paodecasa github.com/voce/pao-de-casa
git add -A

fail() { echo "FAILED: $*" >&2; exit 1; }

# Nome novo que contém o antigo: cada um sai como foi pedido, sem passar duas vezes pela troca.
(
  git worktree add -q "$WORK.again" HEAD
  cd "$WORK.again"
  ./scripts/rename-project.sh "Starter Demo" starterdemo br.com.acme.starter github.com/acme/starter-demo >/dev/null
  grep -qx 'module github.com/acme/starter-demo/backend' backend/go.mod || fail "the module was renamed twice"
  grep -q 'PRODUCT_BUNDLE_IDENTIFIER: br.com.acme.starter$' ios/project.yml || fail "the bundle id was renamed twice"
  grep -q 'APP_DISPLAY_NAME: Starter Demo$' ios/project.yml || fail "the display name was renamed twice"
  [ -d android/app/src/main/java/br/com/acme/starter ] || fail "the Android folder was renamed twice"
)

left=$(git grep -lE 'Starter|starter|com\\?\.example\\?\.' -- ':!*.lock' ':!*package-lock.json' ':!*.jar' || true)
[ -z "$left" ] || fail "the old name is still in: $left"
[ ! -e scripts/rename-project.sh ] || fail "the rename script is still there"
./scripts/check-docs-links.sh || fail "docs-check"
./scripts/check-file-size.py || fail "size-check"
./scripts/check-identifier-language.sh || fail "lang-check"
(cd backend && go vet ./...) || fail "the backend does not compile"
./scripts/gen-models.py --check || fail "api-check"
echo "ok: a renamed project passes its own rules"
