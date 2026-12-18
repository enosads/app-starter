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
	STATE: KVNamespace;
	TARGET: string;
	ENVIRONMENT: string;
	PUSHOVER_TOKEN: string;
	PUSHOVER_USER: string;
}

/**
 * Quantas rodadas seguidas de falha antes de acordar alguém.
 *
 * Duas, e não uma: todo deploy do Fly derruba a rota por alguns segundos, e um
 * alarme que dispara a cada deploy é um alarme que se aprende a ignorar.
 */
const FAILURES_TO_ALERT = 2;

/** O prazo do fetch. Mais que isto já é "fora do ar" para quem abre o app. */
const TIMEOUT_MS = 10_000;

const STATE_KEY = "state";

type ProbeState = {
	/** Falhas seguidas até agora. */
	failures: number;
	/** Se o alarme de queda já saiu — é o que impede a repetição a cada 2 min. */
	alerted: boolean;
};

export default {
	async scheduled(_event: ScheduledController, env: Env, ctx: ExecutionContext): Promise<void> {
		ctx.waitUntil(runPass(env));
	},

	/**
	 * A rota HTTP é só para o `wrangler dev` e para uma conferida manual; o
	 * caminho de verdade é o cron.
	 */
	async fetch(_req: Request, env: Env): Promise<Response> {
		const r = await probe(env);
		return new Response(JSON.stringify(r), { headers: { "content-type": "application/json" } });
	},
} satisfies ExportedHandler<Env>;

async function runPass(env: Env): Promise<void> {
	const now = await probe(env);
	const before = await readState(env);

	if (!now.ok) {
		// **Já avisado, nada a fazer.** Continuar contando gravaria no KV a cada
		// dois minutos enquanto a queda durasse — 720 escritas por dia contra a
		// cota gratuita de 1.000. Um apagão de um dia consumiria a cota inteira e
		// a sonda perderia o estado justamente durante o incidente. E "continua
		// fora" também não é notícia: quem precisava saber já soube.
		if (before.alerted) return;

		const failures = before.failures + 1;
		if (failures >= FAILURES_TO_ALERT) {
			await notify(env, {
				title: `[${env.ENVIRONMENT}] API is down`,
				message: `${env.TARGET} failed ${failures} times in a row.\n${now.detail}`,
				priority: "1",
			});
			await writeState(env, { failures, alerted: true });
			return;
		}
		await writeState(env, { failures, alerted: false });
		return;
	}

	if (before.alerted) {
		await notify(env, {
			title: `[${env.ENVIRONMENT}] API is back`,
			message: `${env.TARGET} returned ${now.status}.`,
			priority: "0",
		});
	}
	if (before.failures !== 0 || before.alerted) await writeState(env, { failures: 0, alerted: false });
}

async function probe(env: Env): Promise<{ ok: boolean; status: number; detail: string }> {
	const signal = AbortSignal.timeout(TIMEOUT_MS);
	try {
		const r = await fetch(env.TARGET, { signal, cf: { cacheTtl: 0 } });
		return { ok: r.status === 200, status: r.status, detail: `HTTP ${r.status}` };
	} catch (e) {
		// Timeout, DNS, TLS, conexão recusada: para quem abre o app é tudo a
		// mesma coisa, e o texto do erro é o que ajuda a distinguir depois.
		return { ok: false, status: 0, detail: String(e) };
	}
}

async function readState(env: Env): Promise<ProbeState> {
	const raw = await env.STATE.get(STATE_KEY, "json");
	const e = raw as Partial<ProbeState> | null;
	return { failures: e?.failures ?? 0, alerted: e?.alerted ?? false };
}

async function writeState(env: Env, e: ProbeState): Promise<void> {
	await env.STATE.put(STATE_KEY, JSON.stringify(e));
}

async function notify(env: Env, m: { title: string; message: string; priority: string }): Promise<void> {
	const body = new URLSearchParams({
		token: env.PUSHOVER_TOKEN,
		user: env.PUSHOVER_USER,
		title: m.title.slice(0, 250),
		message: m.message.slice(0, 1024),
		priority: m.priority,
	});
	const r = await fetch("https://api.pushover.net/1/messages.json", {
		method: "POST",
		headers: { "content-type": "application/x-www-form-urlencoded" },
		body,
	});
	if (!r.ok) {
		// Não há a quem avisar que o aviso falhou; o log do Worker é o fim da
		// linha, e é o que o `wrangler tail` mostra.
		console.error("pushover rejected the alert", r.status, await r.text());
	}
}
