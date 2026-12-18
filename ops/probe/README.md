# `ops/probe` — a sonda de fora

Um Cloudflare Worker que bate no `/readyz` da API a cada dois minutos e manda um
Pushover quando ela para de responder — e outro quando volta.

## Por que existir, se já há um vigia dentro do backend

Porque **nenhum vigia consegue relatar a própria morte**. O `internal/health/`
enxerga banco, pool, batimento de worker e erro no log, mas se o processo trava,
se a máquina não sobe ou se o Fly deixa de rotear, ele cai junto com o resto. O
que está de fora é o único que pode contar o que aconteceu com o que está dentro.

Pelo mesmo motivo ele fala **direto com o Pushover**, sem passar pelo backend: o
backend é o suspeito.

## Publicar

O `wrangler` **não precisa estar instalado** — `npx wrangler` resolve, e é assim
que os scripts do `package.json` o chamam. O que precisa é estar autenticado, e
isso é um passo humano: `npx wrangler login` abre o navegador e pede aprovação
na conta Cloudflare (a mesma que já hospeda o R2).

```sh
cd ops/probe
npm install
npx wrangler login                     # uma vez por máquina
npx wrangler kv namespace create STATE  # cole o id devolvido no wrangler.toml
npx wrangler secret put PUSHOVER_TOKEN   # ele pergunta o valor, não vai na linha de comando
npx wrangler secret put PUSHOVER_USER
npm run deploy
```

Os dois `secret put` são a mesma dupla de credenciais que o backend usa. Vão
duas vezes de propósito: a sonda **não** pergunta nada ao backend, nem para
descobrir para quem avisar.

## Conferir

Typecheck (o `wrangler deploy` usa esbuild, que apaga os tipos sem conferi-los —
sem este passo um erro de tipo só aparece em produção):

```sh
npm run check
```

A máquina de estados, sem publicar e **sem credencial de verdade**: copie
`.dev.vars.example` para `.dev.vars` e rode

```sh
npm run dev
```

Depois dispare rodadas com
`curl "http://localhost:8787/__scheduled?cron=*/2+*+*+*+*"`. Com o `TARGET` do
exemplo (porta 9, que recusa conexão), o esperado é: 1ª rodada calada, **2ª
alarma**, 3ª e 4ª caladas. Trocando o `TARGET` para a URL de verdade e
reiniciando, a rodada seguinte manda o "API de volta" e as demais ficam caladas
— **duas mensagens por incidente, e só**. O token de mentira faz o Pushover
recusar com 400, e o `console.error` mostrando essa recusa é a prova de que a
mensagem saiu.

Depois de publicado, `npm run tail` mostra cada rodada.

## Custo

21.600 requisições por mês contra 100 mil por dia do plano gratuito, e a espera
pelo `fetch` é I/O — não conta contra os 10 ms de CPU. O KV é escrito **só na
virada** (caiu, voltou), umas poucas vezes por semana contra as 1.000 escritas
diárias do plano gratuito. Depois de alarmar, a sonda para de contar: continuar
gravaria a cada dois minutos enquanto a queda durasse — 720 escritas por dia —, e
a cota acabaria justamente durante o incidente. Zero dólar, dentro do plano gratuito.

## O que ele deliberadamente não faz

- **Não interpreta o corpo do JSON.** O contrato do `/readyz` é o código de
  status; repetir aqui em TypeScript a decisão que o Go já tomou seria manter
  duas regras que divergem em silêncio.
- **Não alarma na primeira falha.** Todo deploy derruba a rota por segundos, e
  alarme que toca a cada deploy é alarme que se aprende a ignorar.
- **Não usa prioridade 2** (a emergência do Pushover, que insiste até alguém
  confirmar). Um alarme que insiste às 3h da manhã ensina a desligar o alarme; suba
  a prioridade quando uma hora fora do ar custar mais que uma noite de sono.
