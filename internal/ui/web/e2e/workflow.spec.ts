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
