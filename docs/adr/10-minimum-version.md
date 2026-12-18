# ADR 10 — A versão mínima do app

> **Status**: aceita

App instalado não se atualiza porque o servidor mudou. Sem um jeito de aposentar versões, todo campo e toda rota vivem
para sempre. E esse jeito tem de existir **desde a primeira versão publicada**: a que saiu sem ele nunca vai obedecer.

## 1. O servidor diz, o app obedece

O `GET /v1/app`, que o app busca ao abrir e ao voltar do segundo plano, traz `ios.min_version` e `android.min_version`.
Abaixo dela, uma tela de "atualize" toma o lugar do app, com o botão da loja. A comparação é número a número.

São variáveis do servidor: `MIN_IOS_VERSION`, `IOS_STORE_URL`, `MIN_ANDROID_VERSION` e `ANDROID_STORE_URL`. Vazias, nenhuma
versão é recusada. Valor que não é versão impede o servidor de subir.

## 2. Falha não tranca

Sem rede, ou com o `/v1/app` fora do ar, o app segue aberto. Só uma resposta que diz o mínimo fecha a porta.

## 3. Suba só depois de a nova estar na loja

Antes disso a pessoa fica presa numa tela que manda instalar o que não existe. No iPhone a revisão leva dias, e cada
plataforma tem o seu número por causa disso.

## 4. E o contrário: o app na frente do servidor

O servidor recusa campo que não conhece. Quando **tudo** o que ele recusou foi isso, o app diz que o servidor está
atrasado, e não "dados inválidos". O `TestUnknownFieldMessage` prende o texto que os dois apps reconhecem.
