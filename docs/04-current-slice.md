# 4 — A fatia atual

**Leia este arquivo primeiro ao começar uma sessão.** Ele é um painel, não um diário: diz onde estamos e aponta
para onde mora o detalhe. É **reescrito** a cada fatia, nunca acrescentado.

## Onde estamos

- **Fatia em andamento:** nenhuma. O repositório acabou de sair do template, com a fatia de exemplo
  ([0.1](slices/0.1-notes.md)). Copie o [modelo](slices/TEMPLATE.md) para começar a primeira.
- **Produção:** ainda não publicada.
- **Última migração:** 0006.

## Onde mora cada coisa

| o quê | onde | quando ler |
|---|---|---|
| Colocar no ar: servidor, Apple, limites | [`going-live.md`](going-live.md) | no primeiro deploy e no primeiro envio |
| Pendências, uma por arquivo | [`pending/README.md`](pending/README.md) | ao pegar uma pendência: só o arquivo dela |
| Convenções | [`conventions.md`](conventions.md) | quando o assunto aparecer |
| O que só o aparelho responde | o test notebook, em `backend/testnotebook/cases/` | fatia nova acrescenta casos **lá** |
| O plano e as fatias fechadas | [`03-roadmap.md`](03-roadmap.md) | uma linha por fatia |
| Roteiro de cada fatia | [`slices/`](slices/) | quando a fatia for o assunto |
| Decisões de desenho | [`adr/`](adr/) | quando a decisão for o assunto |
| Histórico | [`history/`](history/) | arquivo morto, não leia por padrão |

## Ao fechar uma fatia

1. O **roteiro** dela recebe o detalhe: o que entrou, as sabotagens, o que ficou de fora.
2. O **roadmap** ganha **uma linha**, não uma seção.
3. **Este arquivo é reescrito**: nada do que era da fatia anterior fica aqui.
4. Pendência fechada troca de estado no arquivo dela e de tabela no [`pending/README.md`](pending/README.md).
5. `make docs-check` confere os links **e** os tetos.
