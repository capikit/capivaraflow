// The throwaway server of the guide's pictures (guide.mjs): starts it, fills a
// workspace with the made-up shop of the guide's examples in one language, and
// plays the services the shop uses (a mail server, an AI provider).
import { Database } from 'bun:sqlite';
import { spawn, spawnSync } from 'node:child_process';
import { mkdtempSync, openSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer, get } from 'node:http';
import { createServer as listen } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { of } from './guide-words.mjs';

const bin = path.resolve(process.env.CAPI_BIN ?? '../../../dist/capi');
const port = Number(process.env.SHOT_PORT ?? 7815);
export const base = `http://127.0.0.1:${port}`;
export const H = { 'X-Requested-With': 'capivaraflow' };
export const email = 'ana@example.com';
export const password = `shots-${Math.random().toString(36).slice(2)}-${Date.now()}`;

// ---- the server -------------------------------------------------------------

const dir = mkdtempSync(path.join(tmpdir(), 'capi-guide-'));
const env = {
	...process.env,
	CAPIVARAFLOW_DATA_DIR: path.join(dir, 'data'),
	CAPIVARAFLOW_PORT: String(port),
	// The provider and the mail server played below.
	CAPIVARAFLOW_OUTBOUND_ALLOW: '127.0.0.0/8',
	// The visitors of the shop's address come from addresses of their own.
	CAPIVARAFLOW_TRUSTED_PROXIES: '127.0.0.1',
	CAPIVARAFLOW_MASTER_KEY_FILE: path.join(dir, 'master.key'),
	CAPIVARAFLOW_NEW_PASSWORD: password
};
writeFileSync(env.CAPIVARAFLOW_MASTER_KEY_FILE, spawnSync(bin, ['local', 'keygen']).stdout, { mode: 0o600 });
const made = spawnSync(bin, ['local', 'user', 'create', '--admin', '--email', email, '--name', 'Ana Lima'], { env, encoding: 'utf8' });
if (made.status !== 0) throw new Error(made.stderr);
const log = path.join(dir, 'server.log');
const server = spawn('sh', ['../../../scripts/with-cgroup.sh', bin, 'local', 'run'], { env, stdio: ['ignore', openSync(log, 'a'), openSync(log, 'a')] });

/** What the server wrote, for when something goes wrong. */
export const said = () => readFileSync(log, 'utf8');

/** Takes away the shop's site: its containers go on running without the server. */
let close = async () => {};

export async function stop() {
	await close().catch((e) => console.error(e));
	mail.close();
	model.closeAllConnections();
	model.close();
	if (server.exitCode === null) {
		const gone = new Promise((ok) => server.once('exit', ok));
		server.kill('SIGTERM');
		await Promise.race([gone, wait(15_000)]);
	}
	spawnSync('chmod', ['-R', 'u+rwX', dir]); // folders of its containers that nobody may enter
	rmSync(dir, { recursive: true, force: true });
}
export const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));

/** Asks until the answer is good, for a minute at most. */
export async function until(what, ask, ms = 60_000) {
	for (const end = Date.now() + ms; Date.now() < end; await wait(250)) {
		const got = await ask().catch(() => undefined);
		if (got) return got;
	}
	throw new Error(`${what}: not after ${ms / 1000} s`);
}

// ---- the services the examples use ------------------------------------------

/** A mail server that takes every message and keeps none. */
const mail = listen((s) => {
	let data = false;
	s.on('error', () => {});
	s.write('220 mail.example.com ready\r\n');
	s.on('data', (b) => {
		for (const line of b.toString().split('\r\n').filter((l, i, all) => l || i < all.length - 1)) {
			if (data) {
				if (line === '.') s.write('250 kept\r\n');
				data = data && line !== '.';
			} else if (/^data/i.test(line)) (data = true), s.write('354 go on\r\n');
			else if (/^quit/i.test(line)) s.end('221 bye\r\n');
			else if (/^ehlo/i.test(line)) s.write('250-mail.example.com\r\n250 AUTH PLAIN\r\n');
			else if (/^auth/i.test(line)) s.write('235 welcome\r\n');
			else if (line) s.write('250 ok\r\n');
		}
	});
});

/** An AI provider that plays the turns of the conversation it was given, and
 *  gives the workflow this name when it is asked for one. */
let turns = [];
let name = '';
export const play = (called, list) => ((name = called), (turns = list));
const model = createServer(async (req, res) => {
	if (!req.url.includes('chat')) return void res.end(JSON.stringify({ data: [{ id: 'example-1' }] }));
	let body = '';
	for await (const b of req) body += b;
	const turn = JSON.parse(body).tools?.length ? (turns.shift() ?? { say: 'OK' }) : { say: name };
	res.setHeader('content-type', 'text/event-stream');
	const send = (delta, finish_reason = null) => res.write(`data: ${JSON.stringify({ choices: [{ delta, finish_reason }] })}\n\n`);
	if (turn.say) send({ content: turn.say });
	if (turn.call) send({ tool_calls: [{ index: 0, id: `call-${Date.now()}`, type: 'function', function: { name: turn.call, arguments: JSON.stringify(turn.args) } }] });
	send({}, turn.call ? 'tool_calls' : 'stop');
	res.end('data: [DONE]\n\n');
});
const at = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
const ports = { mail: await at(mail), model: await at(model) };

// ---- the shop ----------------------------------------------------------------

const caller = (api) => async (method, url, data) => {
	const r = await api.fetch(`${base}/api/v1${url}`, { method, headers: H, data });
	if (!r.ok()) throw new Error(`${method} ${url}: ${r.status()} ${await r.text()}`);
	return (await r.text()) ? r.json() : undefined;
};

/** A workspace with an AI provider and nothing else, as on the first day. */
export async function firstDay(api) {
	const call = caller(api);
	const { id } = await call('POST', '/workspaces', { name: 'Harbor Coffee' });
	await call('POST', `/workspaces/${id}/providers`, { kind: 'openai_compat', name: 'Example AI', baseUrl: `http://127.0.0.1:${ports.model}/v1`, defaultModel: 'example-1' });
	return id;
}

/** A moment as the server's database writes it. */
const stamp = (ms) => new Date(ms).toISOString().replace('T', ' ').replace('Z', '000+00:00');

/** Changes what the server stored, in one of its databases. */
function edit(file, change) {
	const db = new Database(path.join(env.CAPIVARAFLOW_DATA_DIR, file));
	db.run('PRAGMA busy_timeout = 5000');
	change(db);
	db.close();
}

/** Spreads over the last days what was made in a few seconds: the runs of a
 *  workspace and the rows of its tables, the newest a few minutes old. */
function age(ws, tables) {
	const ago = (i) => [4, 19, 47, 96, 168, 233, 1290, 1424, 1561, 1688, 2710, 2847, 2933][i] ?? 2933 + (i - 12) * 170;
	edit('capivaraflow.db', (db) => {
		db.query('SELECT id, started_at s, finished_at f FROM executions WHERE workspace_id = ? ORDER BY created_at DESC').all(ws).forEach(({ id, s, f }, i) => {
			const at = Date.now() - ago(i) * 60_000;
			// As long as it took, or a little more: played services answer at once.
			const took = f && s ? Math.max(Date.parse(f) - Date.parse(s), 0) + 180 + ((i * 211) % 900) : 0;
			db.run('UPDATE executions SET created_at = ?1, started_at = ?1, finished_at = CASE WHEN finished_at IS NULL THEN NULL ELSE ?2 END WHERE id = ?3', [stamp(at), stamp(at + took), id]);
		});
		db.run('UPDATE workflows SET updated_at = ? WHERE workspace_id = ?', [stamp(Date.now() - 3 * 86_400_000), ws]);
	});
	edit(path.join('userdata', `${ws}.db`), (db) => {
		for (const name of tables) {
			db.query(`SELECT id FROM "t_${name}" ORDER BY id DESC`).all().forEach(({ id }, i) => {
				const at = new Date(Date.now() - ago(i + 2) * 60_000).toISOString();
				db.run(`UPDATE "t_${name}" SET created_at = ?1, updated_at = ?1 WHERE id = ?2`, [at, id]);
			});
		}
	});
}

/** The shop's own site: a program in two copies (a small one, under the name
 *  the guide's pages give it) and the address that leads to it, with visitors. */
export async function site(api, ws) {
	const call = caller(api);
	const infra = `/workspaces/${ws}/infra`;
	const small = 'traefik/whoami:latest';
	const image = 'ghcr.io/harbor-coffee/shop:1.4';
	await close(); // the one of the language before: an address belongs to one workspace
	await call('POST', `${infra}/image`, { name: small });
	await call('POST', `${infra}/image/${encodeURIComponent(small)}/actions/tag`, { args: { as: image } });
	close = async () => {
		close = async () => {};
		await call('DELETE', `${infra}/domain/shop.localhost`);
		await call('DELETE', `${infra}/container/shop`);
		await wait(1500);
	};
	await call('POST', `${infra}/container`, { name: 'shop', image, port: 8080, copies: 2, health: '/health', memoryMb: 256, env: { WHOAMI_PORT_NUMBER: '8080' } });
	await call('POST', `${infra}/domain`, { name: 'shop.localhost', to: { '/': 'shop' } });

	const visit = (at, from) =>
		new Promise((ok, no) => {
			const headers = { Host: `shop.localhost:${port}`, 'X-Forwarded-For': `203.0.113.${from}` };
			get({ host: '127.0.0.1', port, path: at, headers }, (r) => r.resume().on('end', () => ok(r.statusCode))).on('error', no);
		});
	await until('the shop', async () => (await visit('/health', 7)) === 200 && (await call('GET', `${infra}/container/shop`)).status?.state === 'ready');
	const visits = [['/', 24], ['/menu', 24], ['/about', 61], ['/', 61], ['/menu', 61], ['/menu/coffee', 118], ['/', 118], ['/contact', 24], ['/menu', 140], ['/', 140]];
	for (const [at, from] of visits) await visit(at, from);
	const seen = () => call('POST', `${infra}/domain/shop.localhost/actions/logs`, { args: {} });
	await until('the visits', async () => (await seen()).filter((v) => v.path !== '/health').length >= visits.length);
	edit('capivaraflow.db', (db) => {
		db.run("DELETE FROM route_access WHERE path = '/health'");
		db.query('SELECT id FROM route_access WHERE workspace_id = ? ORDER BY at DESC').all(ws).forEach(({ id }, i) => {
			db.run('UPDATE route_access SET at = ?, duration_ms = ?, bytes = ? WHERE id = ?', [stamp(Date.now() - (2 + i * i * 3) * 60_000), 6 + ((i * 17) % 40), 2100 + ((i * 7919) % 30_000), id]);
		});
	});
}

/** Fills a workspace with the shop of the examples, in one language. */
export async function shop(api, lang) {
	const w = of(lang);
	const call = caller(api);
	const ws = await firstDay(api);
	const on = `/workspaces/${ws}`;
	const ids = { ws };
	const mailbox = await call('POST', `${on}/credentials`, { name: w.mailbox, type: 'smtp', data: { host: 'localhost', port: ports.mail, username: 'shop@example.com', password: 'made-up', from: 'shop@example.com', security: 'none' } });
	await call('POST', `${on}/credentials`, { name: w.mailboxOut, type: 'imap', data: { host: 'imap.example.com', port: 993, username: 'shop@example.com', password: 'made-up' } });
	await call('POST', `${on}/credentials`, { name: w.database, type: 'postgres', data: { host: 'db.example.com', port: 5432, user: 'stock', password: 'made-up', database: 'stock' } });

	const workflow = async (name, description, nodes, edges, publish = true) => {
		const graph = {
			nodes: nodes.map(([id, type, name, params, x, y = 0, more = {}]) => ({ id, type, name, params, position: { x: x * 380, y: y * 150 }, ...more })),
			edges: edges.map(([source, target, sourcePort = 'main'], i) => ({ id: `e${i}`, source, sourcePort, target, targetPort: 'main' }))
		};
		const { id } = await call('POST', `${on}/workflows`, { name, description, graph });
		if (publish) await call('POST', `${on}/workflows/${id}/publish`, {});
		return id;
	};
	const run = (id, triggerData) => call('POST', `${on}/workflows/${id}/run`, triggerData ? { triggerData } : {});
	/** The last run of a workflow, when it is in one of these states. */
	const last = (id, ...status) =>
		until(`a run of ${id}`, async () => {
			const [ex] = await call('GET', `${on}/executions?workflowId=${id}&limit=1`);
			return ex && status.includes(ex.status) && ex;
		});
	const send = { credential: mailbox.id };
	const mailTo = (to, subject, text) => ({ to, subject, text, from: 'shop@example.com' });

	// The form of the first automation, answered by six customers.
	const form = w.quotesTable;
	ids.quotes = await workflow(
		w.quoteRequests,
		w.quoteRequestsAbout,
		[
			['form', 'trigger.form', w.formSent, {
				path: form, title: w.formTitle, description: w.formAbout,
				fields: [
					{ label: w.name, name: w.nameKey, type: 'text', required: true },
					{ label: w.phone, name: w.phoneKey, type: 'text', required: true },
					{ label: w.need, name: w.needKey, type: 'textarea', required: true }
				]
			}, 0],
			['save', 'table.insert', w.saveQuote, {
				table: w.quotesTable,
				values: [
					...[w.nameKey, w.phoneKey, w.needKey].map((name) => ({ name, value: `{{ $json.${name} }}` })),
					{ name: w.answeredKey, value: '{{ false }}' }
				]
			}, 1]
		],
		[['form', 'save']]
	);

	// Orders: two ways to go on, and an e-mail in each.
	ids.orders = await workflow(
		w.orders,
		w.ordersAbout,
		[
			['form', 'trigger.form', w.orderSent, {
				path: `${w.ordersTable}-${lang.slice(0, 2)}`, title: w.orders,
				fields: [
					{ label: w.customer, name: w.customerKey, type: 'text', required: true },
					{ label: w.email, name: w.emailKey, type: 'email', required: true },
					{ label: w.total, name: w.totalKey, type: 'number', required: true }
				]
			}, 0],
			['save', 'table.insert', w.saveOrder, {
				table: w.ordersTable,
				values: [w.customerKey, w.emailKey, w.totalKey].map((name) => ({ name, value: `{{ $json.${name} }}` }))
			}, 1],
			['large', 'core.if', w.isLarge, { condition: `{{ $json.${w.totalKey} > 500 }}` }, 2],
			['team', 'email.send', w.tellTeam, mailTo('team@example.com', w.largeSubject, w.largeText), 3, -0.6, send],
			['thanks', 'email.send', w.thankCustomer, mailTo(`{{ $json.${w.emailKey} }}`, w.thanksSubject, w.thanksText), 3, 0.6, send]
		],
		[['form', 'save'], ['save', 'large'], ['large', 'team', 'true'], ['large', 'thanks', 'false']]
	);

	// A yes somebody has to give.
	ids.discounts = await workflow(
		w.discounts,
		w.discountsAbout,
		[
			['start', 'trigger.manual', w.discountAsked, {}, 0],
			['ask', 'core.approval', w.askAna, { title: w.approvalTitle, message: w.approvalText }, 1],
			['tell', 'email.send', w.tellSeller, mailTo('bruno@example.com', w.approvalTitle, w.approvalTitle), 2, 0, send]
		],
		[['start', 'ask'], ['ask', 'tell', 'approved']]
	);

	ids.report = await workflow(
		w.report,
		w.reportAbout,
		[
			['when', 'trigger.schedule', w.everyMonday, { cron: '0 8 * * 1', mode: 'cron' }, 0],
			['read', 'table.query', w.readOrders, { table: w.ordersTable }, 1],
			['send', 'email.send', w.sendReport, mailTo('ana@example.com', w.report, w.reportAbout), 2, 0, send]
		],
		[['when', 'read'], ['read', 'send']]
	);

	// One that fails: the supplier does not answer.
	ids.stock = await workflow(
		w.stock,
		w.stockAbout,
		[
			['when', 'trigger.schedule', w.everyHour, { cron: '0 * * * *', mode: 'cron' }, 0],
			['read', 'http.request', w.readStock, { url: 'http://127.0.0.1:9/stock' }, 1]
		],
		[['when', 'read']]
	);

	await run(ids.report);
	await last(ids.report, 'success', 'error', 'failed');
	await run(ids.stock);
	await last(ids.stock, 'success', 'error', 'failed');
	for (const total of [180, 620]) {
		await call('POST', `/forms/${w.ordersTable}-${lang.slice(0, 2)}`, { values: { [w.customerKey]: total > 500 ? 'Marta Dias' : 'Paulo Nunes', [w.emailKey]: 'customer@example.com', [w.totalKey]: total } });
		await wait(400);
	}
	await last(ids.orders, 'success', 'error', 'failed');
	for (const [name, phone, need] of w.customers) {
		await call('POST', `/forms/${form}`, { values: { [w.nameKey]: name, [w.phoneKey]: phone, [w.needKey]: need } });
		await wait(300);
	}
	await last(ids.quotes, 'success', 'error', 'failed');
	await until('six quotes', async () => (await call('GET', `${on}/tables/${w.quotesTable}`)).rows >= w.customers.length || (await call('GET', `${on}/tables/${w.quotesTable}/rows`)).rows?.length >= w.customers.length);
	const { rows } = await call('GET', `${on}/tables/${w.quotesTable}/rows?limit=10`);
	for (const row of rows.slice(0, 3)) await call('PATCH', `${on}/tables/${w.quotesTable}/rows/${row.id}`, { [w.answeredKey]: true });
	// The draft too was run, so that its steps show what they gave.
	await run(ids.quotes, { [w.nameKey]: w.customers[0][0], [w.phoneKey]: w.customers[0][1], [w.needKey]: w.customers[0][2] });
	await run(ids.orders, { [w.customerKey]: 'Marta Dias', [w.emailKey]: 'customer@example.com', [w.totalKey]: 620 });
	await run(ids.discounts);
	ids.approval = await until('the question to Ana', async () => (await call('GET', `${on}/waits`))[0]?.links?.approvalUrl);

	const where = [{ column: w.answeredKey, op: 'ne', value: true }];
	ids.app = (
		await call('POST', `${on}/apps`, {
			name: w.quotes,
			slug: w.quotesTable,
			description: w.appAbout,
			access: 'internal',
			pages: [
				{
					title: w.quotes,
					path: '',
					filters: [{ label: w.period, kind: 'period', default: '7d' }],
					blocks: [
						{ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text: w.quotes, subtitle: w.appAbout } },
						{ type: 'stat', x: 0, y: 1, w: 4, h: 3, props: { label: w.arrived, table: w.quotesTable, op: 'count' } },
						{ type: 'stat', x: 4, y: 1, w: 4, h: 3, props: { label: w.waiting, table: w.quotesTable, op: 'count', where } },
						{
							type: 'table', x: 0, y: 4, w: 12, h: 8,
							props: { title: w.lastQuotes, table: w.quotesTable, columns: [w.nameKey, { column: w.phoneKey, label: w.phone }, w.needKey, w.answeredKey], sort: 'id', desc: true, limit: 10, edit: true }
						}
					]
				}
			]
		})
	).id;
	for (const [name, mail, role] of [['Bruno Reis', 'bruno@example.com', 'editor'], ['Carla Souza', 'carla@example.com', 'viewer']]) {
		await call('POST', '/users', { name, email: mail, password: `${password}-${name}` }).catch(() => {});
		await call('POST', `${on}/members`, { email: mail, role });
	}
	age(ws, [w.quotesTable, w.ordersTable]);
	return ids;
}
