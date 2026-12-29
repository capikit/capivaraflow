import type { Browser, Page } from '@playwright/test';
import { test, expect, noSidewaysScroll, theme } from './fixtures';
import { choose, H, shop, shot } from './apps';

// What the people an app is made for get: the page as it is drawn, and an
// icon of the app itself on the home screen of their phone.

/** A person who is not signed in, on the screen of the project. */
async function visitor(browser: Browser, baseURL: string | undefined, colorScheme: 'light' | 'dark' = 'light') {
	const context = await browser.newContext({ baseURL, colorScheme, storageState: { cookies: [], origins: [] } });
	return { context, page: await context.newPage() };
}

/** What a phone reads when the page is put on its home screen. */
async function onHomeScreen(page: Page) {
	const cdp = await page.context().newCDPSession(page);
	const { url, errors, data } = await cdp.send('Page.getAppManifest');
	await cdp.detach();
	return { url, errors, manifest: JSON.parse(data ?? '{}'), title: await page.locator('meta[name=apple-mobile-web-app-title]').getAttribute('content') };
}

const block = (type: string, at: [number, number, number, number], props: object, more: object = {}) => ({ type, x: at[0], y: at[1], w: at[2], h: at[3], props, ...more });

test('the home screen of a phone gets the app, with its name and icon', async ({ page, browser, baseURL }) => {
	const s = await shop(page, () => [{ title: 'Home', path: '', blocks: [block('heading', [0, 0, 12, 2], { text: 'Welcome in' })] }], { access: 'public' });
	const v = await visitor(browser, baseURL);
	try {
		await v.page.goto(`/apps/${s.id}`);
		await expect(v.page.getByRole('heading', { name: 'Welcome in' })).toBeVisible();
		const plain = await onHomeScreen(v.page);
		expect(plain.errors).toEqual([]);
		expect(plain.title).toBe('Harbor Coffee');
		expect(plain.manifest).toMatchObject({ name: 'Harbor Coffee', short_name: 'Harbor Coffee', start_url: `/apps/${s.id}`, scope: `/apps/${s.id}`, display: 'standalone' });
		expect(plain.manifest.icons.map((i: { src: string }) => i.src)).toContain('/icon-512.png');

		// Its own icon, chosen in the settings: a picture that is not square
		// becomes one.
		await page.goto(`/apps/${s.id}/edit`);
		await choose(page, 'App settings');
		await page.getByLabel('Icon', { exact: true }).fill('/icon-192.png');
		await page.getByLabel('Icon', { exact: true }).press('Tab');
		await expect.poll(async () => (await s.saved()).icon).toBe('/icon-192.png');
		const wide = await page.evaluate(async () => {
			const c = Object.assign(document.createElement('canvas'), { width: 300, height: 120 });
			const draw = c.getContext('2d')!;
			draw.fillStyle = '#7c4a2d';
			draw.fillRect(0, 0, 300, 120);
			return c.toDataURL('image/png').split(',')[1];
		});
		await page.getByRole('dialog').getByRole('button', { name: 'Choose or upload a picture' }).click();
		await page.locator('input[type=file]').setInputFiles({ name: 'sign.png', mimeType: 'image/png', buffer: Buffer.from(wide, 'base64') });
		await expect.poll(async () => (await s.saved()).icon).toMatch(/^\/api\/v1\/media\//);
		let icon = '';
		await expect
			.poll(async () => {
				icon = (await s.saved()).icon;
				return page.evaluate(async (src) => {
					const img = await createImageBitmap(await (await fetch(src)).blob());
					return `${img.width}x${img.height}`;
				}, icon);
			})
			.toBe('512x512');
		await expect(page.getByLabel('Icon', { exact: true })).toHaveValue(icon);
		await page.getByLabel('Icon', { exact: true }).scrollIntoViewIfNeeded();
		await shot(page, 'app-icon');

		await v.page.reload();
		await expect(v.page.locator('link[rel=apple-touch-icon]')).toHaveAttribute('href', icon);
		await expect(v.page.locator('link[rel=icon]')).toHaveAttribute('href', icon);
		expect((await onHomeScreen(v.page)).manifest.icons).toEqual([{ src: icon, sizes: '512x512', type: 'image/png' }]);

		// The list of apps shows it, and the panel is itself again.
		await page.goto('/apps');
		await expect(page.locator(`img[src="${icon}"]`)).toBeVisible();
		await page.goto(`/apps/${s.id}`);
		await expect(page.locator('meta[name=apple-mobile-web-app-title]')).toHaveAttribute('content', 'Harbor Coffee');
		await page.getByRole('link', { name: 'Edit' }).click();
		await expect(page.locator('meta[name=apple-mobile-web-app-title]')).toHaveAttribute('content', 'capivaraflow');
		await expect(page.locator('link[rel=manifest]')).toHaveAttribute('href', '/manifest.webmanifest');
	} finally {
		await v.context.close();
		await s.remove();
	}
});

test('a personal link still opens the app from the home screen', async ({ page, browser, baseURL }) => {
	const s = await shop(page, () => [{ title: 'Home', path: '', blocks: [block('heading', [0, 0, 12, 2], { text: 'Orders of the week' })] }], { access: 'restricted' });
	const v = await visitor(browser, baseURL);
	try {
		const { path, key } = await (await page.request.post(`${s.api}/apps/${s.id}/links`, { headers: H, data: { label: 'Ana Lima' } })).json();
		await v.page.goto(path);
		await expect(v.page.getByRole('heading', { name: 'Orders of the week' })).toBeVisible();
		const phone = await onHomeScreen(v.page);
		expect(phone.errors).toEqual([]);
		expect(phone.manifest.name).toBe('Harbor Coffee');
		expect(JSON.stringify(phone.manifest)).not.toContain(key);
		// What the icon opens is this address, in a window with the same person.
		const icon = await v.context.newPage();
		await icon.goto(phone.manifest.start_url);
		await expect(icon.getByRole('heading', { name: 'Orders of the week' })).toBeVisible();
	} finally {
		await v.context.close();
		await s.remove();
	}
});

// Names under localhost lead to this machine in the browser too: the whole
// way of an app with a domain, at the domain and at a path of one.
for (const at of ['', '/shop']) {
	test(`an app at ${at ? 'a path of a domain' : 'its own domain'} is given to people there`, async ({ page, browser, baseURL, isMobile }) => {
		const s = await shop(
			page,
			(table) => [
				{
					title: 'Home',
					path: '',
					blocks: [block('heading', [0, 0, 12, 2], { text: 'Orders of the week' }), block('table', [0, 2, 12, 6], { table, title: 'Orders' })]
				}
			],
			{ access: 'restricted' }
		);
		const host = `harbor-${s.id.slice(-8)}${at ? '-path' : ''}.localhost`;
		const home = `http://${host}:${new URL(baseURL!).port}`;
		const { slug } = await s.saved();
		const domain = `${s.api}/infra/domain`;
		const made = await page.request.post(domain, { headers: H, data: { name: host, to: at ? { [at]: `app/${slug}` } : `app/${slug}` } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const v = await visitor(browser, baseURL);
		try {
			// The settings say the address, and the link made there leads to it.
			await page.goto(`/apps/${s.id}/edit`);
			await choose(page, 'App settings');
			const settings = page.getByRole('dialog');
			await expect(settings.getByText(home + at, { exact: true })).toBeVisible();
			await settings.getByLabel('Who is it for?').fill('Ana Lima');
			await settings.getByRole('button', { name: 'Create link' }).click();
			const link = settings.getByText(`${home}${at || '/'}#key=`);
			await expect(link).toBeVisible();
			await settings.getByText('Address', { exact: true }).scrollIntoViewIfNeeded();
			if (!at) await shot(page, 'app-domain');

			await v.page.goto((await link.textContent())!.trim());
			await expect(v.page.getByRole('heading', { name: 'Orders of the week' })).toBeVisible();
			await expect(v.page.getByRole('cell', { name: 'Cheese bread' })).toBeVisible();
			await expect(v.page).toHaveURL(home + (at || '/'));
			const phone = await onHomeScreen(v.page);
			expect(phone.errors).toEqual([]);
			expect(phone.manifest).toMatchObject({ name: 'Harbor Coffee', start_url: at || '/', scope: at || '/' });
			// The icons it names are there too.
			for (const icon of phone.manifest.icons) expect((await v.page.request.get(home + icon.src)).ok()).toBeTruthy();
		} finally {
			await v.context.close();
			await page.request.delete(`${domain}/${host}`, { headers: H });
			await s.remove();
		}
	});
}

// The icon opens a window with no address bar: an app for members asks who
// they are there, instead of leaving for the panel.
test('an app for members on a home screen signs people in itself', async ({ page, browser, baseURL }) => {
	const s = await shop(page, () => [{ title: 'Home', path: '', blocks: [block('heading', [0, 0, 12, 2], { text: 'Orders of the week' })] }]);
	const v = await visitor(browser, baseURL);
	try {
		await v.page.addInitScript(() => Object.defineProperty(navigator, 'standalone', { value: true }));
		await v.page.goto(`/apps/${s.id}`);
		await expect(v.page.getByRole('heading', { name: 'Sign in to open this app' })).toBeVisible();
		await expect(v.page).toHaveURL(new RegExp(`/apps/${s.id}$`));
	} finally {
		await v.context.close();
		await s.remove();
	}
});

for (const scheme of ['light', 'dark'] as const) {
	test(`a visitor sees every block, and what is not ready yet (${scheme})`, async ({ page, browser, baseURL }) => {
		const s = await shop(
			page,
			(table) => [
				{
					title: 'Home',
					path: '',
					filters: [{ kind: 'select', column: 'item', table }, { kind: 'period', column: 'created_at' }],
					blocks: [
						block('stat', [0, 0, 4, 3], { table }),
						block('gauge', [4, 0, 4, 5], { table, max: 4 }),
						block('button', [8, 0, 4, 2], { label: 'Call the shop', workflow: 'nobody' }),
						block('chart', [0, 5, 6, 7], { table, x: 'item', y: 'amount', kind: 'bar' }),
						block('table', [6, 5, 6, 7], { table, title: 'Orders', columns: 'item, amount' }),
						block('list', [0, 12, 6, 6], { table, title: 'Last ones', titleColumn: 'item', meta: 'amount' }),
						block('chart', [6, 12, 6, 6], { table }),
						block('text', [0, 18, 12, 2], { text: 'Written for later' }, { style: { hide: ['desktop', 'tablet', 'phone'] } })
					]
				}
			],
			{ access: 'public' }
		);
		const v = await visitor(browser, baseURL, scheme);
		const errors: string[] = [];
		v.page.on('pageerror', (e) => errors.push(e.message));
		try {
			await v.page.goto(`/apps/${s.id}`);
			await expect(v.page.getByRole('cell', { name: 'Cheese bread' })).toBeVisible();
			await expect(v.page.getByText('This part of the page is not ready yet.')).toHaveCount(1);
			await expect(v.page.getByRole('button', { name: 'Call the shop' })).toBeEnabled();
			await expect(v.page.getByText('Written for later')).toHaveCount(0);
			await noSidewaysScroll(v.page);
			await shot(v.page, `visitor-${scheme}`);
			if (process.env.SHOTS) await v.page.screenshot({ path: `${process.env.SHOTS}/${page.viewportSize()!.width < 640 ? 'phone' : 'desktop'}-visitor-${scheme}-whole.png`, fullPage: true });
			// The filter takes its choices from the table, whose name stays here.
			await v.page.getByLabel('Item', { exact: true }).click();
			await v.page.getByRole('option', { name: 'Espresso' }).click();
			await expect(v.page.getByRole('cell', { name: 'Cheese bread' })).toHaveCount(0);
			await expect(v.page.getByRole('cell', { name: 'Espresso' })).toBeVisible();
			expect(errors).toEqual([]);
		} finally {
			await v.context.close();
			await s.remove();
		}
	});
}

for (const mode of ['light', 'dark'] as const) {
	// Whoever does something on a page sees what it changed there, at once.
	test(`what people do on a page shows in all of it (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const s = await shop(page, (table) => [
			{
				title: 'Orders',
				path: '',
				refresh: -1,
				filters: [{ kind: 'period', column: 'created_at', default: 'week' }],
				blocks: [
					block('stat', [0, 0, 6, 3], { label: 'Orders', table, op: 'count' }),
					block('stat', [6, 0, 6, 3], { label: 'To be paid', table, op: 'count', where: [{ column: 'paid', op: 'eq', value: 'false' }] }),
					block('table', [0, 3, 12, 6], { table, title: 'The list', edit: true, columns: [{ column: 'item' }, { column: 'amount', label: 'Price of the order' }, 'created_at', 'paid'] }),
					block('form', [0, 9, 12, 6], { table, title: 'A new order', fields: [{ label: 'What is it?', column: 'item', type: 'text', required: true }] })
				]
			},
			{
				title: 'By item',
				path: 'items',
				filters: [{ kind: 'select', column: 'item', table, default: 'Espresso' }],
				blocks: [block('list', [0, 0, 12, 6], { table, titleColumn: 'item' })]
			}
		]);
		const number = (label: string) => page.locator('[data-block], .app-block').filter({ hasText: label }).first();
		try {
			await page.goto(`/apps/${s.id}`);
			await expect(number('Orders')).toContainText('2');
			// The bread has nothing in "paid": it is not paid.
			await expect(number('To be paid')).toContainText('1');
			await expect(page.getByRole('columnheader')).toHaveText(['Item', 'Price of the order', 'Created on', 'Paid']);
			// Every frame is whole: nothing that holds a block cuts it.
			expect(
				await page.evaluate(() =>
					[...document.querySelectorAll('.app-inner > *')].filter((el) => {
						const [box, frame] = [el.parentElement!.getBoundingClientRect(), el.getBoundingClientRect()];
						return getComputedStyle(el.parentElement!).overflow === 'hidden' && (frame.left < box.left + 0.9 || frame.right > box.right - 0.9 || frame.top < box.top + 0.9);
					}).length
				)
			).toBe(0);

			// The switch is in reach, on a phone too.
			const unpaid = page.getByRole('row').filter({ hasText: 'Cheese bread' }).getByRole('switch', { name: 'Paid' });
			const box = (await unpaid.boundingBox())!;
			expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
			await shot(page, `orders-${mode}`);
			await unpaid.click();
			await expect(number('To be paid')).toContainText('0');

			await page.getByLabel('What is it?').fill('Apple cake');
			await page.getByRole('button', { name: 'Send', exact: true }).click();
			await expect(number('Orders')).toContainText('3');
			await expect(number('To be paid')).toContainText('1');
			await expect(page.getByRole('cell', { name: 'Apple cake' })).toBeVisible();

			await page.getByLabel('Period', { exact: true }).click();
			await shot(page, `periods-${mode}`);
			await page.getByRole('option', { name: 'This month' }).click();
			await expect(number('Orders')).toContainText('3');
			await noSidewaysScroll(page);
			await expect(page.getByRole('listbox')).toHaveCount(0);
			if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${page.viewportSize()!.width < 640 ? 'phone' : 'desktop'}-orders-${mode}-whole.png`, fullPage: true });

			// A choice that starts at one of them lets go of it with "All".
			await page.getByRole('link', { name: 'By item' }).click();
			const list = page.locator('.app-block').first();
			await expect(list.getByText('Espresso')).toBeVisible();
			await expect(list.getByText('Cheese bread')).toHaveCount(0);
			await page.getByLabel('Item', { exact: true }).click();
			await page.getByRole('option', { name: 'All', exact: true }).click();
			await expect(list.getByText('Cheese bread')).toBeVisible();
		} finally {
			await s.remove();
		}
	});
}

test('what a button did shows as soon as it is done, also when it failed half way', async ({ page }) => {
	const s = await shop(page, (table) => [
		{
			title: 'Orders',
			path: '',
			refresh: -1,
			blocks: [
				block('stat', [0, 0, 6, 3], { label: 'Orders', table, op: 'count' }),
				block('button', [6, 0, 6, 1], { label: 'One more coffee' }),
				block('button', [6, 1, 6, 1], { label: 'A coffee and a tea' })
			]
		}
	]);
	const send = async (method: 'post' | 'put', path: string, data: object) => {
		const r = await page.request[method](s.api + path, { headers: H, data });
		expect(r.ok(), await r.text()).toBeTruthy();
		return r.json();
	};
	const step = (id: string, type: string, name: string, params: object, x: number) => ({ id, type, name, params, position: { x, y: 0 } });
	const link = (source: string, target: string) => ({ id: source + target, source, sourcePort: 'main', target, targetPort: 'main' });
	const made: string[] = [];
	const workflow = async (name: string, more: object[], links: object[]) => {
		const keep = [step('a', 'trigger.called', 'Called', {}, 0), step('b', 'table.insert', 'Keep it', { table: s.table, values: [{ name: 'item', value: 'Coffee' }] }, 300)];
		const { id } = await send('post', '/workflows', { name, graph: { nodes: [...keep, ...more], edges: [link('a', 'b'), ...links] } });
		made.push(id);
		await send('post', `/workflows/${id}/publish`, {});
		return id;
	};
	try {
		const app = await s.saved();
		const buttons = app.pages[0].sections[0].blocks.filter((b: any) => b.type === 'button');
		buttons[0].props.workflow = await workflow('Keep a coffee', [], []);
		buttons[1].props.workflow = await workflow('Keep a coffee and a tea', [step('c', 'core.stop', 'No tea', { message: 'There is no tea today' }, 600)], [link('b', 'c')]);
		await send('put', `/apps/${s.id}`, app);
		await page.goto(`/apps/${s.id}`);
		const number = page.locator('.app-block').filter({ hasText: 'Orders' }).first();
		await expect(number).toContainText('2');
		await page.getByRole('button', { name: 'One more coffee' }).click();
		await expect(number).toContainText('3');
		await page.getByRole('button', { name: 'A coffee and a tea' }).click();
		await expect(page.getByText(/There is no tea today/)).toBeVisible();
		await expect(number).toContainText('4');
	} finally {
		for (const id of made) await page.request.delete(`${s.api}/workflows/${id}`, { headers: H });
		await s.remove();
	}
});

for (const mode of ['light', 'dark'] as const) {
	test(`charts by a yes/no column say Yes and No (${mode})`, async ({ page }) => {
		await theme(page, mode);
		// The bread has nothing in "paid": it counts as no, not as a third kind.
		const s = await shop(page, (table) => [
			{
				title: 'Charts',
				path: '',
				blocks: [
					block('chart', [0, 0, 6, 6], { title: 'Paid or not', table, kind: 'pie', x: 'paid', op: 'count' }),
					block('chart', [6, 0, 6, 6], { title: 'By item', table, kind: 'bar', x: 'item', op: 'count', series: 'paid' })
				]
			}
		]);
		try {
			await page.goto(`/apps/${s.id}`);
			for (const title of ['Paid or not', 'By item']) {
				const chart = page.locator('.app-block').filter({ hasText: title });
				await expect(chart.getByText('Yes', { exact: true }).first()).toBeVisible();
				await expect(chart.getByText('No', { exact: true }).first()).toBeVisible();
				await expect(chart.getByText(/^(—|true|false)$/)).toHaveCount(0);
			}
			await noSidewaysScroll(page);
			await shot(page, `charts-${mode}`);
		} finally {
			await s.remove();
		}
	});
}

test('turning a phone keeps what was being typed', async ({ page }) => {
	const s = await shop(page, (table) => [
		{
			title: 'Orders',
			path: '',
			blocks: [
				block('form', [0, 3, 12, 6], { table, title: 'A new order', fields: [{ label: 'What is it?', column: 'item', type: 'text', required: true }] }),
				block('stat', [0, 0, 6, 3], { label: 'Orders', table, op: 'count' })
			]
		}
	]);
	const what = page.getByLabel('What is it?');
	const turn = async (width: number, height: number, inGrid: number) => {
		await page.setViewportSize({ width, height });
		// Side by side on a grid, or one under the other.
		await expect(page.locator('.app-inner')).toHaveCount(inGrid);
	};
	try {
		await page.goto(`/apps/${s.id}`);
		await turn(390, 844, 0);
		await what.fill('Apple cake');
		await turn(844, 390, 2);
		await expect(what).toHaveValue('Apple cake');
		await turn(390, 844, 0);
		await expect(what).toHaveValue('Apple cake');
		await page.getByRole('button', { name: 'Send', exact: true }).click();
		await expect(page.locator('.app-block').filter({ hasText: 'Orders' }).first()).toContainText('3');
	} finally {
		await s.remove();
	}
});
