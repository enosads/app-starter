# ADR 07 — Cache de leitura: o retrato da última tela

> **Status**: aceita

Sem internet, o app abria vazio. A pergunta era quanto construir para resolver isso.

## 1. Um arquivo JSON, e não um banco

Guarda-se **o que a tela desenhou por último**, inteiro, no diretório de cache do sistema. Não há consulta a fazer, nem
fila de escrita, nem conflito a resolver. Banco local traria migração no aparelho e uma segunda fonte da verdade.

Perder o arquivo volta ao comportamento de antes: tela vazia sem rede. Por isso nada ali lança erro.

## 2. Disco primeiro, rede por cima

O retrato aparece na hora e a rede o substitui. Se a rede falhar, uma **faixa** diz que aquilo é o que a pessoa viu, e
quando: "Sem conexão — mostrando o que você viu hoje às 19h". Com algo na tela, a faixa toma o lugar da linha de erro.

"Sem conexão" só quando o pedido não saiu do aparelho. Servidor que demora é "Não foi possível atualizar": dizer que falta
internet a quem está com sinal cheio é mentir sobre o que se sabe.

## 3. As regras pequenas

- **Validade de 7 dias, em valor absoluto.** Data no futuro é relógio que andou para trás, e seria servida para sempre.
- **O cursor não vai para o disco.** Ele é posição numa lista que o servidor segura. Sem rede, não há "carregar mais".
- **Gravação atômica.** App morto no meio da escrita não deixa arquivo pela metade.
- **Há um número de versão do formato.** Subi-lo descarta o guardado, o que é mais barato que migrar.

## 4. O que apaga

**Toda porta que deixa a conta** (sair, excluir, desistir do login) e também a entrada, porque o retrato de visitante mostra
menos. A sessão expirada **não** apaga: a tela continua atrás da folha ([ADR 05](05-expired-session.md)).

## 5. O que ele não é

Não serve para escrever sem internet. Publicar, apagar e marcar continuam exigindo rede. Se o app precisar disso, é outra
decisão.
