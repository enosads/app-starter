# ADR 09 — Os modelos dos apps saem do contrato

> **Status**: aceita

Escritos à mão, os modelos existem três vezes: no Go, no Swift e no Kotlin. Com o tempo viram dois arquivos de milhares
de linhas que só se atualizam juntos, e o erro de cópia só aparece no aparelho. É o tipo de trabalho que máquina faz
melhor.

## 1. A fonte é o OpenAPI

O Huma já descreve cada rota. O `go run ./cmd/openapi` escreve o contrato sem subir servidor nem banco, e o
`scripts/gen-models.py` gera dele o `GeneratedModels.swift` e o `GeneratedModels.kt`. Os dois são commitados: quem abre
o app no Xcode não precisa do Go. O check `test-backend` reprova se um deles não é o que sairia agora.

## 2. O app diz o que quer

O `backend/app-models.json` lista os schemas que entram e o nome de cada um no app. Campo que o app não lê vai em
`omit`. Não é economia: campo listado e obrigatório que falte na resposta derruba a leitura inteira.

## 3. Regra de app mora fora

O gerado só tem dado. O que o app acrescenta (`User.can`, um texto derivado) é extensão, no `Models.swift` e no
`Models.kt`.

## 4. Argumento nomeado, sempre

A ordem dos campos segue a struct do Go, e mudar a struct muda a ordem. Dois `String` trocados compilam: foi assim que
a senha atual quase foi no lugar da nova. O Swift já obriga o nome; no Kotlin é regra.

## 5. Por que um gerador próprio

Os geradores prontos trazem o cliente inteiro, e aqui o cliente é nosso: é ele que renova a sessão (ADR 05). O que
falta é só o dado, e isso cabe num script curto. Tipo que ele não conhece para a geração com o nome do campo, em vez de
adivinhar.

## O que fica de fora

As rotas. O caminho e o portão de cada uma seguem escritos no app, e o `PublicRoutesTest` confere os dois.
