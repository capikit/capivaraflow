import { test, expect, workspace, theme, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

test.use({ timezoneId: 'America/Sao_Paulo' });

// A spreadsheet chosen on the Data screen shows its rows at once, as its
// country writes them, and the same file can be chosen again.
for (const mode of ['light', 'dark'] as const) {
	test(`a spreadsheet is imported on the Data screen (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const table = `sales_${mode}_${Date.now()}`;
		const r = await page.request.post(`/api/v1/workspaces/${ws}/tables`, {
			headers: H,
			data: { name: table, columns: [{ name: 'vendedor', type: 'text' }] }
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		await page.goto(`/data?table=${table}`);
		const file = {
			name: 'vendas.csv',
			mimeType: 'text/csv',
			buffer: Buffer.from('Data;Vendedor;Valor\n01/12/2026;Ana;4.200,50\n15/12/2026;Bruno;980\n')
		};
		await page.locator('input[type="file"]').setInputFiles(file);
		await expect(page.getByText('2 rows imported')).toBeVisible();
		await expect(page.getByText('Bruno').filter({ visible: true })).toHaveCount(1);
		await expect(page.getByText('12/1/26', { exact: true }).filter({ visible: true })).toHaveCount(1);
		await noSidewaysScroll(page);
		if (shots) await page.screenshot({ path: `${shots}/import-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });

		await page.locator('input[type="file"]').setInputFiles(file);
		await expect(page.getByText('Bruno').filter({ visible: true })).toHaveCount(2);
		const t = await (await page.request.get(`/api/v1/workspaces/${ws}/tables/${table}`, { headers: H })).json();
		expect(t.columns).toEqual([
			{ name: 'vendedor', type: 'text' },
			{ name: 'data', type: 'date' },
			{ name: 'valor', type: 'number' }
		]);
	});
}
