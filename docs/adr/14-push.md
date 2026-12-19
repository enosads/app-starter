# ADR 14 — Notificações push, direto com a Apple e o Google

## O problema

O template não tinha notificação, e ela mexe em tudo ao mesmo tempo: servidor, os dois apps, a assinatura e os segredos.
Deixada para depois, sai às pressas.

## A decisão

1. **O servidor fala direto com os dois provedores.** A Apple recebe um POST HTTP/2 com um JWT, e o Google, um POST com um
   token OAuth. O iPhone não leva SDK nenhum; no Android o Firebase é obrigatório, e entra só a parte de mensagens.
2. **Publicar enfileira, e um worker envia.** A fila é uma tabela. A linha se remarca ao ser pega, com a espera dobrando a
   partir de 30 segundos: queda no meio do envio não perde nada. Na sexta falha, desiste. O preço é poder entregar duas
   vezes se o processo cair entre enviar e gravar.
3. **O aparelho é da última conta que entrou nele.** Sair da conta, trocar a senha, redefini-la e excluir a conta tiram o
   aparelho da lista. Quem ficou logado volta a se registrar na abertura seguinte.
4. **O ambiente da Apple se descobre sozinho.** App instalado pelo Xcode tem token de `sandbox`, e o da loja, de
   `production`. O servidor tenta um, depois o outro, e guarda o que funcionou.
5. **A permissão só se pede quando a pessoa toca em "Turn on notifications".** O iOS pergunta uma vez na vida.
6. **Cada plataforma liga com a credencial dela.** Sem credencial nada se enfileira, o worker não sobe (e não é vigiado), e o
   `GET /v1/app` não lista a plataforma em `push_platforms`: o app nem mostra o botão.
7. **A notificação leva só o nome da tela.** O conteúdo o app busca na API. Nome que o app não conhece só abre o app.

Aparelho só se apaga quando o provedor diz que ele não existe mais. Mensagem recusada por malformada é defeito nosso, e não
pode apagar ninguém.

## Para ligar

**iPhone**

1. Em developer.apple.com → Identifiers, marque *Push Notifications* no App ID, e no do homolog. Conta gratuita da Apple não
   tem essa permissão: para usar uma, tire o `aps-environment` do `App/Starter.entitlements`.
2. Em Keys, crie uma chave com *Apple Push Notifications service* e ponha nos segredos do servidor: `APNS_KEY_P8` (o arquivo
   inteiro), `APNS_KEY_ID` e `APNS_TEAM_ID`. O `APNS_TOPIC` é o bundle id.
3. O envio ao TestFlight arquiva sem assinar, e por isso grava a permissão num passo próprio e confere se ela entrou.

**Android**

1. No console do Firebase, crie o projeto e cadastre os dois pacotes, o normal e o `.homolog`.
2. Ponha o `google-services.json` em `android/app/` (fica fora do git) e, para o envio ao Play, no segredo
   `GOOGLE_SERVICES_JSON` do GitHub.
3. Gere uma chave em *Contas de serviço* e ponha o JSON no segredo `FCM_SERVICE_ACCOUNT_JSON` do servidor.

Depois, rode o caso `notes.push` nos dois aparelhos.

## Para avisar de outra coisa

Chame `push.QueueForEveryone` **depois** de gravar, como faz o `createNote`. Aviso para algumas pessoas pede uma query irmã
da `QueuePushForEveryone`, com outro `WHERE`. Tela nova que se abra por notificação entra na `RootView` e no `Root`.

## O que foi descartado

- **Firebase também no iPhone.** Poria um SDK do Google, e mais um dado a declarar, só para repassar à Apple.
- **Um serviço pago de notificações.** Vale quando houver campanha e segmentação; aqui seria mais uma conta.
- **Preferência por assunto.** Com um assunto só, o ajuste do próprio sistema basta.
