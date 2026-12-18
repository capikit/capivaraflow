import { test, expect, createWorkflow, noSidewaysScroll } from './fixtures';

const codeStep = {
	id: 'code',
	type: 'core.code',
	name: 'Join quotes',
	params: { code: 'return items;' },
	position: { x: 0, y: 0 }
};

test.describe('on a phone', () => {
	test.skip(({ isMobile }) => !isMobile, 'phone layout');

	// v0.1.41: an empty workflow opened on a blank Steps view.
	test('an empty workflow shows how to start', async ({ page }) => {
		const id = await createWorkflow(page, 'Empty one');
		await page.goto(`/workflow/${id}`);
		await page.getByRole('button', { name: 'Steps' }).click();
		await expect(page.getByText('What should this workflow do?')).toBeVisible();
		await expect(page.getByText('or add the first step yourself')).toBeVisible();
		await noSidewaysScroll(page);
	});

	// v0.1.41: a step's settings were squeezed beside its data.
	test('a step opens full screen with tabs', async ({ page }) => {
		const id = await createWorkflow(page, 'With a step', [codeStep]);
		await page.goto(`/workflow/${id}`);
		await page.getByRole('button', { name: 'Steps' }).click();
		await page
			.getByRole('listitem')
			.getByRole('button', { name: /Join quotes/ })
			.click();
		for (const tab of ['Parameters', 'Settings', 'Input', 'Output']) {
			await expect(page.getByRole('tab', { name: tab, exact: true })).toBeVisible();
		}
		await expect(page.getByRole('tab', { name: 'Node settings' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Test', exact: true })).toBeVisible();
		await page.getByRole('tab', { name: 'Output' }).click();
		await expect(page.getByRole('tab', { name: 'Output' })).toHaveAttribute('data-state', 'active');
		await noSidewaysScroll(page);
	});
});

test.describe('on a desktop', () => {
	test.skip(({ isMobile }) => !!isMobile, 'desktop layout');

	test('a step opens beside its data, without phone tabs', async ({ page }) => {
		const id = await createWorkflow(page, 'Desktop step', [codeStep]);
		await page.goto(`/workflow/${id}`);
		await page.getByText('Join quotes').first().dblclick();
		// The desktop split: settings and data side by side.
		await expect(page.getByRole('tab', { name: 'Node settings' })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Parameters' })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Input' })).toBeVisible();
	});
});

// Bug from a phone: the full code editor's menu bar ran past the screen's edge
// (Run and Close cut off) and long lines ran off it too.
test.describe('the full code editor on a phone', () => {
	test.skip(({ isMobile }) => !isMobile, 'phone layout');

	test('fits the screen and wraps long lines', async ({ page }) => {
		const long = `// ${'a long comment that does not fit on a phone '.repeat(3)}\nreturn items;`;
		const id = await createWorkflow(page, 'Code on a phone', [
			{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
			{ ...codeStep, params: { code: long }, position: { x: 300, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		await page
			.getByRole('listitem')
			.getByRole('button', { name: /Join quotes/ })
			.click();
		await page
			.getByRole('button', { name: 'Open in full editor' })
			.filter({ visible: true })
			.first()
			.click();
		const dialog = page.getByRole('dialog');
		await expect(dialog.locator('.cm-editor')).toBeVisible();

		// Nothing of the window lies outside the screen, and its buttons show.
		const width = page.viewportSize()!.width;
		const box = (await dialog.boundingBox())!;
		expect(box.x).toBeGreaterThanOrEqual(0);
		expect(box.x + box.width).toBeLessThanOrEqual(width + 1);
		for (const name of ['Menu', 'Run', 'Close']) {
			const b = (await dialog.getByRole('button', { name, exact: true }).boundingBox())!;
			expect(b.x + b.width, `${name} is on screen`).toBeLessThanOrEqual(width);
		}
		// The editor does not scroll sideways: the comment wraps.
		const scroller = dialog.locator('.cm-scroller');
		expect(await scroller.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);

		// The menus are one tap away.
		await dialog.getByRole('button', { name: 'Menu', exact: true }).click();
		await page.getByRole('menuitem', { name: 'View' }).click();
		await expect(page.getByRole('menuitemcheckbox', { name: 'Wrap long lines' })).toBeChecked();
		await page.keyboard.press('Escape');
	});
});
