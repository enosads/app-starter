#!/usr/bin/env bash
# Deixa o repositório do GitHub como o template espera (ADR 01). O GitHub não copia isto ao
# criar um repositório a partir dele.
#
#   scripts/setup-github.sh            # aplica no repositório desta pasta (precisa do `gh`)
#   scripts/setup-github.sh --check    # só confere se os sete checks existem no ci.yml
#
# O que muda: merge só por squash com o título do PR (é dele que sai a versão do app), branch
# apagada depois do merge, e a `main` exigindo PR e os sete checks, inclusive do dono.
# Pode rodar de novo: o resultado é o mesmo.
set -euo pipefail
cd "$(dirname "$0")/.."

CHECKS=(test-backend smoke lint build test-ios check rules)

fail() { echo "error: $*" >&2; exit 1; }

# Check exigido que não existe nunca reporta, e trava todo merge para sempre.
# O nome do check é o `name:` do job, ou a chave dele.
for name in "${CHECKS[@]}"; do
  grep -qE "^(  $name:|    name: $name)\$" .github/workflows/ci.yml || fail "there is no job called '$name' in ci.yml"
done
if [ "${1:-}" = "--check" ]; then
  echo "ok: the required checks exist in ci.yml"
  exit 0
fi
[ $# -eq 0 ] || fail "unknown option: $1"

command -v gh >/dev/null || fail "install gh and run 'gh auth login'"
REPO=$(gh repo view --json nameWithOwner -q .nameWithOwner)
VISIBILITY=$(gh repo view --json visibility -q .visibility)
echo "repository: $REPO ($VISIBILITY)"

gh api -X PATCH "repos/$REPO" \
  -F allow_squash_merge=true -F allow_merge_commit=false -F allow_rebase_merge=false \
  -F delete_branch_on_merge=true \
  -f squash_merge_commit_title=PR_TITLE -f squash_merge_commit_message=COMMIT_MESSAGES >/dev/null
echo "ok: squash merge only, with the PR title; merged branches are deleted"

if ! answer=$(python3 - "${CHECKS[@]}" <<'PY' | gh api -X PUT "repos/$REPO/branches/main/protection" --input - 2>&1
import json
import sys

print(json.dumps({
    # `strict` desligado: com ele, cada merge obrigaria os outros PRs a rodar tudo de novo.
    # 15368 é o GitHub Actions: só ele pode reportar estes checks.
    "required_status_checks": {
        "strict": False,
        "checks": [{"context": name, "app_id": 15368} for name in sys.argv[1:]],
    },
    "enforce_admins": True,
    "required_pull_request_reviews": {"required_approving_review_count": 0},
    "restrictions": None,
}))
PY
); then
  echo "$answer" >&2
  if grep -q 'Upgrade to GitHub' <<<"$answer"; then
    fail "branch protection in a private repository needs a paid plan (GitHub Pro)"
  fi
  fail "the main branch is NOT protected"
fi
echo "ok: main requires a pull request and ${#CHECKS[@]} checks"

if [ "$VISIBILITY" != "PUBLIC" ]; then
  cat <<'NOTE'

warning: in a private repository the CI spends your GitHub Actions quota, and the iPhone tests
count 10 times. When it runs out, the checks fail without running and no pull request can be
merged. See docs/going-live.md, "The limits".
NOTE
fi
