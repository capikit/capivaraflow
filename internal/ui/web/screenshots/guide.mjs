// Takes the pictures of the user guide (docs/guide), in every language of the
// interface, from a throwaway server with a made-up shop (guide-shop.mjs).
// From internal/ui/web:
//
//   CAPI_BIN=../../../dist/capi bun screenshots/guide.mjs [language…] [picture…]
//
//   CAPI_BIN  the program to photograph
//   SHOT_OUT  where the pictures go (default static/guide), one folder a language
//
// Without arguments it takes all of them. Look at each one before it goes in
// (docs/frontend.md, "Reviewing pictures").
import { chromium } from '@playwright/test';
import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { dict } from '../src/lib/i18n/dict.ts';
import { H, base, email, firstDay, password, play, said, shop, site, stop, until, wait } from './guide-shop.mjs';
import { langs, of } from './guide-words.mjs';

const out = path.resolve(process.env.SHOT_OUT ?? 'static/guide');
const asked = process.argv.slice(2);
const inLangs = asked.some((a) => langs.includes(a)) ? langs.filter((l) => asked.includes(l)) : langs;
const only = asked.filter((a) => !langs.includes(a));

/** The size of a picture: a small window, so that its words can still be read
 *  in the column of a page. A screen with more in it asks for a wide one. */
const size = { width: 1120, height: 700 };
const wide = { width: 1280, height: 760 };
const tall = { width: 1120, height: 960 };

/** Each picture: the screen, and what to do there before it is taken. */
const pictures = {
	home: async ({ page }) => {
		await page.goto('/');
		await page.getByRole('link', { name: /./ }).first().waitFor();
	},

	// The first automation, as the page tells to ask for it.
	'assistant-asks': async ({ page, api, t, w }) => {
		await page.setViewportSize(wide);
		const first = await firstDay(api);
		await page.evaluate((id) => sessionStorage.setItem('shots.ws', id), first);
		play(w.quoteRequests, [
			{
				say: w.working,
				call: 'apply_patch',
				args: {
					summary: w.did,
					operations: [
						{ op: 'add_node', id: 'form', type: 'trigger.form', name: w.formSent, params: { path: `harbor-${w.quotesTable}`, title: w.formTitle, fields: [{ label: w.name, name: w.nameKey, type: 'text', required: true }, { label: w.phone, name: w.phoneKey, type: 'text' }, { label: w.need, name: w.needKey, type: 'textarea', required: true }] } },
						{ op: 'add_node', id: 'save', type: 'table.insert', name: w.saveQuote, params: { table: w.quotesTable, values: [w.nameKey, w.phoneKey, w.needKey].map((name) => ({ name, value: `{{ $json.${name} }}` })) } },
						{ op: 'connect', source: 'form', target: 'save' }
					]
				}
			},
			{ say: w.beforeAsking, call: 'ask_user', args: { questions: [{ id: 'phone', question: w.question, type: 'choice', options: w.answers }] } }
		]);
		await page.goto('/');
		await page.getByRole('textbox').first().fill(w.request);
		await page.getByRole('button', { name: t('Build it') }).click();
		await page.getByText(w.question).waitFor();
	},

	canvas: async ({ page, ids, t }) => {
		await page.goto(`/workflow/${ids.orders}`);
		await page.locator('.svelte-flow__node').first().waitFor();
		await wait(700); // the steps get their size
		await page.getByRole('button', { name: t('Fit view') }).click();
	},
	'step-settings': async ({ page, ids, w }) => {
		await page.goto(`/workflow/${ids.orders}`);
		await page.locator('.svelte-flow__node').filter({ hasText: w.tellTeam }).dblclick();
		await page.getByRole('dialog').waitFor();
	},
	'test-run': async ({ page, ids, w }) => {
		await page.goto(`/workflow/${ids.quotes}`);
		await page.locator('.svelte-flow__node').filter({ hasText: w.saveQuote }).dblclick();
		await page.getByRole('dialog').waitFor();
	},
	history: async ({ page }) => {
		await page.goto('/executions');
	},
	table: async ({ page, w }) => {
		await page.setViewportSize(wide);
		await page.goto(`/data?table=${w.quotesTable}`);
		await page.getByText('Marta Dias').locator('visible=true').first().waitFor();
	},

	app: async ({ page, ids }) => {
		await page.goto(`/apps/${ids.app}`);
		await page.getByText('Marta Dias').first().waitFor();
	},
	'app-editor': async ({ page, ids, w }) => {
		await page.goto(`/apps/${ids.app}/edit`);
		await page.getByText('Marta Dias').first().waitFor();
		const box = await page.getByText(w.arrived).first().boundingBox();
		await page.mouse.click(box.x + 5, box.y + 5);
	},
	share: async ({ page, ids, t }) => {
		await page.goto(`/apps/${ids.app}/edit`);
		await page.getByText('Marta Dias').first().waitFor();
		await page.getByRole('button', { name: t('App settings') }).click();
		await page.getByRole('dialog').getByText(t('Who can open it')).scrollIntoViewIfNeeded();
	},

	connections: async ({ page, t, w }) => {
		await page.goto('/credentials');
		await page.getByRole('button', { name: t('New credential') }).first().click();
		const form = page.getByRole('dialog');
		await form.getByRole('combobox').first().click();
		await page.getByRole('option', { name: 'SMTP' }).click();
		await form.getByRole('textbox').first().fill(w.mailbox);
	},
	approval: async ({ page, ids }) => {
		await page.goto(new URL(ids.approval).pathname);
	},
	members: async ({ page }) => {
		await page.goto('/settings/workspace');
		await page.getByText('Bruno Reis').first().scrollIntoViewIfNeeded();
	},

	// These two run a program (traefik/whoami is downloaded): the last ones.
	container: async ({ page, api, ids }) => {
		await site(api, ids.ws);
		await page.goto('/infra/container/shop');
		await page.getByText('shop.localhost').first().waitFor();
	},
	domain: async ({ page, ids, api, t }) => {
		if (only.length && !only.includes('container')) await site(api, ids.ws);
		await page.goto('/infra/domain/shop.localhost');
		await page.getByRole('tab', { name: t('infra.access') }).click();
		await page.setViewportSize(tall);
		await page.getByText('/menu/coffee').locator('visible=true').first().waitFor();
	}
};

const browser = await chromium.launch();
/** A page that turns the browser's PNG into a WebP a fifth of its size. */
const press = await (await browser.newContext()).newPage();
const webp = (png) =>
	press.evaluate(async (b64) => {
		const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
		const img = await createImageBitmap(new Blob([bytes], { type: 'image/png' }));
		const c = new OffscreenCanvas(img.width, img.height);
		c.getContext('2d').drawImage(img, 0, 0);
		const blob = await c.convertToBlob({ type: 'image/webp', quality: 0.8 });
		let s = '';
		for (const b of new Uint8Array(await blob.arrayBuffer())) s += String.fromCharCode(b);
		return btoa(s);
	}, png.toString('base64'));

let failed = 0;
try {
	await until('the server', async () => (await fetch(`${base}/api/v1/health`)).ok);
	const door = await browser.newContext({ baseURL: base });
	const enter = await door.request.post('/api/v1/auth/login', { headers: H, data: { email, password } });
	if (!enter.ok()) throw new Error(`sign-in: ${enter.status()}`);
	const storageState = await door.storageState();
	for (const lang of inLangs) {
		const w = of(lang);
		const t = (key) => (dict[key] ?? [key, key, key])[langs.indexOf(lang)];
		const ids = await shop(door.request, lang);
		const ctx = await browser.newContext({ baseURL: base, storageState, viewport: size, locale: lang === 'en' ? 'en-US' : lang, timezoneId: 'America/Sao_Paulo', colorScheme: 'dark', deviceScaleFactor: 1 });
		await ctx.addInitScript(([ws, locale]) => {
			localStorage.setItem('capivaraflow.ws', sessionStorage.getItem('shots.ws') ?? ws);
			localStorage.setItem('capivaraflow.locale', locale);
			localStorage.setItem('capivaraflow.mode', 'auto');
			localStorage.setItem('mode-watcher-mode', 'dark');
		}, [ids.ws, lang]);
		const page = await ctx.newPage();
		page.setDefaultTimeout(8000);
		// The tour and the cookie notice, once.
		await page.goto('/');
		for (const name of [t('Skip the tour'), t('cookies.ok')]) await page.getByRole('button', { name }).click({ timeout: 2500 }).catch(() => {});
		mkdirSync(path.join(out, lang), { recursive: true });
		for (const [name, open] of Object.entries(pictures)) {
			if (only.length && !only.includes(name)) continue;
			try {
				await page.setViewportSize(size);
				await page.evaluate(() => (sessionStorage.removeItem('shots.ws'), localStorage.setItem('capivaraflow.dock.open', '0')));
				await open({ page, api: door.request, ids, w, t });
				await wait(900);
				await page.mouse.move(size.width / 2, 3);
				await wait(300);
				const file = Buffer.from(await webp(await page.screenshot({ animations: 'disabled' })), 'base64');
				writeFileSync(path.join(out, lang, `${name}.webp`), file);
				console.log(lang, name, `${Math.round(file.length / 1024)} KB`);
			} catch (e) {
				failed++;
				console.log(lang, name, 'FAILED', String(e.message).slice(0, 900));
				await page.screenshot({ path: path.join(out, lang, `${name}-failed.png`) }).catch(() => {});
			}
		}
		await ctx.close();
	}
} catch (e) {
	console.error(e, said().split('\n').slice(-15).join('\n'));
	failed++;
} finally {
	await stop();
	await browser.close();
}
process.exit(failed ? 1 : 0);
