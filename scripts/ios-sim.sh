#!/usr/bin/env bash
# Imprime o udid de um simulador de iPhone disponível.
#
# Existe porque `-destination 'name=iPhone 17'` amarra o teste a um modelo: aqui
# ele existe, no runner do GitHub pode não existir, e no ano que vem não existe
# em lugar nenhum. O erro do xcodebuild nesse caso é uma parede de destinos
# possíveis que não diz "escolha outro nome".
#
# A escolha é a mais nova entre as disponíveis, e o critério é este: o simulador
# antigo não prova nada sobre o iOS que as pessoas têm. Entre iPhones do mesmo
# runtime, o mais simples (sem "Pro"/"Max"/"Air") ganha — é o aparelho mediano,
# e é o mais rápido de subir.
#
# Usado pelo `make ios-test` e pelo job `test-ios` do `ci.yml`: local e CI param de
# divergir, que é a condição para o vermelho do CI significar alguma coisa.
set -euo pipefail

xcrun simctl list --json devices available | python3 -c '
import json
import re
import sys

devices = json.load(sys.stdin)["devices"]


def version(runtime):
    # "com.apple.CoreSimulator.SimRuntime.iOS-27-0" -> (27, 0). Só maior.menor:
    # a imagem `xcode-27` do GitHub traz o iPhone Duo num runtime à parte, e foi
    # ele o escolhido no primeiro CI nela, no lugar do iPhone 17 do mesmo iOS. Um
    # sufixo a mais no identificador do runtime explicaria isso; por isso o log
    # abaixo imprime o runtime junto com o aparelho.
    parts = runtime.rsplit(".", 1)[-1].split("-")[1:]
    return tuple(int(p) for p in parts if p.isdigit())[:2]


def weight(name):
    # 0 para o modelo liso ("iPhone 17"), 1 para as variantes ("17 Pro", "17e",
    # "Air", "Duo"): menor é melhor. O liso é o aparelho mediano e o mais rápido
    # de subir; as variantes não mudam nada do que este teste verifica.
    return 0 if re.fullmatch(r"iPhone \d+", name) else 1


candidates = [
    (version(rt), -weight(d["name"]), d["name"], d["udid"], rt)
    for rt, ds in devices.items()
    if "iOS" in rt
    for d in ds
    if d.get("isAvailable") and "iPhone" in d["name"]
]
if not candidates:
    sys.exit("nenhum simulador de iPhone disponível — abra o Xcode e baixe um runtime de iOS")

_, _, name, udid, runtime = max(candidates)
print(udid)
sys.stderr.write(f"simulador: {name} ({udid}), runtime {runtime}\n")
'
