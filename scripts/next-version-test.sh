#!/usr/bin/env bash
# Prova o `next-version.sh` num repositório descartável.
#
#   scripts/next-version-test.sh
set -uo pipefail

SCRIPT=$(cd "$(dirname "$0")" && pwd)/next-version.sh
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
cd "$TMP" || exit 1
git init -q .
git config user.email test@example.com
git config user.name test
git config commit.gpgsign false
git config tag.gpgsign false

failures=0
count=0

commit() { # commit <pasta> <título>
  mkdir -p "$1"
  count=$((count + 1))
  echo "$count" >"$1/file"
  git add -A
  git commit -qm "$2"
}

expect() { # expect <nome> <versão|erro> [versão escolhida]
  local name=$1 expected=$2 actual
  shift 2
  actual=$("$SCRIPT" "$@" 2>/dev/null) || actual=error
  if [ "$actual" = "$expected" ]; then
    echo "  ok: $name"
  else
    echo "  FAILED: $name — want $expected, got $actual"
    failures=$((failures + 1))
  fi
}

commit ios "feat: start"
expect "with no tag at all, stops instead of making one up" error
git tag app-v0.1.0
commit ios "ci: small tweak"
expect "only small fixes bump the last number" 0.1.1
git tag app-v0.2.0

expect "nothing new in ios/ still does not repeat the version" 0.2.1
commit backend "feat: server only"
expect "a feat outside ios/ does not count" 0.2.1
commit ios "fix: a fix"
commit ios "refactor: feat: in the middle of the title does not count"
expect "fix and refactor bump the last number" 0.2.1
commit ios "feat: new screen"
commit ios "fix: another fix"
expect "a feat in between bumps the middle number and resets the last" 0.3.0
git tag app-v0.3.0

commit ios "feat!: breaking"
expect "a breaking change in 0.x stays at zero" 0.4.0
git tag app-v0.9.0
commit ios "feat(chat): with scope"
expect "0.10 comes after 0.9" 0.10.0
git tag app-v0.10.0
commit ios "fix: x"
expect "0.10 is greater than 0.9" 0.10.1

expect "a version lower than the last is refused" error 0.9.5
expect "a repeated version is refused" error 0.10.0
expect "a malformed version is refused" error 1.0
expect "the launch version is chosen by hand" 1.0.0 1.0.0
git tag app-v1.0.0
commit ios "fix: after the launch"
expect "fix after 1.0.0" 1.0.1
commit ios "feat: after the launch"
expect "feat after 1.0.0" 1.1.0
commit ios "refactor!: breaking"
expect "a breaking change after 1.0.0 bumps the first number" 2.0.0

[ "$failures" -eq 0 ] || { echo "$failures scenario(s) failed"; exit 1; }
echo "version numbering: ok"
