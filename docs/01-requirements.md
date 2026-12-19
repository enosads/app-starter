# 1 — Requisitos

O que o app faz, do ponto de vista de quem usa. Cada requisito tem um número que **nunca é
reaproveitado**: o test notebook cita estes números em `requirements:`, e um teste do backend
(`testnotebook/catalog_test.go`) reprova o caso que cita um número que não existe aqui.

> Os requisitos abaixo descrevem a fatia de exemplo (avisos). Ao começar o seu projeto, troque-os pelos
> seus e mantenha os de conta, bandeira, notebook e operação, que já estão implementados.

## Requisitos funcionais

### Conta

- **RF-01 Cadastro.** A pessoa cria a conta com nome, e-mail e senha de pelo menos 8 caracteres.
- **RF-02 Sessão.** A sessão se renova sozinha. Quando morre de vez, a folha de entrar sobe por cima da
  tela em que a pessoa estava ([ADR 05](adr/05-expired-session.md)).
- **RF-03 Recuperar a senha.** Um código de uso único chega por e-mail e vale 30 minutos. A resposta é
  a mesma para e-mail com e sem conta.
- **RF-04 Trocar a senha.** Pede a senha atual e encerra todas as sessões.
- **RF-05 Excluir a conta.** Pede a senha e apaga os dados da pessoa. É exigência das duas lojas.

- **RF-12 Confirmar o e-mail.** O Perfil convida a confirmar com um código de 6 dígitos. Nada fica trancado enquanto isso
  ([ADR 12](adr/12-email-confirmation.md)).

- **RF-13 Privacidade e termos.** Os dois se leem no Perfil, com e sem conta, e antes de criar a conta
  ([ADR 13](adr/13-legal-pages.md)).
- **RF-14 Notificações.** Quem liga no Perfil recebe uma notificação de cada aviso novo, menos dos que publicou. Tocar nela
  abre os avisos. Sair da conta cala o aparelho ([ADR 14](adr/14-push.md)).
- **RF-15 Editar o perfil.** A pessoa troca o nome e põe, troca ou tira a foto. A foto antiga é apagada, e a conta excluída
  leva a dela.

### Avisos (a fatia de exemplo)

- **RF-06 Ler sem conta.** A lista de avisos é aberta.
- **RF-07 Publicar e apagar.** Só quem tem a permissão `publish`.
- **RF-08 Ler sem internet.** A última lista carregada continua na tela, com a faixa dizendo de quando
  ela é ([ADR 07](adr/07-read-cache.md)).
- **RF-09 Ligar função sem publicar versão.** Compartilhar um aviso aparece só com a bandeira
  `note_share` ligada.

### Qualidade e operação

- **RF-10 Test notebook.** Quem tem a permissão `tests` abre o notebook pelo app, segue os casos e
  marca o resultado com comentário e foto ([ADR 03](adr/03-test-notebook.md)).
- **RF-11 Prontidão.** O servidor diz se consegue trabalhar (`/readyz`), separado de estar vivo
  (`/healthz`) ([ADR 02](adr/02-observability.md)).

- **RF-16 Administração.** Quem tem `admin` acha uma pessoa pelo nome ou e-mail, dá e tira permissões, e liga e desliga
  funções, no Perfil. Vale na hora. Ninguém tira o próprio `admin`.
- **RF-17 Entrar com Google e Apple.** O botão aparece quando o servidor tem a credencial: Google nos dois apps, Apple no
  iPhone. O e-mail que o provedor confirma leva à conta que já existe ([ADR 15](adr/15-social-sign-in.md)).
- **RF-18 Falhas dos apps.** O app que fechou sozinho conta ao servidor na abertura seguinte, sem dizer de quem foi. Quem
  tem `admin` vê a lista, e a falha nova toca o alarme ([ADR 16](adr/16-app-crashes.md)).

## Matriz de permissões

| Ação | Sem conta | Com conta | `publish` | `tests` | `admin` |
|---|---|---|---|---|---|
| Ler avisos | sim | sim | sim | sim | sim |
| Publicar e apagar avisos | — | — | sim | — | sim |
| Test notebook | — | — | — | sim | sim |
| Ligar e desligar bandeira | — | — | — | — | sim |
| Ver as contas, dar e tirar permissão | — | — | — | — | sim |

`admin` contém as demais. O detalhe está na [ADR 04](adr/04-roles.md).

## Requisitos não funcionais

- **RNF-01 Custo.** Uma máquina pequena sempre acordada e um Postgres pequeno.
- **RNF-02 Degradar, não cair.** Credencial que falta desliga só o que dependia dela.
- **RNF-03 Acessibilidade.** Texto acompanha o tamanho do sistema; todo botão de ícone tem rótulo.
