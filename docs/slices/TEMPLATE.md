# Fatia N.N — Título

**Estado:** em andamento · **Aberta em:** AAAA-MM-DD

## Para quê

O problema, do ponto de vista de quem usa. Duas ou três frases.

## O que entra

| Lado | O quê |
|---|---|
| Backend | migração, rotas, permissão |
| iOS | telas |
| Android | as mesmas telas |
| Notebook | os casos novos |

## O que fica de fora

E por quê. É a seção que evita a conversa de novo no meio do caminho.

## Decisões

As pequenas, aqui mesmo. A que tem alternativa descartada e custo para voltar atrás vira [ADR](../adr/).

## Ordem

1. Requisito no [`01-requirements.md`](../01-requirements.md), com número novo.
2. Migração, queries, handler, teste e smoke.
3. iOS e Android, com os testes de paridade verdes.
4. Casos no notebook e o arquivo em `backend/testnotebook/touched/`.
5. Roadmap, `04` e pendências.

## Sabotagens

O que foi quebrado de propósito, e qual teste caiu. Sabotagem que não derrubou nada é um teste que falta.

| O que se quebrou | O que reprovou |
|---|---|

## Como ficou

Escrito ao fechar: o que mudou em relação ao plano e o que virou pendência.
