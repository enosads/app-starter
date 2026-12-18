#!/usr/bin/env python3
"""Confere que os identificadores do código estão em inglês.

A regra do repositório é "identificador em inglês, prosa em português": nome de
variável, função, tipo, parâmetro e de arquivo em inglês; comentário, texto de
tela e mensagem em português. Ela se perdeu em várias fatias, e o resgate no
olho não converge. Este verificador olha **só** o que é nome:

- os nós de identificador da árvore sintática (tree-sitter) de Go, Swift,
  Kotlin, Bash e SQL — comentário e string nunca entram, porque não são nós de
  identificador;
- os nomes de arquivo e de pasta versionados.

Cada nome é quebrado em palavras (camelCase, snake_case, kebab-case) e uma
palavra é marcada quando está no dicionário pt-BR e **não** no inglês (os dois
do cspell, sem acento), salvo a lista de exceções do domínio.

Para não nascer vermelho, há uma **baseline** (`scripts/lang-check/baseline.tsv`)
com o que já existia, chaveada por arquivo e nome, sem número de linha — editar
o arquivo não a invalida. Ela só pode **encolher**: nome novo em português
reprova; nome que sumiu também reprova até sair da baseline, senão a vaga
ficaria livre para outro voltar. `--shrink` tira da baseline o que sumiu e
nunca acrescenta nada; acrescentar é editar à mão, e o diff mostra.

Uso: scripts/check-identifier-language.sh [--shrink] [--report] [arquivo...]
"""

from __future__ import annotations

import argparse
import collections
import gzip
import os
import re
import subprocess
import sys
import tarfile
import unicodedata
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CONFIG_DIR = ROOT / "scripts" / "lang-check"
BASELINE = CONFIG_DIR / "baseline.tsv"
EXCEPTIONS = CONFIG_DIR / "exceptions.txt"
CACHE_DIR = ROOT / ".cache" / "lang-check"

# Versões fixadas: trocar qualquer uma muda o que é "palavra portuguesa", e a
# baseline tem de ser refeita no mesmo PR. A chave do cache no CI é o hash
# deste arquivo, então mudar aqui já invalida o cache.
DICT_PT = "@cspell/dict-pt-br@2.4.4"
DICT_EN = "@cspell/dict-en_us@4.4.43"
TRIE_READER = "cspell-trie@10.7.0"

# Fora da varredura: código gerado (o sqlc, e qualquer arquivo com o cabeçalho
# "Code generated ... DO NOT EDIT" da convenção do Go) e o arquivo morto.
EXCLUDED_PREFIXES = (
    "backend/internal/db/sqlc/",
    "docs/history/",
)
GENERATED_HEADER = re.compile(rb"^// Code generated .* DO NOT EDIT\.$", re.MULTILINE)

# Palavras de duas letras são quase todas ambíguas (do, no, as, me…); estas são
# só portuguesas e aparecem coladas em nome composto (`CorDeTexto`).
SHORT_PORTUGUESE = {"de", "da", "das", "dos", "ao", "aos", "em", "na", "nas", "um", "uma"}
MIN_WORD = 3

WORD_RE = re.compile(r"[A-Z]+(?=[A-Z][a-z])|[A-Z]?[a-z]+|[A-Z]+|[0-9]+")


def strip_accents(word: str) -> str:
    decomposed = unicodedata.normalize("NFD", word.lower())
    return "".join(c for c in decomposed if unicodedata.category(c) != "Mn")


def split_words(name: str) -> list[str]:
    # Sem acento antes de quebrar: `código` viraria `c` + `digo`. E `iOS` é uma
    # palavra só — sem isso, `fabricaDoiOS` sai `fabrica`, `doi`, `os`.
    bare = "".join(c for c in unicodedata.normalize("NFD", name) if unicodedata.category(c) != "Mn")
    bare = bare.replace("iOS", "Ios")
    return [w.lower() for w in WORD_RE.findall(bare) if not w.isdigit()]


# ---------------------------------------------------------------- dicionário


def _npm_pack(spec: str, dest: Path) -> Path:
    out = subprocess.run(
        ["npm", "pack", spec, "--silent", "--pack-destination", str(dest)],
        check=True, capture_output=True, text=True,
    ).stdout.strip().splitlines()[-1]
    return dest / out


def _dump_trie(spec: str, member: str, work: Path) -> list[str]:
    tgz = _npm_pack(spec, work)
    with tarfile.open(tgz) as tar:
        tar.extract(f"package/{member}", work / tgz.stem, filter="data")
    trie = work / tgz.stem / "package" / member
    words_txt = work / f"{tgz.stem}.txt"
    subprocess.run(
        ["npx", "--yes", TRIE_READER, "reader", str(trie), "-o", str(words_txt)],
        check=True, capture_output=True,
    )
    return words_txt.read_text(encoding="utf-8").splitlines()


def load_portuguese_only() -> set[str]:
    """As palavras do pt-BR, sem acento e em minúscula, que o inglês não tem.

    O dicionário expandido tem 13 milhões de formas e não cabe no repositório;
    é baixado do npm na primeira execução e guardado em `.cache/lang-check/`.
    """
    key = re.sub(r"[^A-Za-z0-9.]+", "_", f"{DICT_PT}-{DICT_EN}")
    cached = CACHE_DIR / f"pt-only-{key}.txt.gz"
    if not cached.exists():
        print("lang-check: montando o dicionário (só na primeira vez)…", file=sys.stderr)
        work = CACHE_DIR / "build"
        work.mkdir(parents=True, exist_ok=True)
        english = {strip_accents(w.lstrip("~")) for w in _dump_trie(DICT_EN, "en_US.trie.gz", work)}
        portuguese = set()
        for w in _dump_trie(DICT_PT, "pt_BR.trie.gz", work):
            bare = w.lstrip("~")
            if not bare.isalpha():
                continue
            n = strip_accents(bare)
            if n.isascii() and n not in english:
                portuguese.add(n)
        tmp = cached.with_suffix(".tmp")
        with gzip.open(tmp, "wt", encoding="utf-8") as f:
            f.write("\n".join(sorted(portuguese)))
        tmp.rename(cached)
    with gzip.open(cached, "rt", encoding="utf-8") as f:
        return set(f.read().split("\n"))


def load_exceptions() -> tuple[set[str], list[tuple[str, ...]]]:
    """Palavras soltas e locuções (nome próprio de mais de uma palavra)."""
    words, phrases = set(), []
    for line in EXCEPTIONS.read_text(encoding="utf-8").splitlines():
        line = strip_accents(line.split("#", 1)[0].strip())
        if " " in line:
            phrases.append(tuple(line.split()))
        elif line:
            words.add(line)
    return words, phrases


# ---------------------------------------------------------------- árvore


def _languages():
    from tree_sitter import Language
    import tree_sitter_bash
    import tree_sitter_go
    import tree_sitter_kotlin
    import tree_sitter_sql
    import tree_sitter_swift

    go = Language(tree_sitter_go.language())
    swift = Language(tree_sitter_swift.language())
    kotlin = Language(tree_sitter_kotlin.language())
    bash = Language(tree_sitter_bash.language())
    sql = Language(tree_sitter_sql.language())
    # Por extensão: a gramática e os tipos de nó que são nome. Só folhas — o
    # que é comentário ou string nunca é um destes tipos.
    return {
        ".go": (go, {"identifier", "field_identifier", "type_identifier",
                     "package_identifier", "label_name"}),
        ".swift": (swift, {"simple_identifier", "type_identifier"}),
        ".kt": (kotlin, {"identifier"}),
        ".kts": (kotlin, {"identifier"}),
        # No Bash o nome de comando é quase sempre programa de fora (curl, jq);
        # o que é nosso é variável e função declarada.
        ".sh": (bash, {"variable_name", "function_definition.name"}),
        ".sql": (sql, {"identifier"}),
    }


# Renomear uma coluna para o inglês obriga a migração a citar o nome antigo: de
# onde parte, no `up`, e para onde volta, no `down`. Só esse lado é dispensado; o
# outro é nome novo e paga a regra.
RENAME_RE = re.compile(rb"(\bRENAME\s+(?:COLUMN|CONSTRAINT)\s+)(\w+)(\s+TO\s+)(\w+)", re.IGNORECASE)


def without_renamed_names(path: Path, src: bytes) -> bytes:
    """Troca o nome antigo de cada RENAME por `x`, sem mudar o tamanho."""
    if path.name.endswith(".up.sql"):
        return RENAME_RE.sub(lambda m: m[1] + b"x" * len(m[2]) + m[3] + m[4], src)
    if path.name.endswith(".down.sql"):
        return RENAME_RE.sub(lambda m: m[1] + m[2] + m[3] + b"x" * len(m[4]), src)
    return src


def identifiers(path: Path, language, kinds: set[str]):
    """Gera (nome, linha) de cada nó de identificador do arquivo."""
    from tree_sitter import Parser

    src = path.read_bytes()
    if GENERATED_HEADER.search(src[:2048]):
        return
    src = without_renamed_names(path, src)
    tree = Parser(language).parse(src)
    stack = [tree.root_node]
    while stack:
        node = stack.pop()
        if node.type == "function_definition" and "function_definition.name" in kinds:
            name = node.child_by_field_name("name")
            if name is not None:
                yield src[name.start_byte:name.end_byte].decode(), name.start_point[0] + 1
        elif node.child_count == 0 and node.type in kinds:
            yield src[node.start_byte:node.end_byte].decode(errors="replace"), node.start_point[0] + 1
        stack.extend(node.children)


# ---------------------------------------------------------------- varredura


def tracked_files() -> list[str]:
    out = subprocess.run(["git", "ls-files", "-z"], cwd=ROOT, check=True,
                         capture_output=True).stdout
    return [p for p in out.decode().split("\0") if p and not p.startswith(EXCLUDED_PREFIXES)]


# Pastas que não pagam a regra do arquivo tocado: os ADRs se renomeiam todos
# juntos ou nenhum, os roteiros num PR só de docs, e `pedido/` é
# provisório e vai ser apagado.
TOUCHED_EXEMPT = ("docs/", "pedido/")


def touched_files(base: str) -> list[str]:
    """Arquivos que esta branch criou, alterou ou renomeou desde `base`, mais os
    não commitados — o caminho de **agora**, que é o que tem de estar em inglês."""
    def git(*args):
        return subprocess.run(["git", *args], cwd=ROOT, check=True,
                              capture_output=True).stdout.decode().split("\0")
    files = set(git("diff", "-z", "--name-only", "--diff-filter=ACMR", f"{base}...HEAD"))
    files |= set(git("diff", "-z", "--name-only", "--diff-filter=ACMR", "HEAD"))
    return sorted(f for f in files if f and not f.startswith(EXCLUDED_PREFIXES + TOUCHED_EXEMPT))


def check_touched(base: str, baseline) -> int:
    """A baseline guarda o nome antigo para ninguém ser obrigado a renomear o
    repositório inteiro de uma vez; ela não é licença para mexer no arquivo e
    deixar o nome. Quem altera o arquivo, renomeia no mesmo PR (CLAUDE.md)."""
    named = {path for (path, kind, _name) in baseline if kind == "file"}
    stale = [f for f in touched_files(base) if f in named]
    if not stale:
        return 0
    print("Arquivo alterado com nome em português — renomeie no mesmo PR (CLAUDE.md:")
    print("todo arquivo em que você mexer sai no padrão), e re-chaveie a baseline:")
    for f in stale:
        print(f"  {f}")
    return 1


class Checker:
    def __init__(self):
        self.portuguese = load_portuguese_only()
        self.exceptions, self.phrases = load_exceptions()

    def flagged(self, name: str) -> list[str]:
        parts = split_words(name)
        skip = set()
        for phrase in self.phrases:
            n = len(phrase)
            for i in range(len(parts) - n + 1):
                if tuple(parts[i:i + n]) == phrase:
                    skip.update(range(i, i + n))
        hits = []
        for i, w in enumerate(parts):
            if i in skip or w in self.exceptions:
                continue
            if w in SHORT_PORTUGUESE or (len(w) >= MIN_WORD and w in self.portuguese):
                hits.append(w)
        return hits


def scan(checker: Checker, files: list[str]):
    """Devolve {(arquivo, tipo, nome): [linhas]} e as palavras de cada nome."""
    languages = _languages()
    found: dict[tuple[str, str, str], list[int]] = collections.defaultdict(list)
    words: dict[tuple[str, str, str], list[str]] = {}
    memo: dict[str, list[str]] = {}

    def note(key, line, name):
        hits = memo.get(name)
        if hits is None:
            hits = memo[name] = checker.flagged(name)
        if hits:
            found[key].append(line)
            words[key] = hits

    seen_dirs = set()
    for rel in files:
        parts = rel.split("/")
        for i in range(len(parts) - 1):
            d = "/".join(parts[: i + 1])
            if d not in seen_dirs:
                seen_dirs.add(d)
                note((d, "dir", parts[i]), 0, re.sub(r"\.[^.]*$", "", parts[i]))
        # Na baseline vai o nome sem extensão, que é o que se confere: com a
        # extensão, um nome de .md solto na coluna vira "citação de doc" para
        # o check-docs-links, que lê scripts/ atrás de `*.md`.
        base = parts[-1]
        stem = base.split(".", 1)[0] if not base.startswith(".") else base[1:]
        note((rel, "file", stem), 0, stem)

        ext = os.path.splitext(rel)[1]
        if ext in languages and (ROOT / rel).is_file():
            language, kinds = languages[ext]
            for name, line in identifiers(ROOT / rel, language, kinds):
                note((rel, "id", name), line, name)
    return found, words


def read_baseline() -> dict[tuple[str, str, str], int]:
    entries = {}
    if not BASELINE.exists():
        return entries
    for line in BASELINE.read_text(encoding="utf-8").splitlines():
        if not line or line.startswith("#"):
            continue
        path, kind, name, count = line.split("\t")
        entries[(path, kind, name)] = int(count)
    return entries


BASELINE_HEADER = """\
# Baseline do scripts/check-identifier-language.py.
# Uma linha por nome em português que já existia: arquivo, tipo (id/file/dir),
# nome e quantas vezes aparece no arquivo. Só pode encolher — rode
# `make lang-check-shrink` depois de renomear; nunca acrescente à mão sem
# motivo escrito no PR.
"""


def write_baseline(entries: dict[tuple[str, str, str], int]):
    lines = [f"{p}\t{k}\t{n}\t{c}" for (p, k, n), c in sorted(entries.items()) if c > 0]
    BASELINE.write_text(BASELINE_HEADER + "\n".join(lines) + "\n", encoding="utf-8")


def report(found, words):
    by_lang = collections.Counter()
    by_file = collections.Counter()
    names = {}
    for (path, kind, name), lines in found.items():
        lang = kind if kind != "id" else os.path.splitext(path)[1].lstrip(".")
        by_lang[lang] += 1
        by_file[path] += 1
        names[name] = words[(path, kind, name)]
    print(f"{len(found)} entradas, {len(names)} nomes distintos")
    print("por linguagem:", ", ".join(f"{k} {v}" for k, v in by_lang.most_common()))
    print("arquivos mais carregados:")
    for path, n in by_file.most_common(10):
        print(f"  {n:5d}  {path}")
    words_count = collections.Counter(w for hits in names.values() for w in hits)
    print("palavras mais frequentes:", ", ".join(f"{w} {c}" for w, c in words_count.most_common(40)))


# A sabotagem, versionada: em cada linguagem, o mesmo nome português como
# identificador (tem de reprovar) e só em comentário e string (tem de passar).
SELF_TEST = {
    ".go": ("func listarInscricoes() {}\n",
            "// listarInscricoes devolve as inscrições\nfunc listRegistrations() { _ = \"listarInscricoes\" }\n"),
    ".swift": ("let corDoTexto = 1\n",
               "// corDoTexto é a cor\nlet textColor = \"corDoTexto\"\n"),
    ".kt": ("val corDoTexto = 1\n",
            "// corDoTexto é a cor\nval textColor = \"corDoTexto\"\n"),
    ".sh": ("PEDIDO_ID=1\nconferir_pedido() { :; }\n",
            "# PEDIDO_ID e conferir_pedido ficam no comentário\nORDER_ID=\"PEDIDO_ID\"\n"),
    ".sql": ("ALTER TABLE events ADD COLUMN presencial boolean;\n",
             "-- a coluna presencial virou in_person\nUPDATE events SET kind = 'presencial';\n"),
    # O nome antigo de um RENAME passa; o mesmo nome do lado novo reprova.
    ".up.sql": ("ALTER TABLE events RENAME COLUMN in_person TO presencial;\n",
                "ALTER TABLE events RENAME COLUMN presencial TO in_person;\n"),
    ".down.sql": ("ALTER TABLE events RENAME COLUMN presencial TO in_person;\n",
                  "ALTER TABLE events RENAME COLUMN in_person TO presencial;\n"),
}


def self_test(checker: Checker) -> int:
    work = CACHE_DIR / "selftest"
    work.mkdir(parents=True, exist_ok=True)
    failures = 0
    for ext, (bad, good) in SELF_TEST.items():
        for label, content, expect in (("identifier", bad, True), ("allowed", good, False)):
            path = work / f"sample{ext}"
            path.write_text(content, encoding="utf-8")
            found, _ = scan(checker, [str(path.relative_to(ROOT))])
            ok = bool(found) == expect
            failures += not ok
            verdict = "reprova" if found else "passa"
            print(f"  {'ok ' if ok else 'ERRO'} {ext:9s} {label:10s} {verdict}")
            path.unlink()
    if failures:
        print(f"self-test: {failures} caso(s) errado(s)")
    return 1 if failures else 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    ap.add_argument("--shrink", action="store_true",
                    help="tira da baseline o que já não existe (nunca acrescenta)")
    ap.add_argument("--report", action="store_true", help="resumo por linguagem e arquivo")
    ap.add_argument("--write-baseline", action="store_true",
                    help="reescreve a baseline com o estado atual (só na criação ou troca de dicionário)")
    ap.add_argument("--self-test", action="store_true",
                    help="a sabotagem: nome português reprova, o mesmo em comentário passa")
    ap.add_argument("--touched", metavar="BASE",
                    help="reprova arquivo alterado desde BASE cujo nome ainda está na baseline")
    ap.add_argument("files", nargs="*", help="confere só estes arquivos, sem baseline (para teste)")
    args = ap.parse_args()

    checker = Checker()

    if args.self_test:
        return self_test(checker)
    if args.files:
        found, words = scan(checker, [f for f in args.files])
        for (path, kind, name), lines in sorted(found.items()):
            print(f"{path}:{lines[0]}: {name} ({', '.join(words[(path, kind, name)])})")
        return 1 if found else 0

    found, words = scan(checker, tracked_files())
    current = {k: len(v) for k, v in found.items()}

    if args.report:
        report(found, words)
        return 0
    if args.write_baseline:
        write_baseline(current)
        print(f"baseline reescrita: {len(current)} entradas")
        return 0

    baseline = read_baseline()
    grew = [(k, current[k], baseline.get(k, 0)) for k in current if current[k] > baseline.get(k, 0)]
    shrank = [(k, current.get(k, 0), baseline[k]) for k in baseline if current.get(k, 0) < baseline[k]]

    if args.shrink:
        for k, now, _ in shrank:
            baseline[k] = now
        write_baseline(baseline)
        print(f"baseline: {len(shrank)} entradas encolheram")
        shrank = []

    status = 0
    if grew:
        status = 1
        print("Nome novo em português (identificador em inglês, prosa em português — CLAUDE.md):")
        for (path, kind, name), now, before in sorted(grew):
            where = f"{path}:{found[(path, kind, name)][0]}" if kind == "id" else path
            extra = f" ({now} ocorrências, baseline {before})" if before else ""
            print(f"  {where}: {name} — {', '.join(words[(path, kind, name)])}{extra}")
        print("Se a palavra é do domínio e não tem tradução, ela entra em scripts/lang-check/exceptions.txt.")
    if shrank:
        status = 1
        print("A baseline tem nomes que já saíram — rode `make lang-check-shrink` e versione o resultado:")
        for (path, kind, name), now, before in sorted(shrank)[:30]:
            print(f"  {path}: {name} ({before} → {now})")
        if len(shrank) > 30:
            print(f"  … e mais {len(shrank) - 30}")
    if args.touched:
        status |= check_touched(args.touched, baseline)
    if status == 0:
        print(f"lang-check: ok ({sum(current.values())} ocorrências na baseline, nenhuma nova)")
    return status


if __name__ == "__main__":
    sys.exit(main())
