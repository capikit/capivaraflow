import { test, expect, noSidewaysScroll, theme } from './fixtures';
import { add, onPhone, saved, set, shop, shot } from './apps';

const block = (type: string, at: [number, number, number, number], props: object, more: object = {}) => ({ type, x: at[0], y: at[1], w: at[2], h: at[3], props, ...more });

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

	for (const mode of ['light', 'dark'] as const) {
		// What a mouse does with a block has buttons too: on a phone there is
		// no other way.
		test(`a block moves and takes another size with buttons (${mode})`, async ({ page }) => {
			await theme(page, mode);
			const s = await shop(page, (table) => [
				{
					title: 'Home',
					path: '',
					blocks: [
						block('heading', [0, 0, 12, 2], { text: 'Orders of the shop' }, { id: 'title' }),
						block('stat', [0, 2, 6, 3], { label: 'All', table, op: 'count' }, { id: 'all' }),
						block('stat', [6, 2, 6, 3], { label: 'Total', table, op: 'sum', column: 'amount' }, { id: 'total' }),
						block('table', [0, 5, 12, 5], { table }, { id: 'rows' })
					]
				}
			]);
			const at = async (id: string) => {
				const b = (await s.saved()).pages[0].sections[0].blocks.find((x: { id: string }) => x.id === id);
				return `${b.x} ${b.y} ${b.w} ${b.h}`;
			};
			try {
				await page.goto(`/apps/${s.id}/edit`);
				const chosen = page.locator('[data-block="total"]');
				await chosen.locator('[role=button], button').first().click();
				const panel = page.getByRole('complementary', { name: 'Block settings' });
				const [up, down] = [panel.getByRole('button', { name: 'Move up' }), panel.getByRole('button', { name: 'Move down' })];
				await up.click(); // before the one beside it
				await expect.poll(() => at('total')).toBe('0 2 6 3');
				expect(await at('all')).toBe('6 2 6 3');
				await up.click(); // the whole row before the title
				await expect.poll(() => at('total')).toBe('0 0 6 3');
				await expect.poll(() => at('title')).toBe('0 3 12 2');
				await expect(up).toBeDisabled();
				await down.click();
				await down.click();
				await expect.poll(() => at('title')).toBe('0 0 12 2');
				await shot(page, `block-moves-${mode}`);

				await page.getByRole('tab', { name: 'Style' }).click();
				await page.getByRole('radio', { name: 'A third' }).click();
				await expect.poll(async () => (await at('total')).split(' ')[2]).toBe('4');
				await page.getByRole('radio', { name: 'Right', exact: true }).first().click();
				await expect.poll(async () => (await at('total')).split(' ')[0]).toBe('8');
				await page.getByRole('button', { name: 'Taller' }).click();
				await expect.poll(async () => (await at('total')).split(' ')[3]).toBe('4');
				await noSidewaysScroll(page);
				await shot(page, `block-size-${mode}`);
				if (!onPhone(page)) {
					// The arrows move what was clicked, with no Tab before.
					await chosen.locator('[role=button]').first().click();
					await page.keyboard.press('ArrowLeft');
					await expect.poll(async () => (await at('total')).split(' ')[0]).toBe('7');
				}
			} finally {
				await s.remove();
			}
		});

		// The settings that ask for a column offer the table's, and a filter
		// waits for its own without a complaint.
		test(`columns are chosen from a list (${mode})`, async ({ page }) => {
			await theme(page, mode);
			const s = await shop(page, (table) => [{ title: 'Home', path: '', blocks: [block('table', [0, 0, 12, 6], { table, columns: 'item, amount' }, { id: 'rows' })] }]);
			const page0 = async () => (await s.saved()).pages[0];
			try {
				await page.goto(`/apps/${s.id}/edit`);
				await page.locator('[data-block="rows"]').locator('[role=button], button').first().click();
				// What was written as text is a list, and a column has a title.
				await expect(page.getByLabel('Column', { exact: true })).toHaveCount(2);
				expect(await page.getByLabel('Column', { exact: true }).first().evaluate((el: HTMLInputElement) => [...el.list!.options].map((o) => o.value))).toEqual(['item', 'amount', 'paid', 'id', 'created_at', 'updated_at']);
				const title = page.getByLabel('Title', { exact: true }).last(); // the first is the table's
				await title.fill('Price');
				await title.press('Tab');
				await expect(page.locator('[data-block="rows"]').getByRole('columnheader')).toHaveText(['Item', 'Price']);
				await expect.poll(async () => (await page0()).sections[0].blocks[0].props.columns).toEqual([{ column: 'item' }, { column: 'amount', label: 'Price' }]);
				await shot(page, `columns-${mode}`);

				await page.getByRole('button', { name: 'Page settings' }).click();
				await page.getByRole('button', { name: 'Search', exact: true }).click();
				await expect.poll(async () => (await page0()).filters?.map((f: { column: string }) => f.column)).toEqual(['item']);
				await page.getByRole('button', { name: 'Choice', exact: true }).click();
				await expect(page.getByText('Until then the filter is not saved.')).toBeVisible();
				await saved(page);
				await shot(page, `filters-${mode}`);
				await page.getByLabel('Column', { exact: true }).nth(1).fill('item');
				await page.getByLabel('Column', { exact: true }).nth(1).press('Tab');
				await expect(page.getByText('Until then the filter is not saved.')).toHaveCount(0);
				await expect.poll(async () => (await page0()).filters.map((f: { kind: string; table?: string }) => `${f.kind} ${f.table ?? ''}`)).toEqual(['search ', `select ${s.table}`]);
				await expect(page.getByRole('button', { name: 'Not saved' })).toHaveCount(0);
			} finally {
				await s.remove();
			}
		});
	}

	test('the outline of the page says the name of a table as it is', async ({ page }) => {
		test.skip(onPhone(page), 'on a phone the outline is behind More, with the same names');
		const s = await shop(page, (table) => [{ title: 'Home', path: '', blocks: [block('table', [0, 0, 12, 6], { table }), block('text', [0, 6, 12, 2], { text: '# Our **prices**' })] }]);
		try {
			await page.goto(`/apps/${s.id}/edit`);
			const layers = page.getByRole('complementary', { name: 'Layers' });
			await expect(layers.getByText(s.table, { exact: true })).toBeVisible();
			await expect(layers.getByText('Our prices', { exact: true })).toBeVisible();
		} finally {
			await s.remove();
		}
	});

	// The list and the editor say who opens an app in the words of the choice.
	test('the list of apps says who can open each', async ({ page }) => {
		const s = await shop(page, () => [{ title: 'Home', path: '', blocks: [block('heading', [0, 0, 12, 2], { text: 'Welcome in' })] }], { name: `Harbor ${Date.now()}`, access: 'restricted' });
		const { name } = await s.saved();
		try {
			await page.goto('/apps');
			const card = page.locator('[data-slot="context-menu-trigger"]').filter({ hasText: name });
			await expect(card).toContainText('1 block');
			await expect(card).not.toContainText('1 blocks');
			if (onPhone(page)) await expect(card.getByLabel('Personal links')).toBeVisible();
			else await expect(card.getByText('Personal links')).toBeVisible();
			await shot(page, 'list-of-apps');
			await page.goto(`/apps/${s.id}/edit`);
			if (!onPhone(page)) await expect(page.getByRole('banner').getByText('Personal links')).toBeVisible();
		} finally {
			await s.remove();
		}
	});

	for (const mode of ['light', 'dark'] as const) {
		test(`on a phone the name, the settings and the assistant have their place (${mode})`, async ({ page }) => {
			test.skip(!onPhone(page), 'the header of a phone');
			await theme(page, mode);
			const s = await shop(page, (table) => [{ title: 'Home', path: '', blocks: [block('stat', [0, 0, 12, 3], { label: 'Orders', table, op: 'count' })] }, { title: 'Prices', path: 'prices' }]);
			try {
				await page.goto(`/apps/${s.id}/edit`);
				await saved(page);
				const name = page.getByRole('heading', { level: 1, name: 'Harbor Coffee' });
				expect(await name.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
				const small = (of: typeof page | ReturnType<typeof page.locator>) =>
					of.getByRole('button').evaluateAll((all) =>
						all.filter((el) => el.getBoundingClientRect().height < 39.5 || el.getBoundingClientRect().width < 39.5).map((el) => el.getAttribute('aria-label') ?? el.textContent)
					);
				expect(await small(page.getByRole('banner'))).toEqual([]);

				await page.getByRole('button', { name: 'Page settings' }).click();
				const panel = page.getByRole('complementary', { name: 'Page settings' });
				await expect(panel.getByText('Filters of the page')).toBeVisible();
				for (const field of ['Page title', 'Group in the menu', 'Read the data again']) {
					expect((await panel.getByLabel(field, { exact: true }).boundingBox())!.height, field).toBeGreaterThan(39.5);
				}
				const round = page.getByRole('button', { name: 'Open the assistant' });
				await expect
					.poll(async () => (await round.boundingBox())!.y + (await round.boundingBox())!.height)
					.toBeLessThanOrEqual((await panel.boundingBox())!.y);
				await shot(page, `page-settings-${mode}`);
				await page.locator('[data-block]').getByRole('button').first().click();
				await expect(page.getByRole('complementary', { name: 'Block settings' }).getByLabel('Table*', { exact: true })).toHaveValue(s.table);
				await shot(page, `block-settings-${mode}`);
				await page.getByRole('button', { name: 'More', exact: true }).click();
				await expect(page.getByRole('menuitem')).toHaveText(['Redo', 'Versions', 'Layers', 'Theme', 'App settings', 'Open app']);
				await shot(page, `more-${mode}`);
				await page.getByRole('menuitem', { name: 'Layers' }).click();
				await expect(page.getByRole('dialog', { name: 'Layers' }).getByText('Number')).toBeVisible();
				await shot(page, `layers-${mode}`);
				await noSidewaysScroll(page);
			} finally {
				await s.remove();
			}
		});
	}

	// On a tablet a finger scrolls the page: it drags the block chosen before,
	// and no other.
	test('a finger drags only the block it chose', async ({ page, browser, baseURL }) => {
		test.skip(onPhone(page), 'a phone has the buttons');
		const s = await shop(page, (table) => [{ title: 'Home', path: '', blocks: [block('stat', [0, 0, 6, 3], { label: 'All', table, op: 'count' }, { id: 'all' })] }]);
		const context = await browser.newContext({ baseURL, storageState: await page.context().storageState(), viewport: { width: 1024, height: 768 }, hasTouch: true, isMobile: true });
		const tablet = await context.newPage();
		const cdp = await context.newCDPSession(tablet);
		const chosen = tablet.locator('[data-block="all"]');
		const at = async () => (({ x, y }) => `${x} ${y}`)((await s.saved()).pages[0].sections[0].blocks[0]);
		const slide = async (by: number) => {
			const box = (await chosen.boundingBox())!;
			const [x, y] = [box.x + 60, box.y + 60];
			await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
			for (let i = 1; i <= 6; i++) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: y + (by * i) / 6 }] });
			await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
		};
		try {
			await tablet.goto(`/apps/${s.id}/edit`);
			await expect(chosen.getByText('2', { exact: true })).toBeVisible();
			await slide(170);
			await expect(tablet.getByRole('complementary', { name: 'Block settings' })).toHaveCount(0);
			await chosen.getByRole('button').first().tap();
			await expect(tablet.getByRole('complementary', { name: 'Block settings' })).toBeVisible();
			expect(await at()).toBe('0 0');
			await slide(170);
			await expect.poll(at).toBe('0 3');
			await shot(tablet, 'tablet');
		} finally {
			await context.close();
			await s.remove();
		}
	});
});
