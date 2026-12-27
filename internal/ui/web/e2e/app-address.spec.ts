import { test, expect, workspace } from './fixtures';

// An app at an address of its own is its maker's site: the panel's notices
// have no place there. The server marks such a page with a note.
test('an app at its own address shows only the app', async ({ page, browser, baseURL }) => {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: { 'X-Requested-With': 'capivaraflow' },
		data: { name: `Open ${Date.now()}`, access: 'public', pages: [{ title: 'Home', path: '', sections: [{ blocks: [{ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text: 'Welcome in' } }] }] }] }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id } = await r.json();
	const visitor = await browser.newContext({ baseURL, storageState: { cookies: [], origins: [] } });
	try {
		const site = await visitor.newPage();
		// The notice does show on the panel's own pages.
		await site.goto('/login');
		await expect(site.getByRole('region', { name: 'Privacy and cookies' })).toBeVisible();
		await site.route('**/shop', async (route) => {
			const answer = await route.fetch();
			const body = (await answer.text()).replace('<head>', `<head><meta name="capivaraflow-app" content="${id}" data-base="/shop">`);
			await route.fulfill({ response: answer, body });
		});
		await site.goto('/shop');
		await expect(site.getByRole('heading', { name: 'Welcome in' })).toBeVisible();
		await site.waitForTimeout(500);
		await expect(site.getByRole('region', { name: 'Privacy and cookies' })).toHaveCount(0);
	} finally {
		await visitor.close();
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: { 'X-Requested-With': 'capivaraflow' } });
	}
});

// Who comes for an app never chose a theme: its pages follow their device, at
// the panel's address or at one of its own. The panel starts dark all the same.
for (const scheme of ['light', 'dark'] as const) {
	test(`an app opens in the theme of its visitor's device (${scheme})`, async ({ page, browser, baseURL, isMobile }) => {
		const ws = await workspace(page);
		const cards = ['Steps', 'Apps', 'Containers'].map((title, i) => ({ type: 'card', x: i * 4, y: 3, w: 4, h: 3, props: { title, text: `What ${title.toLowerCase()} are for.`, link: 'https://example.com' } }));
		const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
			headers: { 'X-Requested-With': 'capivaraflow' },
			data: { name: `Theme ${Date.now()}`, access: 'public', pages: [{ title: 'Home', path: '', sections: [{ blocks: [{ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text: 'Welcome in' } }, { type: 'text', x: 0, y: 1, w: 12, h: 2, props: { text: 'Pick a part to start with.' } }, ...cards] }] }] }
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		const { id } = await r.json();
		const visitor = await browser.newContext({ baseURL, colorScheme: scheme, storageState: { cookies: [], origins: [] } });
		try {
			const site = await visitor.newPage();
			const dark = () => site.evaluate(() => document.documentElement.classList.contains('dark'));
			await site.route('**/shop', async (route) => {
				const answer = await route.fetch();
				const body = (await answer.text()).replace('<head>', `<head><meta name="capivaraflow-app" content="${id}" data-base="/shop">`);
				await route.fulfill({ response: answer, body });
			});
			for (const address of [`/apps/${id}`, '/shop']) {
				await site.goto(address);
				await expect(site.getByRole('heading', { name: 'Welcome in' })).toBeVisible();
				await expect.poll(dark).toBe(scheme === 'dark');
			}
			if (process.env.SHOTS) await site.screenshot({ path: `${process.env.SHOTS}/visitor-${isMobile ? 'phone' : 'desktop'}-${scheme}.png` });
			await site.goto('/login');
			await expect(site.locator('input').first()).toBeVisible();
			await expect.poll(dark).toBe(true);
		} finally {
			await visitor.close();
			await page.request.delete(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: { 'X-Requested-With': 'capivaraflow' } });
		}
	});
}
