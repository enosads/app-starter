"""Verificador de links internos da documentação. Ver check-docs-links.sh."""

import os
import re
import subprocess
import sys
import unicodedata

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))

# Blocos de código fora: um exemplo de markdown dentro de ``` não é um link, e
# tratá-lo como link faria a verificação reclamar da própria documentação que
# ensina a escrever links.
FENCE = re.compile(r"^\s{0,3}(```|~~~)")
INLINE_CODE = re.compile(r"`[^`\n]*`")

LINK = re.compile(r"\[(?:[^\]\\]|\\.)*\]\(\s*<?([^)\s>]+)>?(?:\s+\"[^\"]*\")?\s*\)")
HEADING = re.compile(r"^(#{1,6})\s+(.*?)\s*#*\s*$")
HTML_ANCHOR = re.compile(r"<a\s+(?:id|name)=\"([^\"]+)\"")


def without_code(text: str) -> str:
    """Devolve o texto com os blocos cercados trocados por linhas vazias."""
    out, inside, mark = [], False, ""
    for line in text.split("\n"):
        m = FENCE.match(line)
        if m and (not inside or line.strip().startswith(mark)):
            inside, mark = (not inside), (m.group(1) if not inside else "")
            out.append("")
            continue
        out.append("" if inside else line)
    return "\n".join(out)


def slug(title: str) -> str:
    """O id que o GitHub dá a um cabeçalho.

    A regra do `github-slugger`: minúsculas, fora tudo o que não for letra,
    número, marca de acento, `_` ou `-`, e espaço vira hífen. **Sem aparar as
    pontas** — por isso `## Fase 0 — Fundação ✅` vira `fase-0--fundação-`, com
    o hífen duplo do travessão que sumiu e o hífen solto do emoji.

    Aqui a regra está escrita por categoria Unicode, e não com a tabela de
    intervalos do original, que tem doze mil caracteres. Bate em tudo o que a
    documentação usa — português com acento, dígito, emoji, travessão, o `·`
    dos separadores. Se um dia divergir, será num caractere que não está em
    nenhum cabeçalho daqui.
    """
    # A formatação some antes: `**Fase 1**` e `` `sqlc` `` viram Fase 1 e sqlc.
    title = re.sub(r"`([^`]*)`", r"\1", title)
    title = re.sub(r"\*\*|\*", "", title)
    # O `_` só é ênfase na borda de uma palavra. Tirá-lo sempre transformaria
    # `serving_roles` em `servingroles` — e a âncora do GitHub, que mantém o
    # sublinhado, passaria a constar como quebrada.
    title = re.sub(r"(?<![^\W_])_|_(?![^\W_])", "", title)
    # Link dentro do cabeçalho conta só pelo texto.
    title = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", title)
    title = HTML_ANCHOR.sub("", title)
    title = re.sub(r"</?[a-zA-Z][^>]*>", "", title)

    out = []
    for ch in title.lower():
        cat = unicodedata.category(ch)
        if cat[0] in ("L", "M") or cat == "Nd" or ch in ("_", "-"):
            out.append(ch)
        elif ch == " ":
            out.append("-")
    return "".join(out)


def anchors(path: str) -> set:
    """Todos os ids que o GitHub cria naquele arquivo."""
    with open(path, encoding="utf-8") as fh:
        text = without_code(fh.read())

    seen, found = {}, set()
    for line in text.split("\n"):
        for raw in HTML_ANCHOR.findall(line):
            found.add(raw)
        m = HEADING.match(line)
        if not m:
            continue
        base = slug(m.group(2))
        if not base:
            continue
        # Cabeçalho repetido ganha sufixo: o segundo "## Verificação" é
        # `verificação-1`. Sem isto, um link legítimo apareceria como quebrado.
        n = seen.get(base, 0)
        seen[base] = n + 1
        found.add(base if n == 0 else f"{base}-{n}")
    return found

# A segunda passada: a citação que mora dentro de um script.
#
# Os seeds e os `.sql` apontam para doc em **comentário de cabeçalho** — que não
# é link markdown, e cujo citante não é `.md`. São dois motivos independentes
# para a passada de cima não os ver.
#
# Proporcional de propósito: sem âncora e sem link relativo. Acha todo token
# terminado em `.md` e pergunta se ele existe — na raiz, em `docs/`, ou ao lado
# de quem cita. Reclamar só quando **nenhum** dos três existe é o que mantém
# esta passada em zero falso positivo sobre a superfície de hoje.
SCRIPT_CITATION = re.compile(r"[\w./-]+\.md\b")


def check_scripts(problems: list) -> int:
    """Confere os docs citados dentro de `scripts/`. Devolve quantos arquivos leu."""
    files = subprocess.run(
        ["git", "ls-files", "scripts/*"], cwd=ROOT, capture_output=True, text=True, check=True
    ).stdout.split()

    for rel in files:
        path = os.path.join(ROOT, rel)
        try:
            with open(path, encoding="utf-8") as fh:
                text = fh.read()
        except (UnicodeDecodeError, FileNotFoundError):
            # Binário no meio dos scripts não cita doc nenhum, e arquivo
            # versionado que não está em disco é assunto do git, não daqui.
            continue

        for number, line in enumerate(text.split("\n"), 1):
            for target in SCRIPT_CITATION.findall(line):
                candidates = (
                    os.path.join(ROOT, target),
                    os.path.join(ROOT, "docs", target),
                    os.path.join(os.path.dirname(path), target),
                )
                if not any(os.path.exists(c) for c in candidates):
                    problems.append(f"{rel}:{number}: o doc citado não existe: {target}")
    return len(files)


# Os arquivos lidos em toda sessão têm teto, porque documentação só cresce: fechar
# uma fatia acrescenta texto em quatro lugares e não tira de nenhum, e o agente
# relê tudo a cada sessão. O teto não mede qualidade; ele força
# a pergunta "isto é de hoje ou é arquivo morto?" no dia em que o texto entra,
# e não meses depois. Passou do teto: o excesso vai para o roteiro da fatia ou
# para `docs/history/`, nunca o teto para cima.
CEILINGS = {
    "CLAUDE.md": 150,
    "docs/04-current-slice.md": 150,
    "docs/03-roadmap.md": 300,
    "docs/pending/README.md": 120,
}
PENDING_CEILING = 80  # cada `docs/pending/NN-*.md`


def check_ceilings(files: list, problems: list) -> None:
    for rel in files:
        ceiling = CEILINGS.get(rel)
        if ceiling is None and re.match(r"^docs/pending/\d+-[^/]+\.md$", rel):
            ceiling = PENDING_CEILING
        if ceiling is None:
            continue
        with open(os.path.join(ROOT, rel), encoding="utf-8") as fh:
            lines = fh.read().count("\n")
        if lines > ceiling:
            problems.append(
                f"{rel}: {lines} linhas, o teto é {ceiling} — mova o excesso para o "
                "roteiro da fatia ou para docs/history/"
            )


def main() -> int:
    files = subprocess.run(
        ["git", "ls-files", "*.md"], cwd=ROOT, capture_output=True, text=True, check=True
    ).stdout.split()

    cache = {}
    problems = []
    for rel in files:
        path = os.path.join(ROOT, rel)
        with open(path, encoding="utf-8") as fh:
            text = INLINE_CODE.sub("", without_code(fh.read()))

        for number, line in enumerate(text.split("\n"), 1):
            for target in LINK.findall(line):
                if re.match(r"^(https?:|mailto:|tel:|#/)", target):
                    continue

                file, _, anchor = target.partition("#")
                file = file.replace("%20", " ")
                # `Arquivo.swift:120` é a convenção da casa para apontar linha —
                # o terminal e o editor abrem direto. O número não se confere:
                # ele envelhece a cada commit, e um verificador que cobrasse
                # linha exata viraria ruído que se aprende a ignorar. Confere-se
                # o arquivo, que é o que de fato some.
                file = re.sub(r":\d+$", "", file)
                if file:
                    destination = os.path.normpath(
                        os.path.join(os.path.dirname(path), file)
                    )
                    if not os.path.exists(destination):
                        problems.append(
                            f"{rel}:{number}: o arquivo não existe: {file}"
                        )
                        continue
                else:
                    destination = path

                if not anchor or not destination.endswith(".md"):
                    continue
                if destination not in cache:
                    cache[destination] = anchors(destination)
                if anchor not in cache[destination]:
                    where = file or "aqui mesmo"
                    problems.append(
                        f"{rel}:{number}: a âncora #{anchor} não existe em {where}"
                    )

    check_ceilings(files, problems)
    checked = len(files) + check_scripts(problems)

    for p in problems:
        print(p)
    if problems:
        print(f"\n{len(problems)} problema(s) em {checked} arquivos")
        return 1
    print(f"links e tetos da documentação: ok ({checked} arquivos)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
