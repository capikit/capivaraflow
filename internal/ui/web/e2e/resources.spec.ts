import { test, expect, workspace, createWorkflow, noSidewaysScroll, theme } from './fixtures';

// The workflow's Resources panel lists the tables its steps use (and says
// when one is missing), with links to where they live.

const H = { 'X-Requested-With': 'capivaraflow' };

for (const mode of ['light', 'dark'] as const) {
	test(`the Resources panel lists what the steps use (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const table = `orders_${Date.now()}`;
		const r = await page.request.post(`/api/v1/workspaces/${ws}/tables`, {
			headers: H,
			data: { name: table, columns: [{ name: 'total', type: 'number' }] }
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		const id = await createWorkflow(page, 'Uses tables', [
			{
				id: 'a',
				type: 'table.insert',
				name: 'Save order',
				params: { table },
				position: { x: 0, y: 0 }
			},
			{
				id: 'b',
				type: 'table.query',
				name: 'Read old',
				params: { table: 'ghost_table' },
				position: { x: 300, y: 0 }
			}
		]);
		await page.goto(`/workflow/${id}`);
		if (isMobile) {
			await page.getByRole('button', { name: 'More' }).click();
			await page.getByRole('menuitem', { name: 'Resources' }).click();
		} else {
			await page.getByRole('button', { name: 'Resources' }).click();
		}
		const sheet = page.getByRole('dialog');
		await expect(sheet.getByRole('heading', { name: 'Resources' })).toBeVisible();
		const data = sheet.getByRole('region', { name: 'Data' });
		await expect(data.getByRole('link', { name: new RegExp(table) })).toContainText(
			'Used by Save order'
		);
		await expect(data.getByRole('link', { name: /ghost_table/ })).toContainText('Missing');
		await noSidewaysScroll(page);
		const box = await sheet.boundingBox();
		if (isMobile) expect(box!.width).toBeGreaterThanOrEqual(380); // full width on a phone

		await data.getByRole('link', { name: new RegExp(table) }).click();
		await expect(page).toHaveURL(new RegExp(`/data\\?table=${table}`));
	});
}

test('a workflow tied to nothing says so', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'once is enough');
	const id = await createWorkflow(page, 'Alone');
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Resources' }).click();
	await expect(page.getByRole('dialog').getByText('Nothing yet')).toBeVisible();
});
