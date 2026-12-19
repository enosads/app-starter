# Pendência 2 — A revisão dos textos legais

**Estado: aberta.** Índice em [README](README.md).

**O que falta:** alguém com conhecimento jurídico ler `/privacy`, `/terms` e `/delete-account` e ajustá-los ao seu app e à
lei do seu país (no Brasil, a LGPD). Enquanto falta, os textos são um modelo genérico.

**Quem destrava:** o dono do produto.

**Como retomar:** leia os textos em `backend/internal/api/legal/`. Confira sobretudo o prazo dos backups, a idade mínima, a
lista de empresas que tocam os dados e o que acontece com o que a pessoa publicou. Mude a data em `legal.go` e ponha
`OPERATOR_NAME` e `CONTACT_EMAIL` nos secrets de produção.
