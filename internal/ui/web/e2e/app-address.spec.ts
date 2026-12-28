import { test, expect, workspace, noSidewaysScroll } from './fixtures';
import type { Browser, Page } from '@playwright/test';
import { readFileSync } from 'node:fs';

const H = { 'X-Requested-With': 'capivaraflow' };
type Block = Record<string, unknown>;

/** Makes what a test needs in the first workspace, and takes it away after. */
async function maker(page: Page) {
	const at = `/api/v1/workspaces/${await workspace(page)}`;
	const made: string[] = [];
	const post = async (path: string, data: object) => {
		const r = await page.request.post(at + path, { headers: H, data });
		expect(r.ok(), await r.text()).toBeTruthy();
		return r.json();
	};
	return {
		app: async (name: string, pages: { title: string; path: string; blocks: Block[] }[], access = 'public') => {
			const app = await post('/apps', { name, access, pages });
			made.unshift(`/apps/${app.id}`);
			return app as { id: string; slug: string };
		},
		domain: async (name: string, spec: object) => {
			await post('/infra/domain', { name, spec });
			made.unshift(`/infra/domain/${name}`); // before what it leads to
		},
		picture: async () => {
			const file = { name: 'cup.png', mimeType: 'image/png', buffer: readFileSync('static/icon-192.png') };
			const r = await page.request.post(at + '/media', { headers: H, multipart: { file } });
			expect(r.ok(), await r.text()).toBeTruthy();
			const m = await r.json();
			made.unshift(`/media/${m.id}`);
			return m.url as string;
		},
		clean: async () => {
			for (const path of made) await page.request.delete(at + path, { headers: H });
		}
	};
}

/** Somebody who was never here: no session, a browser as it came. */
const visitor = (browser: Browser, more = {}) => browser.newContext({ ...more, storageState: { cookies: [], origins: [] } });
const heading = (text: string): Block => ({ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text } });

// An app at an address of its own is its maker's site: the panel's notices
// have no place there.
test('an app at its own address shows only the app', async ({ page, browser, baseURL }) => {
	const make = await maker(page);
	const guest = await visitor(browser, { baseURL });
	try {
		const app = await make.app(`Open ${Date.now()}`, [{ title: 'Home', path: '', blocks: [heading('Welcome in')] }]);
		const host = `open-${Date.now()}.localhost`;
		await make.domain(host, { to: `app/${app.slug}` });
		const site = await guest.newPage();
		// The notice does show on the panel's own pages.
		await site.goto('/login');
		await expect(site.getByRole('region', { name: 'Privacy and cookies' })).toBeVisible();
		await site.goto(`http://${host}:${new URL(baseURL!).port}/`);
		await expect(site.getByRole('heading', { name: 'Welcome in' })).toBeVisible();
		await site.waitForTimeout(500);
		await expect(site.getByRole('region', { name: 'Privacy and cookies' })).toHaveCount(0);
	} finally {
		await guest.close();
		await make.clean();
	}
});

// A path of a domain is as good an address as a whole one: the app opens
// there alone or beside others, and everything of it (pages, pictures, what a
// form sends) is under that path, since the rest of the domain is not its.
for (const beside of [false, true]) {
	test(`an app opens on a path of a domain, ${beside ? 'beside another app' : 'alone'}`, async ({ page, browser, baseURL, isMobile }) => {
		const make = await maker(page);
		const guest = await visitor(browser, { viewport: page.viewportSize(), isMobile, hasTouch: isMobile });
		const stamp = Date.now();
		try {
			const picture = await make.picture();
			const menu = await make.app(`Menu ${stamp}`, [
				{ title: 'Today', path: '', blocks: [
					heading('What is good today'),
					{ type: 'image', x: 0, y: 1, w: 6, h: 4, props: { url: picture, alt: 'A cup' } },
					{ type: 'text', x: 6, y: 1, w: 6, h: 4, props: { text: `See the [prices](/prices) or go [to the shop](/data).\n\n![A small cup](${picture})` } }
				] },
				{ title: 'Prices', path: 'prices', blocks: [heading('What it costs')] }
			]);
			const to: Record<string, string> = { '/menu': `app/${menu.slug}` };
			if (beside) to['/'] = `app/${(await make.app(`Shop ${stamp}`, [{ title: 'Shop', path: '', blocks: [heading('Harbor Coffee')] }, { title: 'Data', path: 'data', blocks: [heading('Where we are')] }])).slug}`;
			const host = `cafe-${stamp}.localhost`;
			await make.domain(host, { to });
			const at = `http://${host}:${new URL(baseURL!).port}`;

			const site = await guest.newPage();
			const outside: string[] = [];
			site.on('request', (r) => {
				const path = new URL(r.url()).pathname;
				if (r.url().startsWith(at) && path !== '/menu' && !path.startsWith('/menu/')) outside.push(path);
			});
			await site.goto(at + '/menu');
			await expect(site.getByRole('heading', { name: 'What is good today' })).toBeVisible();
			for (const alt of ['A cup', 'A small cup']) {
				const img = site.getByAltText(alt);
				await img.scrollIntoViewIfNeeded();
				await expect.poll(() => img.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBeGreaterThan(0);
			}
			await noSidewaysScroll(site);
			for (const mode of ['light', 'dark'] as const) {
				await site.emulateMedia({ colorScheme: mode });
				if (process.env.SHOTS) await site.screenshot({ path: `${process.env.SHOTS}/path-${beside ? 'beside' : 'alone'}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
			}
			await site.getByRole('link', { name: 'prices', exact: true }).click();
			await expect(site.getByRole('heading', { name: 'What it costs' })).toBeVisible();
			expect(site.url()).toBe(at + '/menu/prices');
			await site.reload();
			await expect(site.getByRole('heading', { name: 'What it costs' })).toBeVisible();
			expect(outside).toEqual([]);

			// A link to the rest of the domain leaves the app for whoever is there
			// (the panel has a page called /data: it is not that one).
			await site.goto(at + '/menu');
			const answer = site.waitForResponse((r) => r.url() === at + '/data');
			await site.getByRole('link', { name: 'to the shop' }).evaluate((a: HTMLAnchorElement) => (a.target = '_self'));
			await site.getByRole('link', { name: 'to the shop' }).click();
			expect((await answer).status()).toBe(beside ? 200 : 404);
			if (beside) await expect(site.getByRole('heading', { name: 'Where we are' })).toBeVisible();
			expect((await site.goto(at + '/'))!.status()).toBe(beside ? 200 : 404);
			if (beside) await expect(site.getByRole('heading', { name: 'Harbor Coffee' })).toBeVisible();
		} finally {
			await guest.close();
			await make.clean();
		}
	});
}

// Members sign in at the app's own address, also when it is a path.
test('an app for members asks who comes on a path of a domain', async ({ page, browser, baseURL }) => {
	const make = await maker(page);
	const guest = await visitor(browser);
	try {
		const team = await make.app(`Team ${Date.now()}`, [{ title: 'Home', path: '', blocks: [heading('Only for the team')] }], 'internal');
		const host = `team-${Date.now()}.localhost`;
		await make.domain(host, { to: { '/team': `app/${team.slug}` } });
		const site = await guest.newPage();
		await site.goto(`http://${host}:${new URL(baseURL!).port}/team`);
		await site.getByLabel('E-mail').fill('person@example.test');
		await site.getByLabel('Password').fill(process.env.E2E_PASSWORD!);
		await site.getByRole('button', { name: 'Sign in' }).click();
		await expect(site.getByRole('heading', { name: 'Only for the team' })).toBeVisible();
		expect(new URL(site.url()).pathname).toBe('/team');
	} finally {
		await guest.close();
		await make.clean();
	}
});

// www to the plain name: the path stays, in a browser too.
test('a domain sends its visitors to another one', async ({ page, browser, baseURL }) => {
	const make = await maker(page);
	const guest = await visitor(browser);
	const port = new URL(baseURL!).port;
	try {
		const shop = await make.app(`Harbor ${Date.now()}`, [{ title: 'Home', path: '', blocks: [heading('Harbor Coffee')] }, { title: 'Prices', path: 'prices', blocks: [heading('What it costs')] }]);
		const host = `harbor-${Date.now()}.localhost`;
		await make.domain(host, { to: `app/${shop.slug}` });
		await make.domain(`www.${host}`, { redirect: host });
		await make.domain(`later.${host}`, {});
		const site = await guest.newPage();
		await site.goto(`http://www.${host}:${port}/prices?from=card`);
		await expect(site.getByRole('heading', { name: 'What it costs' })).toBeVisible();
		expect(site.url()).toBe(`http://${host}:${port}/prices?from=card`);
		// One that leads nowhere yet shows nothing, the panel neither.
		expect((await site.goto(`http://later.${host}:${port}/`))!.status()).toBe(404);
	} finally {
		await guest.close();
		await make.clean();
	}
});

// Who comes for an app never chose a theme: its pages follow their device, at
// the panel's address or at one of its own. The panel starts dark all the same.
for (const scheme of ['light', 'dark'] as const) {
	test(`an app opens in the theme of its visitor's device (${scheme})`, async ({ page, browser, baseURL, isMobile }) => {
		const make = await maker(page);
		const cards = ['Steps', 'Apps', 'Containers'].map((title, i) => ({ type: 'card', x: i * 4, y: 3, w: 4, h: 3, props: { title, text: `What ${title.toLowerCase()} are for.`, link: 'https://example.com' } }));
		const app = await make.app(`Theme ${Date.now()}`, [{ title: 'Home', path: '', blocks: [heading('Welcome in'), { type: 'text', x: 0, y: 1, w: 12, h: 2, props: { text: 'Pick a part to start with.' } }, ...cards] }]);
		const host = `theme-${scheme}-${Date.now()}.localhost`;
		const guest = await visitor(browser, { baseURL, colorScheme: scheme });
		try {
			await make.domain(host, { to: { '/shop': `app/${app.slug}` } });
			const site = await guest.newPage();
			const dark = () => site.evaluate(() => document.documentElement.classList.contains('dark'));
			for (const address of [`/apps/${app.id}`, `http://${host}:${new URL(baseURL!).port}/shop`]) {
				await site.goto(address);
				await expect(site.getByRole('heading', { name: 'Welcome in' })).toBeVisible();
				await expect.poll(dark).toBe(scheme === 'dark');
			}
			if (process.env.SHOTS) await site.screenshot({ path: `${process.env.SHOTS}/visitor-${isMobile ? 'phone' : 'desktop'}-${scheme}.png` });
			await site.goto('/login');
			await expect(site.locator('input').first()).toBeVisible();
			await expect.poll(dark).toBe(true);
		} finally {
			await guest.close();
			await make.clean();
		}
	});
}
