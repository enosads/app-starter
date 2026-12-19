# ADR 05 — A sessão morre num lugar só, e a tela não se esvazia

> **Status**: aceita

A sessão pode acabar sem ninguém pedir: senha trocada em outro aparelho, refresh token vencido, Keychain que recusou a
gravação. Se cada tela tratar isso, cada uma trata de um jeito, e a comum é a pior: um erro genérico que se repete até a
pessoa reinstalar o app.

## 1. Só o cliente de rede decide

O `APIClient` (iOS) e o `AuthRepository` (Android) são os únicos que conhecem o token. São três os motivos que matam a
sessão, e passam todos por um `expireSession()` privado:

1. o servidor **recusou** o refresh token (401);
2. a credencial guardada sumiu;
3. a sessão nova veio, e o aparelho não conseguiu guardá-la.

## 2. O que **não** mata a sessão

Falta de rede, 500, corpo que não se entende. São transitórios, e apagar a credencial neles transforma um soluço em
logout. É o erro mais caro desta área, porque só aparece no celular dos outros. Os testes cobrem cada caso nos dois apps.

O servidor tem a outra metade da regra: **401 é só para credencial recusada**. Conta que não se achou porque o banco caiu
é 500; respondida como 401, ela desloga todo mundo numa oscilação.

A renovação é **serializada**: duas ao mesmo tempo usariam o mesmo refresh token, e o servidor leria a segunda como
roubo.

## 3. O cliente anuncia; a raiz da interface mostra

A rede não conhece telas: publica um aviso, e a raiz do app sobe a folha de login **por cima** do que estiver aberto,
dizendo que a sessão expirou. O conteúdo continua atrás. Entrou de novo, a pessoa está onde estava.

Fechar a folha sem entrar é desistir da conta neste aparelho: aí sim a credencial e o cache saem.

## 4. Sair pela porta é outro caminho

Sair, excluir a conta e trocar a senha **não** passam pelo `expireSession()`. Dizer "sua sessão expirou" a quem tocou em
Sair seria mentira.

## A resposta que se perde

O refresh token se troca a cada uso, e o antigo que reaparece era tratado como roubo: derrubava a conta em todos os
aparelhos. Só que a rede também produz esse caso. O servidor troca, a resposta não chega, e o app só tem o antigo.

O que separa os dois é se o **substituto chegou a ser usado**:

| o substituto | o que aconteceu | o servidor |
|---|---|---|
| nunca foi usado | a resposta se perdeu | aposenta o substituto (`superseded`) e entrega outro |
| já foi usado, ou é o próprio aposentado que reaparece | alguém tem uma cópia | derruba todas as sessões |
| não existe: a pessoa saiu ou trocou a senha | token velho num aparelho esquecido | recusa só aquele |

Nunca ficam dois tokens valendo, e por isso a cópia roubada aparece na renovação seguinte. Não há prazo: o app pode
perder a resposta à noite e só tentar de novo de manhã. A troca trava a linha, e renovações simultâneas entram em fila.
