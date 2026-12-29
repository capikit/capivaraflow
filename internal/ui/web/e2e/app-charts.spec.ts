import { test, expect, workspace, theme, noSidewaysScroll, shot } from './fixtures';
import type { Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };

// A chart of the orders by the moment each was made had a bar for each order,
// named by its day and its hour. It has one for each day now, month or year.
test.use({ timezoneId: 'America/Sao_Paulo' });

const block = (y: number, props: object) => ({ type: 'chart', x: 0, y, w: 12, h: 7, props });

/** A shop's orders: three weeks of them, several a day and none on some days,
 *  each with a second date over the last fourteen months. */
async function orders(page: Page) {
	const ws = await workspace(page);
	const table = `orders_${Date.now()}_${Math.floor(Math.random() * 1000)}`;
	const post = async (path: string, data: unknown) => {
		const r = await page.request.post(`/api/v1/workspaces/${ws}${path}`, { headers: H, data });
		expect(r.ok(), await r.text()).toBeTruthy();
		return r.json();
	};
	await post('/tables', {
		name: table,
		columns: [
			{ name: 'made', type: 'date' },
			{ name: 'paid', type: 'date' },
			{ name: 'amount', type: 'number' },
			{ name: 'city', type: 'text' }
		]
	});
	const rows = [];
	for (let i = 0; i < 50; i++) {
		// From December 1st, and on the 5th and the 6th nobody bought anything.
		const day = 1 + ((i * 5) % 21);
		if (day === 5 || day === 6) continue;
		rows.push({
			// 01:30 in Greenwich is the evening before where the reader is.
			made: `2026-12-${String(day + 1).padStart(2, '0')}T0${i % 3}:30:00Z`,
			paid: new Date(Date.UTC(2025, 10 + (i % 14), 1 + (i % 27), 15)).toISOString(),
			amount: 10 + ((i * 13) % 40),
			city: i % 3 ? 'Lisbon' : 'Porto'
		});
	}
	await post(`/tables/${table}/rows`, rows);
	return { ws, table, post };
}

for (const mode of ['light', 'dark'] as const) {
	test(`a chart over time has a point for each day or month (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const { table, post } = await orders(page);
		const app = await post('/apps', {
			name: `Orders ${table}`,
			slug: table.replaceAll('_', '-'),
			pages: [
				{
					title: 'Orders',
					path: '',
					blocks: [
						block(0, { title: 'Orders by day', table, kind: 'bar', x: 'made', op: 'count' }),
						block(7, { title: 'Sold by day', table, kind: 'line', x: 'made', op: 'sum', y: 'amount' }),
						block(14, { title: 'Sold by month', table, kind: 'bar', x: 'paid', op: 'sum', y: 'amount' }),
						block(21, { title: 'Sold by city and week', table, kind: 'area', x: 'made', by: 'week', op: 'sum', y: 'amount', series: 'city', stacked: true }),
						block(28, { title: 'Average of a day', table, kind: 'bar', x: 'made', op: 'avg', y: 'amount' }),
						block(35, { title: 'By year', table, kind: 'pie', x: 'paid', by: 'year', op: 'count' }),
						block(42, { title: 'The whole of it', table, kind: 'line', x: 'made', by: 'year', op: 'sum', y: 'amount' })
					]
				}
			]
		});

		await page.goto(`/apps/${app.id}`);
		const chart = (title: string) => page.locator('[data-slot=card]', { hasText: title });
		// The last day there is an order, and the days between as many as fit.
		await expect(chart('Orders by day').getByText('Dec 21', { exact: true })).toBeVisible();
		await expect(chart('Sold by day').getByText('Dec 21', { exact: true })).toBeVisible();
		await expect(chart('Sold by month').getByText('Dec 2026', { exact: true })).toBeVisible();
		await expect(chart('Sold by city and week').getByText('Dec 21', { exact: true })).toBeVisible();
		await expect(chart('By year').getByText('2026', { exact: true })).toBeVisible();
		// A line of one point shows it.
		await expect(chart('The whole of it').locator('circle')).toHaveCount(1);
		await expect(page.getByText(/\d:\d\d|[AP]M$/)).toHaveCount(0);
		await noSidewaysScroll(page);
		for (const title of ['Orders by day', 'Sold by month', 'Average of a day', 'The whole of it']) {
			await chart(title).scrollIntoViewIfNeeded();
			await shot(page, `charts-${title.toLowerCase().replaceAll(' ', '-')}`);
		}

		// The same page for who reads Portuguese.
		await page.evaluate(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
		await page.reload();
		await expect(chart('Orders by day').getByText('21 dez', { exact: true })).toBeVisible();
		await expect(chart('Sold by month').getByText('dez 2026', { exact: true })).toBeVisible();
		// The point under the mouse says which day it is, and how much.
		await chart('Sold by day').scrollIntoViewIfNeeded();
		const plot = (await chart('Sold by day').locator('svg').first().boundingBox())!;
		await page.mouse.move(plot.x + plot.width - 6, plot.y + plot.height / 2);
		await expect(page.getByText('21 dez 2026', { exact: true })).toBeVisible();
		await shot(page, 'charts-portuguese');
	});
}

test('who builds the app chooses the period of a chart', async ({ page }) => {
	const { table, post } = await orders(page);
	const app = await post('/apps', {
		name: `Periods ${table}`,
		slug: table.replaceAll('_', '-'),
		pages: [{ title: 'Orders', path: '', blocks: [{ ...block(0, { title: 'Orders', table, kind: 'bar', x: 'made', op: 'count' }), id: 'orders01' }] }]
	});
	await page.goto(`/apps/${app.id}/edit`);
	const drawn = page.locator('[data-block="orders01"]');
	await expect(drawn.getByText('Dec 21', { exact: true })).toBeVisible();
	await drawn.click();
	const by = page.getByLabel('Group the dates by');
	await by.scrollIntoViewIfNeeded();
	await expect(by).toContainText('Automatic');
	await shot(page, 'charts-setting');
	const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && r.url().includes('/apps/') && r.ok());
	await by.click();
	await page.getByRole('option', { name: 'Month', exact: true }).click();
	await expect(by).toContainText('Month');
	await saved;
	// Each row a point: there is nothing to group.
	const combine = page.getByLabel('Combine rows');
	await combine.click();
	await page.getByRole('option', { name: 'Each row is a point' }).click();
	await expect(by).toHaveCount(0);

	const visitor = await page.request.get(`/api/v1/apps/${app.id}`, { headers: H });
	expect(JSON.stringify(await visitor.json())).toContain('"by":"month"');
});
