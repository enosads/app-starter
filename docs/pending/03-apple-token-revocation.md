# Pendência 3 — Avisar a Apple quando a conta é excluída

**Estado: aberta.** Índice em [README](README.md). Só importa com o botão da Apple ligado ([ADR 15](../adr/15-social-sign-in.md)).

**O que falta:** a Apple pede que o app revogue o acesso ao excluir uma conta que entrou por ela. Hoje a conta some daqui, e
o app continua na lista *Iniciar sessão com a Apple* do iPhone até a pessoa tirá-lo. A revisão pode cobrar.

**Quem destrava:** o dono da conta de desenvolvedor, que é quem cria a chave.

**Como retomar:**

1. Em developer.apple.com → *Keys*, crie uma chave com **Sign in with Apple** e guarde o `.p8`, o Key ID e o Team ID.
2. Na exclusão, o iPhone pede a autorização da Apple de novo e manda o `authorizationCode` no corpo do `DELETE /v1/me`.
   Assim não se guarda token nenhum, e a pessoa prova que é ela.
3. O servidor troca o código em `https://appleid.apple.com/auth/token`, com um JWT ES256 assinado pela chave, e chama
   `/auth/revoke` com o token recebido. Falhar ali vai para o log e **não** segura a exclusão.
