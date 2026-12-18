# ADR 03 — O caderno de testes: os casos no repositório, as marcas no banco, a entrada pelo app

> **Status**: aceita

O smoke prova o contrato da API, e o teste de unidade prova a lógica. Sobra o que só a mão descobre: o teclado que tapa
o campo, a rede que cai no meio, o texto que ninguém entende. Isso pede uma lista de casos que **uma pessoa que não é
técnica** consiga seguir no celular, e que não envelheça longe do código.

## 1. O caso mora no repositório; o resultado mora no banco

Os casos são YAML em `backend/testnotebook/cases/`, um arquivo por aba, embutidos no binário.

- O caso muda **no mesmo PR** que muda a funcionalidade, e passa pela mesma revisão.
- O `id` é permanente: é a chave da marca. A marca guarda também o hash do texto. Se o caso mudou depois, a página diz
  que ele mudou, em vez de herdar um "aprovado" de outro texto.
- Um teste valida o catálogo: id único, passos e resultado preenchidos, `paths:` que existem, e todo `RF-` citado
  existindo nos [requisitos](../01-requirements.md).

```yaml
- id: notes.publish
  title: Publicar um aviso
  platforms: [ios, android]
  audience: everyone                 # ou technical
  needs: ["permission:publish"]      # o que preparar antes
  requirements: [RF-07]
  steps:
    - Na aba Avisos, toque no botão de mais.
    - Escreva um título e um texto e toque em Publicar.
  expected: A folha fecha e o aviso novo aparece no topo da lista.
```

**Por que não uma planilha ou o Notion:** ficam longe do código que testam, e em um mês descrevem outro app.

## 2. A rodada e as quatro marcas

Uma **rodada** tem nome e os números de build. A marca é por caso, plataforma e pessoa:

| marca | quer dizer | comentário |
|---|---|---|
| aprovado | fez o esperado | opcional |
| erro | o app errou | obrigatório, com até 3 fotos |
| bloqueado | não deu para testar | opcional: o que faltou |
| caso a revisar | o **texto** está errado, e não o app | obrigatório |

O painel cruza aba e plataforma. Rodada fechada é só leitura. Cada caso mostra a sua marca da rodada anterior.

## 3. A entrada é pelo app

Quem tem a permissão `tests` vê "Caderno de testes" no perfil. O app pede um código de uso único, que vale 60 segundos, e
abre o navegador em `/app/testes/entrar?codigo=…`. O servidor troca o código por um cookie `HttpOnly`, que só vale em
`/app/testes`.

- **Não há senha no site:** seria uma segunda porta de login para manter.
- **Não há link pessoal:** a marca precisa dizer quem testou, e um link vazado marcaria em nome de outro.

As páginas são HTML gerado no servidor, **sem JavaScript**, com CSP que o proíbe. Todo envio confere a origem.

## 4. O PR diz o que retestar

Cada aba declara em `paths:` o código que a implementa. Cada PR acrescenta um YAML em
[`backend/testnotebook/touched/`](../../backend/testnotebook/touched/README.md) com os casos que a mudança afeta. No CI, o
job `rules` junta a declaração, os casos de texto mudado e as abas tocadas pelo diff. Id errado reprova; esquecimento só
avisa.

Quando o deploy leva a declaração ao ar, as marcas anteriores a ela aparecem como **a retestar**.

## 5. O erro marcado vira PR em rascunho

Opcional. Com as credenciais no lugar, a marca que **passa** para "erro" ou "caso a revisar" entra numa fila, que dispara
o `test-notebook-fix.yml`. Um agente lê o caso e o comentário, procura a causa e abre um PR em rascunho. Sem achar, abre
uma issue com o que investigou.

As travas: ele não faz merge, há um teto por dia contado no backend, remarcar o mesmo erro não repete, e o comentário de
quem testou entra como **dado**, num arquivo, nunca como instrução nem pelo shell.
