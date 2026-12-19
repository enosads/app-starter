# ADR 13 — A privacidade e os termos saem do próprio servidor

## O problema

As duas lojas pedem o endereço da política de privacidade, e o Google Play pede também um endereço que explique como
excluir a conta sem ter o app. Deixado para a véspera, vira um documento num site qualquer que ninguém atualiza.

## A decisão

1. **Três páginas no backend**, em `backend/internal/api/legal/`: `/privacy`, `/terms` e `/delete-account`. O texto muda por
   PR, junto do código que coleta o dado. Nada de JavaScript, como no resto ([ADR 03](03-test-notebook.md)).
2. **Sem responsável, sem página.** O nome e o contato vêm de `OPERATOR_NAME` e `CONTACT_EMAIL`. Faltou um, em produção, as
   três respondem 404 e o servidor avisa ao subir: política com nome de mentira é pior que nenhuma.
3. **O manifesto da Apple manda.** Um teste lê o `PrivacyInfo.xcprivacy` e reprova se o app coleta um dado que a política
   não cita. Dado novo entra nos dois, no mesmo PR.
4. **O aceite fica no cadastro**, antes de a conta existir, e os dois links moram no Perfil, com e sem conta.

## O que o template não resolve

**Os textos são um modelo, e não parecer jurídico.** Alguém com conhecimento da lei do seu país tem de lê-los antes de o app
ir para a loja: é a pendência [2](../pending/02-legal-review.md). Eles estão num idioma só: se o app falar outro,
traduza também as páginas.
