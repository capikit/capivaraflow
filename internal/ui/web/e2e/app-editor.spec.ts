import { test, expect, theme } from './fixtures';
import { add, saved, set, shop, shot } from './apps';

test.describe('app editor', () => {
	// A block shows its table's rows as soon as the table is chosen, before
	// and after the app is saved, and the page never stops answering.
	for (const [block, seen] of [
		['Table', 'Cheese bread'],
		['List', 'Choose the main text column'],
		['Number', '2'],
		['Gauge', '2'],
		['Chart', 'Choose the column of the horizontal axis']
	] as const) {
		test(`a new ${block} block takes its table`, async ({ page }) => {
			const errors: string[] = [];
			page.on('pageerror', (e) => errors.push(e.message));
			const s = await shop(page);
			try {
				await page.goto(`/apps/${s.id}/edit`);
				await add(page, block);
				await expect(page.getByText('Choose a table in the block settings')).toBeVisible();
				await saved(page);
				await set(page, 'Table*', s.table);
				const canvas = page.locator('[data-block]');
				await expect(canvas.getByText(seen, { exact: false }).first()).toBeVisible();
				// Saved, it still shows them, and the editor still answers.
				await saved(page);
				await expect(canvas.getByText(seen, { exact: false }).first()).toBeVisible();
				await shot(page, `new-${block.toLowerCase()}`);
				await add(page, 'Heading');
				await expect(canvas).toHaveCount(2);
				expect(errors).toEqual([]);
			} finally {
				await s.remove();
			}
		});
	}

	// With changes that wait to be saved, the canvas shows what the page on
	// the screen would, not what was saved before.
	test('blocks show their data before the app is saved', async ({ page }) => {
		const s = await shop(page);
		await page.addInitScript(() => localStorage.setItem('capivaraflow.autosave', 'off'));
		try {
			await page.goto(`/apps/${s.id}/edit`);
			await add(page, 'Number');
			await set(page, 'Table*', s.table);
			const canvas = page.locator('[data-block]');
			await expect(canvas.getByText('2', { exact: true })).toBeVisible();
			await page.getByLabel('Show', { exact: true }).click();
			await page.getByRole('option', { name: 'Sum' }).click();
			await expect(canvas.getByText('Choose the column in the block settings')).toBeVisible();
			await set(page, 'Column', 'amount');
			await expect(canvas.getByText('15', { exact: true })).toBeVisible();
			await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeVisible();
		} finally {
			await page.evaluate(() => localStorage.removeItem('capivaraflow.autosave'));
			await s.remove();
		}
	});
});
