// Takes the README screenshots (docs/images) from a demo server filled with
// screenshots/seed. How to run it: docs/development.md, "README screenshots".
//
//   SHOT_URL       the demo server (default http://127.0.0.1:7814)
//   SHOT_EMAIL     the demo account
//   SHOT_PASSWORD  its password
//   SHOT_WORKSPACE the workspace that holds the seed (default Harbor Coffee)
//   SHOT_OUT       where the pictures go (default ../../../../docs/images)
import { chromium } from '@playwright/test';
import path from 'node:path';

const base = process.env.SHOT_URL ?? 'http://127.0.0.1:7814';
const out = path.resolve(process.env.SHOT_OUT ?? '../../../../docs/images');
const wsName = process.env.SHOT_WORKSPACE ?? 'Harbor Coffee';

const browser = await chromium.launch();
const ctx = await browser.newContext({
	viewport: { width: 1280, height: 800 },
	baseURL: base,
	locale: 'en-US',
	colorScheme: 'dark'
});
const api = ctx.request;
const signIn = await api.post('/api/v1/auth/login', {
	headers: { 'X-Requested-With': 'capivaraflow' },
	data: { email: process.env.SHOT_EMAIL, password: process.env.SHOT_PASSWORD }
});
if (signIn.status() !== 200) throw new Error(`sign-in answered ${signIn.status()}`);

const get = async (p) => (await api.get('/api/v1' + p)).json();
const ws = (await get('/workspaces')).find((w) => w.name === wsName);
if (!ws) throw new Error(`no workspace named ${wsName}`);
const byName = (list, name) => {
	const found = list.find((x) => x.name === name);
	if (!found) throw new Error(`the seed lacks "${name}"`);
	return found.id;
};
const workflows = await get(`/workspaces/${ws.id}/workflows`);
const apps = await get(`/workspaces/${ws.id}/apps`);
const order = byName(workflows, 'New order from the website');
const stack = byName(workflows, 'Shop stack');
const sales = byName(apps, 'Sales');

await ctx.addInitScript((id) => {
	localStorage.setItem('capivaraflow.ws', id);
	localStorage.setItem('mode-watcher-mode', 'dark');
}, ws.id);
const page = await ctx.newPage();

// The tour and the cookie notice of a new account, when they show.
await page.goto('/');
for (const name of ['Skip the tour', 'Got it']) {
	try {
		await page.getByRole('button', { name }).click({ timeout: 3000 });
	} catch {
		// already dismissed
	}
}

// Each picture: file, address, height and, for a canvas too wide to fit, a
// zoom out (the "-" button) and a drag that brings every step into view.
const shots = [
	{ file: 'editor.png', url: `/workflow/${order}`, height: 720 },
	{ file: 'stack.png', url: `/workflow/${stack}`, height: 720, zoomOut: 1, drag: [640, 560, 520, 560] },
	{ file: 'app.png', url: `/apps/${sales}`, height: 860 },
	{ file: 'data.png', url: '/data?table=orders', height: 860 },
	{ file: 'infra.png', url: '/infra/deployment/shop-api', height: 860 }
];
for (const s of shots) {
	await page.setViewportSize({ width: 1280, height: s.height });
	await page.goto(s.url);
	await page.waitForTimeout(2500);
	for (let i = 0; i < (s.zoomOut ?? 0); i++) {
		await page.mouse.click(55, s.height - 30);
		await page.waitForTimeout(600);
	}
	if (s.drag) {
		const [x1, y1, x2, y2] = s.drag;
		await page.mouse.move(x1, y1);
		await page.mouse.down();
		await page.mouse.move(x2, y2, { steps: 8 });
		await page.mouse.up();
		await page.waitForTimeout(400);
	}
	await page.mouse.move(640, 5);
	await page.screenshot({ path: path.join(out, s.file) });
	console.log(s.file);
}
await browser.close();
