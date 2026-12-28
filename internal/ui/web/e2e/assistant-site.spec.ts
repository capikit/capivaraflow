import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { test, expect, openDock, noSidewaysScroll, theme } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

/** A made-up language: each word ends in "ez", but for what a translation
 *  copies (code, names on the screen, addresses, the kind of a note). */
const other = (text: string) =>
	text
		.split(/(^```[\s\S]*?^```$|`[^`\n]*`|\*\*[^*\n]+\*\*|\]\([^)\s]*\)|\[![A-Z]+\])/m)
		.map((part, i) => (i % 2 ? part : part.replace(/[A-Za-z][A-Za-z'’]*/g, (word) => word + 'ez')))
		.join('');

/** A provider that asks for the site and then plays the translator, who waits
 *  after so many pages. */
function translator(pages: number): Promise<{ server: Server; url: string; release: () => void }> {
	let release = () => {};
	const held = new Promise<void>((ok) => (release = ok));
	const seen = new Set<string>();
	let asked = false;
	const answer = async (system: string, user: string): Promise<object> => {
		if (system.startsWith('You translate the index'))
			return { content: JSON.stringify(JSON.parse(user), (_, v) => (typeof v === 'string' ? other(v) : v)) };
		if (system.startsWith('You are a careful')) return { content: '[]' };
		if (system.startsWith('You translate the pages')) {
			const source = user.slice(user.indexOf(':\n\n') + 3).split(/\n\n(?:Write it in |This is how it was written)/)[0];
			const title = source.startsWith('# ') ? source.split('\n')[0] : '';
			if (title && !seen.has(title) && seen.size >= pages) await held;
			if (title) seen.add(title);
			return { content: other(source) };
		}
		if (asked) return { content: 'The site is ready.' };
		asked = true;
		return { tool_calls: [{ index: 0, id: 'site', type: 'function', function: { name: 'write_site', arguments: JSON.stringify({ name: 'Guide', language: 'fr' }) } }] };
	};
	const words = (c: unknown) => (typeof c === 'string' ? c : ((c ?? []) as { text?: string }[]).map((p) => p.text ?? '').join(''));
	const server = createServer(async (req, res) => {
		if (!req.url!.includes('chat')) {
			res.end(JSON.stringify({ data: [{ id: 'player' }] }));
			return;
		}
		let body = '';
		for await (const b of req) body += b;
		const { messages } = JSON.parse(body) as { messages: { role: string; content: unknown }[] };
		const delta = await answer(words(messages[0].content), words(messages[messages.length - 1].content));
		res.setHeader('content-type', 'text/event-stream');
		for (const choice of [
			{ delta, finish_reason: null },
			{ delta: {}, finish_reason: 'tool_calls' in delta ? 'tool_calls' : 'stop' }
		])
			res.write(`data: ${JSON.stringify({ choices: [choice] })}\n\n`);
		res.end('data: [DONE]\n\n');
	});
	return new Promise((ok) =>
		server.listen(0, '127.0.0.2', () =>
			ok({ server, url: `http://127.0.0.2:${(server.address() as AddressInfo).port}/v1`, release: () => release() })
		)
	);
}

// A site of many pages takes minutes: the conversation says how many are
// written and which one is next, and then the site opens with its menu.
for (const mode of ['light', 'dark'] as const) {
	test(`a site with the documentation says how far it is (${mode})`, async ({ page, isMobile }) => {
		test.slow();
		await theme(page, mode);
		const made = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `Site ${mode} ${Date.now()}` } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const ws = (await made.json()).id;
		await page.addInitScript((id) => {
			localStorage.setItem('capivaraflow.ws', id);
			localStorage.setItem('capivaraflow.mode', 'auto');
		}, ws);
		const ai = await translator(6);
		const provider = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
			headers: H,
			data: { kind: 'openai_compat', name: 'Player', baseUrl: ai.url, defaultModel: 'player' }
		});
		expect(provider.ok(), await provider.text()).toBeTruthy();
		const shot = async (what: string) => {
			if (shots) await page.screenshot({ path: `${shots}/site-${what}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		};
		try {
			await page.goto('/');
			await openDock(page);
			const panel = page.getByRole('dialog');
			await panel.getByRole('textbox').fill('Make a site with the documentation');
			await panel.getByRole('button', { name: 'Send', disabled: false }).click();

			const progress = panel.getByTestId('tool-progress');
			await expect(progress).toContainText(/[4-7] of \d\d pages · \S/);
			await expect(panel.getByRole('progressbar')).toBeVisible();
			await noSidewaysScroll(page);
			await shot('writing');
			ai.release();
			await expect(panel.getByText('The site is ready.')).toBeVisible({ timeout: 60_000 });
			await expect(progress).toHaveCount(0);
			await shot('written');

			const { apps } = await (await page.request.get(`/api/v1/workspaces/${ws}/apps`)).json();
			const { pages } = await (await page.request.get(`/api/v1/apps/${apps[0].id}`)).json();
			await page.goto(`/apps/${apps[0].id}/${pages[2].path}`);
			await expect(page.getByRole('heading', { level: 1 })).toHaveText(pages[2].title);
			await shot('page');
		} finally {
			ai.release();
			ai.server.closeAllConnections();
			ai.server.close();
		}
	});
}
