# ADR 02 — Observabilidade: quem avisa quando para

> **Status**: aceita

O defeito que esta ADR quer pegar: a aplicação responde 200 no health check e não atende ninguém. Basta os workers
esgotarem o pool de conexões. Não há pânico para o Sentry ver, e o processo está "vivo".

## 1. Duas perguntas, duas rotas

| | `/healthz` | `/readyz` |
|---|---|---|
| pergunta | o processo está vivo? | ele consegue trabalhar? |
| toca o banco | **nunca** | sim |
| quem escuta | o Fly | o gate do deploy e a sonda de fora |
| reprovou | a máquina é morta e reiniciada | alguém é avisado |

Se o `/healthz` tocasse o banco, uma oscilação do Postgres viraria laço de reinício: não conserta banco nenhum e derruba
o que estava de pé. Um teste lê o `fly.toml` para o check não trocar de rota.

O `/readyz` também confere o **schema**: as migrações deste binário têm de estar no banco, pelo conteúdo e não só pelo
número.

## 2. Os cinco sensores

O vigia roda dentro do processo (`internal/health`) e olha:

1. **batimento dos workers**: um que trava deixa de bater, e nada mais percebe;
2. **saturação do pool**: contadores em memória, que respondem mesmo sem conexão sobrando;
3. **banco alcançável**;
4. **erros no log**: todo `log.Error` já escrito alarma, sem ninguém chamar nada;
5. **taxa de 5xx**: o que a pessoa vê.

O app que fecha sozinho chega pelo sensor 4 ([ADR 16](16-app-crashes.md)).

## 3. O batimento entra por um lugar só

Todo worker passa pelo `db.WithAdvisoryLock`, e é lá que ele bate o ponto. Worker novo é vigiado sem código extra, com
uma ressalva: só se registra no vigia o que **de fato subiu**. Vigiar um que ficou desligado por falta de credencial põe
o `/readyz` em 503 permanente.

O trabalho roda **na conexão da trava**. Segurar uma e pedir outra ao mesmo pool é o jeito de travar tudo, e um teste lê
os fontes para impedir.

## 4. O alarme não depende do que costuma falhar

Ele vai direto ao Pushover e, como segundo canal, ao e-mail. Nunca passa pelo banco. São duas mensagens por incidente:
caiu e voltou. Alarme que repete é alarme que se aprende a ignorar.

## 5. A sonda de fora

Nenhum vigia relata a própria morte. A `ops/probe` é um Cloudflare Worker que bate no `/readyz` a cada dois minutos e
avisa por conta própria, com duas falhas seguidas.

## 6. Uma máquina sempre acordada

`min_machines_running = 1`. O proxy do Fly só vê tráfego de entrada: com o piso em zero a máquina dorme no silêncio, e os
workers dormem junto.
