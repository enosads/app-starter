/**
 * A sonda de fora.
 *
 * O vigia que mora dentro do processo (`backend/internal/health/`) enxerga
 * quase tudo — banco, pool, batimento dos workers, erro no log —, mas há uma
 * coisa que nenhum vigia interno consegue fazer: **relatar a própria morte**.
 * Se o processo trava, se a máquina não sobe, se o Fly deixa de rotear, quem
 * estava lá dentro para avisar caiu junto. Este Worker existe só por isso.
 *
 * Ele fala **direto com o Pushover**, sem passar pelo backend, porque o backend
 * é justamente o suspeito. E olha só o código de status do `/readyz`: o
 * contrato daquela rota é devolver 503 quando não dá para trabalhar, e
 * interpretar JSON aqui seria duplicar em TypeScript a decisão que o Go já
 * tomou.
 */

interface Env {
	ESTADO: KVNamespace;
	ALVO: string;
	AMBIENTE: string;
	PUSHOVER_TOKEN: string;
	PUSHOVER_USER: string;
}

/**
 * Quantas rodadas seguidas de falha antes de acordar alguém.
 *
 * Duas, e não uma: todo deploy do Fly derruba a rota por alguns segundos, e um
 * alarme que dispara a cada deploy é um alarme que se aprende a ignorar.
 */
const FALHAS_PARA_ALARMAR = 2;

/** O prazo do fetch. Mais que isto já é "fora do ar" para quem abre o app. */
const PRAZO_MS = 10_000;

const CHAVE = "estado";

type Estado = {
	/** Falhas seguidas até agora. */
	falhas: number;
	/** Se o alarme de queda já saiu — é o que impede a repetição a cada 2 min. */
	alarmado: boolean;
};

export default {
	async scheduled(_evento: ScheduledController, env: Env, ctx: ExecutionContext): Promise<void> {
		ctx.waitUntil(rodada(env));
	},

	/**
	 * A rota HTTP é só para o `wrangler dev` e para uma conferida manual; o
	 * caminho de verdade é o cron.
	 */
	async fetch(_req: Request, env: Env): Promise<Response> {
		const r = await olhar(env);
		return new Response(JSON.stringify(r), { headers: { "content-type": "application/json" } });
	},
} satisfies ExportedHandler<Env>;

async function rodada(env: Env): Promise<void> {
	const agora = await olhar(env);
	const antes = await ler(env);

	if (!agora.ok) {
		// **Já avisado, nada a fazer.** Continuar contando gravaria no KV a cada
		// dois minutos enquanto a queda durasse — 720 escritas por dia contra a
		// cota gratuita de 1.000. Um apagão de um dia consumiria a cota inteira e
		// a sonda perderia o estado justamente durante o incidente. E "continua
		// fora" também não é notícia: quem precisava saber já soube.
		if (antes.alarmado) return;

		const falhas = antes.falhas + 1;
		if (falhas >= FALHAS_PARA_ALARMAR) {
			await avisar(env, {
				title: `[${env.AMBIENTE}] API fora do ar`,
				message: `${env.ALVO} falhou ${falhas} vezes seguidas.\n${agora.detalhe}`,
				priority: "1",
			});
			await gravar(env, { falhas, alarmado: true });
			return;
		}
		await gravar(env, { falhas, alarmado: false });
		return;
	}

	if (antes.alarmado) {
		await avisar(env, {
			title: `[${env.AMBIENTE}] API de volta`,
			message: `${env.ALVO} respondeu ${agora.status}.`,
			priority: "0",
		});
	}
	if (antes.falhas !== 0 || antes.alarmado) await gravar(env, { falhas: 0, alarmado: false });
}

async function olhar(env: Env): Promise<{ ok: boolean; status: number; detalhe: string }> {
	const corta = AbortSignal.timeout(PRAZO_MS);
	try {
		const r = await fetch(env.ALVO, { signal: corta, cf: { cacheTtl: 0 } });
		return { ok: r.status === 200, status: r.status, detalhe: `HTTP ${r.status}` };
	} catch (e) {
		// Timeout, DNS, TLS, conexão recusada: para quem abre o app é tudo a
		// mesma coisa, e o texto do erro é o que ajuda a distinguir depois.
		return { ok: false, status: 0, detalhe: String(e) };
	}
}

async function ler(env: Env): Promise<Estado> {
	const bruto = await env.ESTADO.get(CHAVE, "json");
	const e = bruto as Partial<Estado> | null;
	return { falhas: e?.falhas ?? 0, alarmado: e?.alarmado ?? false };
}

async function gravar(env: Env, e: Estado): Promise<void> {
	await env.ESTADO.put(CHAVE, JSON.stringify(e));
}

async function avisar(env: Env, m: { title: string; message: string; priority: string }): Promise<void> {
	const corpo = new URLSearchParams({
		token: env.PUSHOVER_TOKEN,
		user: env.PUSHOVER_USER,
		title: m.title.slice(0, 250),
		message: m.message.slice(0, 1024),
		priority: m.priority,
	});
	const r = await fetch("https://api.pushover.net/1/messages.json", {
		method: "POST",
		headers: { "content-type": "application/x-www-form-urlencoded" },
		body: corpo,
	});
	if (!r.ok) {
		// Não há a quem avisar que o aviso falhou; o log do Worker é o fim da
		// linha, e é o que o `wrangler tail` mostra.
		console.error("pushover recusou", r.status, await r.text());
	}
}
