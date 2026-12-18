## O que mudou

<!-- Uma frase por mudança, do ponto de vista de quem usa o app. -->

## Como se verificou

<!--
O que foi rodado, e o resultado. O CI cobre `make be-test`, `make be-lint`, o
smoke, os testes de iOS e Android e os links da documentação — aqui vai o que
**ele não vê**: aparelho físico, produção, migração aplicada à mão, cenário que
só existe com credencial.
-->

- [ ] `make smoke` (o servidor não sobe sozinho: `make be-run` antes)
- [ ] conferido no aparelho, quando a mudança é visível

## O que retestar no notebook

<!--
Se a mudança é visível para quem usa o app, acrescente um YAML em
`backend/testnotebook/touched/` (o nome da branch serve) com os casos a
retestar — ids ou `<aba>.*`. O `make test-impact` mostra quais abas o diff
toca. Mudança sem efeito na tela: escreva "nada".
-->

## O que ficou de fora

<!-- Pendência que este PR cria ou não resolve. Se não há, escreva "nada". -->
