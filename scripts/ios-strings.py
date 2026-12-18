#!/usr/bin/env python3
"""Mantém o `Localizable.xcstrings` igual aos textos que o compilador encontrou (ADR 11).

    scripts/ios-strings.py            atualiza o catálogo
    scripts/ios-strings.py --check    reprova se falta texto, sobra texto ou falta tradução

Lê o que o último build deixou em `ios/DerivedData`: rode depois do `make ios-test`.
"""

import json
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
CATALOG = ROOT / "ios/App/Resources/Localizable.xcstrings"


def extracted():
    """Os `.stringsdata` do app, de uma arquitetura só. Sobra de arquivo apagado não entra."""
    found = {}
    for path in (ROOT / "ios/DerivedData/Build/Intermediates.noindex").glob("*.build/*/*.build/Objects-normal/*/*.stringsdata"):
        target = path.parents[2].name.removesuffix(".build")
        if target.endswith(("Tests", "Widget")) or path.name == "ExtractedAppShortcutsMetadata.stringsdata":
            continue
        source = json.loads(path.read_text(encoding="utf-8")).get("source", "")
        if source and not pathlib.Path(source).exists():
            continue
        if path.name not in found or path.stat().st_mtime > found[path.name].stat().st_mtime:
            found[path.name] = path
    if not found:
        sys.exit("no build found: run `make ios-test` first")
    return list(found.values())


def values(text):
    return sorted(re.findall(r"%(?:\d+\$)?(?:@|l*[dfu]|\.\d+f)", text))


def untranslated(catalog):
    """Cada idioma do catálogo tem todos os textos, com os mesmos valores dentro."""
    strings = {k: v for k, v in catalog["strings"].items() if v.get("shouldTranslate", True) and re.search(r"[^\W\d_]{2}", k)}
    languages = {lang for v in strings.values() for lang in v.get("localizations", {})} - {catalog["sourceLanguage"]}
    for lang in sorted(languages):
        for key, entry in strings.items():
            unit = entry.get("localizations", {}).get(lang)
            if unit is None:
                yield f"{lang}: no translation for {key!r}"
            elif (text := unit.get("stringUnit", {}).get("value")) is not None and len(values(text)) != len(values(key)):
                yield f"{lang}: the values differ in {key!r}"


def main():
    with tempfile.TemporaryDirectory() as folder:
        fresh = pathlib.Path(folder) / CATALOG.name
        shutil.copy(CATALOG, fresh)
        subprocess.run(
            ["xcrun", "xcstringstool", "sync", str(fresh), "--stringsdata", *map(str, extracted())], check=True,
        )
        before, after = (json.loads(p.read_text(encoding="utf-8")) for p in (CATALOG, fresh))
        stale = sorted(k for k, v in after["strings"].items() if v.get("extractionState") == "stale")
        if "--check" not in sys.argv:
            for key in stale:
                del after["strings"][key]
            CATALOG.write_text(json.dumps(after, ensure_ascii=False, indent=2, separators=(",", " : ")) + "\n", encoding="utf-8")
            print(f"{CATALOG.relative_to(ROOT)}: {len(after['strings'])} texts")
            return
        problems = [f"not in the catalog: {k!r}" for k in sorted(set(after["strings"]) - set(before["strings"]))]
        problems += [f"no longer used: {k!r}" for k in stale]
        problems += untranslated(before)
        if problems:
            sys.exit("\n".join([*problems, "\nrun `make ios-strings` and translate what is missing"]))
        print(f"ios-strings: ok ({len(before['strings'])} texts)")


if __name__ == "__main__":
    main()
