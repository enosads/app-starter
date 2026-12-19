# ADR 15 — Entrar com Google e Apple, sem SDK no iPhone e sem constante no app

> **Status**: aceita

## 1. Quem confere é o servidor

O app pega o **token de identidade** com o provedor e o manda a `POST /v1/auth/social`. O servidor confere a assinatura com
as chaves que o provedor publica, o emissor, a validade e o **destinatário**: sem o último, o token que a pessoa deu a outro
app entraria na conta dela aqui.

- **iPhone, Apple:** o botão nativo.
- **iPhone, Google:** o navegador do sistema, com OIDC e PKCE. O SDK do Google só acrescentaria uma conferência que é do
  servidor.
- **Android, Google:** o Credential Manager, que é a folha do próprio sistema.

## 2. O servidor diz quais botões existem

Os client IDs vão no `sign_in` do `GET /v1/app`. Vazio, o botão não aparece: o template roda inteiro sem credencial, e
trocar um client ID não pede versão nova. Eles são públicos por natureza; segredo de cliente não existe aqui.

**Ligou o Google no iPhone, ligue a Apple junto**: a revisão dela pede uma alternativa com a mesma privacidade.

## 3. A conta é uma só

A identidade é mais uma porta para a mesma conta, e a chave dela é o `sub`, que não muda quando a pessoa troca de e-mail. Na
primeira vez:

- e-mail que o provedor **não garante** não liga nem cria nada;
- e-mail de uma conta **já confirmada** ([ADR 12](12-email-confirmation.md)): liga, e a senha continua valendo;
- e-mail de uma conta **não confirmada**: liga, e a senha e as sessões antigas caem. Ela pode ter sido criada por quem
  usou o e-mail de outra pessoa, e quem acabou de provar que é dono fica com ela.

Quem entrou assim tem `has_password` falso. O app então não pede senha para excluir a conta, e "Change password" vira
"Create password".

## 4. O que ficou de fora

- **Apple no Android.** Ela só oferece um fluxo de web, que pede um domínio https com página de volta e mais um
  identificador. Quem entrou pela Apple cria uma senha no Perfil, ou usa "I forgot my password", e entra no Android com ela.
- **Avisar a Apple da exclusão da conta** é a [pendência 3](../pending/03-apple-token-revocation.md).
