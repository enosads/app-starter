#!/usr/bin/env bash
# Troca os nomes do template pelos do seu projeto. Rode **uma vez**, logo depois de criar o
# repositório, com a árvore limpa:
#
#   scripts/rename-project.sh "Meu App" meuapp br.com.exemplo.meuapp github.com/voce/meuapp
#
#   1. nome de exibição             "Starter"                        telas e títulos
#   2. nome técnico (minúsculas)    starter                          banco, container, Fly
#   3. bundle id / applicationId    com.example.starter              lojas
#   4. módulo do repositório        github.com/enosads/app-starter   imports do Go
#
# O tipo e os arquivos do Xcode continuam chamados `Starter` quando o nome de exibição não
# serve de identificador: o script tira dele os espaços, os acentos e os símbolos.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ $# -ne 4 ]; then
  sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
fi
DISPLAY_NAME=$1 SLUG=$2 BUNDLE=$3 MODULE=$4

fail() { echo "error: $*" >&2; exit 1; }
[[ $SLUG =~ ^[a-z][a-z0-9]*$ ]] || fail "the technical name takes only lowercase letters and digits: '$SLUG'"
[[ $BUNDLE =~ ^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)+$ ]] || fail "invalid bundle id: '$BUNDLE'"
[[ $MODULE =~ ^[A-Za-z0-9._/-]+$ ]] || fail "invalid module: '$MODULE'"
[ -z "$(git status --porcelain)" ] || fail "there are uncommitted changes; commit first"

python3 - "$DISPLAY_NAME" "$SLUG" "$BUNDLE" "$MODULE" <<'PY'
import os
import re
import subprocess
import sys
import unicodedata

display, slug, bundle, module = sys.argv[1:]
plain = "".join(c for c in unicodedata.normalize("NFD", display) if unicodedata.category(c) != "Mn")
type_name = re.sub(r"[^A-Za-z0-9]", "", plain) or "App"
if type_name[0].isdigit():
    type_name = "App" + type_name

# O nome que a pessoa lê, linha por linha: nesses lugares vale o nome inteiro, com espaço.
SCREEN_NAME = [
    ("ios/project.yml", "APP_DISPLAY_NAME: Starter", f"APP_DISPLAY_NAME: {display}"),
    ("android/app/build.gradle.kts", '["appName"] = "Starter', f'["appName"] = "{display}'),
    ("backend/internal/api/legal.go", 'appName = "Starter"', f'appName = "{display}"'),
]
# Do mais específico para o mais geral.
REPLACEMENTS = [
    ("github.com/enosads/app-starter", module),
    ("com.example.starter", bundle),
    ("com/example/starter", bundle.replace(".", "/")),
    ("bundleIdPrefix: com.example", "bundleIdPrefix: " + bundle.rsplit(".", 1)[0]),
    ("Starter", type_name),
    ("starter", slug),
]
# Uma passada só: trocar em sequência mexeria de novo no nome novo quando ele contém "starter".
PATTERN = re.compile("|".join(re.escape(old) for old, _ in REPLACEMENTS))


def rename(text):
    return PATTERN.sub(lambda found: dict(REPLACEMENTS)[found[0]], text)


SKIP = {"scripts/rename-project.sh"}
files = subprocess.run(["git", "ls-files", "-z"], capture_output=True, text=True, check=True).stdout
for path in filter(None, files.split("\0")):
    if path not in SKIP:
        try:
            text = open(path, encoding="utf-8").read()
        except UnicodeDecodeError:
            continue
        # O nome de exibição fica de fora da troca, atrás de uma marca, e volta inteiro no fim.
        marked = text
        for index, (file, old, _) in enumerate(SCREEN_NAME):
            if file == path:
                marked = marked.replace(old, f"\0{index}\0")
        renamed = rename(marked)
        for index, (_, _, new) in enumerate(SCREEN_NAME):
            renamed = renamed.replace(f"\0{index}\0", new)
        if renamed != text:
            open(path, "w", encoding="utf-8").write(renamed)
    target = path.replace("com/example/starter", bundle.replace(".", "/"))
    target = os.path.join(os.path.dirname(target), os.path.basename(target).replace("Starter", type_name))
    if target != path and path not in SKIP:
        if os.path.dirname(target):
            os.makedirs(os.path.dirname(target), exist_ok=True)
        subprocess.run(["git", "mv", path, target], check=True)

# O `make lang-check` reprova português no código, e o nome do app pode ser português. Só ele
# entra como exceção: o nome inteiro como locução, e cada parte do identificador.
def words(name):
    return [w.lower() for w in re.findall(r"[A-Z]+(?=[A-Z][a-z])|[A-Z]?[a-z]+|[A-Z]+", name)]

allowed = {" ".join(words(type_name)), " ".join(words(re.sub(r"[^A-Za-z0-9]", " ", plain))), slug}
allowed |= {" ".join(words(part)) for part in re.split(r"[./]", bundle + "/" + module)}
with open("scripts/lang-check/exceptions.txt", "a", encoding="utf-8") as f:
    f.write("\n# Project name (scripts/rename-project.sh).\n")
    f.writelines(sorted(f"{name}\n" for name in allowed if len(name) > 2))
PY

# Já serviu: num projeto com nome próprio, os dois só confundem (o CI pula o que não existe).
git rm -q --force scripts/rename-project.sh scripts/rename-project-test.sh

# A ordem dos imports mudou com o nome do módulo.
if command -v gofmt >/dev/null 2>&1; then gofmt -w backend; fi
echo "done. Check with: git diff --stat && make be-test android-test ios-test"
