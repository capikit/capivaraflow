import { test, expect, workspace, theme, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };

// A date typed as a day ("2026-12-10") is stored as that day's midnight in UTC.
// West of Greenwich it used to show as the evening before, with a time
// ("12/9/26, 9:00 PM" in a table, "12/9, 9 PM" under a bar).
test.use({ timezoneId: 'America/Sao_Paulo' });

for (const mode of ['light', 'dark'] as const) {
	test(`a day with no time shows as that day (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const table = `days_${Date.now()}`;
		let r = await page.request.post(`/api/v1/workspaces/${ws}/tables`, {
			headers: H,
			data: {
				name: table,
				columns: [
					{ name: 'day', type: 'date' },
					{ name: 'at', type: 'date' },
					{ name: 'total', type: 'number' }
				]
			}
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		r = await page.request.post(`/api/v1/workspaces/${ws}/tables/${table}/rows`, {
			headers: H,
			data: [{ day: '2026-12-10', at: '2026-12-10T15:30:00Z', total: 10 }]
		});
		expect(r.ok(), await r.text()).toBeTruthy();

		await page.goto(`/data?table=${table}`);
		// The day alone, and the instant in the reader's time (a row on a
		// desktop, a card on a phone).
		await expect(page.getByText('12/10/26', { exact: true }).filter({ visible: true })).toHaveCount(
			1
		);
		await expect(page.getByText('12/10/26, 12:30 PM').filter({ visible: true })).toHaveCount(1);
		await expect(page.getByText('12/9/26')).toHaveCount(0);
		await noSidewaysScroll(page);

		// The same day under a bar of an app's chart.
		r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
			headers: H,
			data: {
				name: `Days ${table}`,
				slug: table.replace('_', '-'),
				pages: [
					{
						title: 'Days',
						path: '',
						blocks: [
							{
								id: 'c',
								type: 'chart',
								x: 0,
								y: 0,
								w: 12,
								h: 7,
								props: { title: 'By day', table, kind: 'bar', x: 'day', y: 'total', op: 'sum' }
							}
						]
					}
				]
			}
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		await page.goto(`/apps/${(await r.json()).id}`);
		await expect(page.getByText('Dec 10', { exact: true })).toBeVisible();
		await expect(page.getByText('9 PM')).toHaveCount(0);
		await noSidewaysScroll(page);
	});
}

// The assistant's round button sits over the bottom right corner, where the
// table's page buttons used to be: it covered "Next".
test('the page buttons of a table are clear of the assistant button', async ({ page }) => {
	const ws = await workspace(page);
	const table = `pages_${Date.now()}`;
	const r = await page.request.post(`/api/v1/workspaces/${ws}/tables`, {
		headers: H,
		data: { name: table, columns: [{ name: 'n', type: 'number' }] }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const row = await page.request.post(`/api/v1/workspaces/${ws}/tables/${table}/rows`, {
		headers: H,
		data: [{ n: 1 }]
	});
	expect(row.ok(), await row.text()).toBeTruthy();
	await page.goto(`/data?table=${table}`);
	const nextButton = page.getByRole('button', { name: 'Next', exact: true });
	const dockButton = page.getByRole('button', { name: 'Open the assistant' });
	await expect(nextButton).toBeVisible();
	await expect(dockButton).toBeVisible();
	const next = await nextButton.boundingBox();
	const dock = await dockButton.boundingBox();
	expect(next && dock).toBeTruthy();
	const apart =
		next!.x + next!.width <= dock!.x ||
		dock!.x + dock!.width <= next!.x ||
		next!.y + next!.height <= dock!.y ||
		dock!.y + dock!.height <= next!.y;
	expect(apart, 'the assistant button covers Next').toBeTruthy();
	await noSidewaysScroll(page);
});
