import { test, expect, theme, noSidewaysScroll } from './fixtures';

// A server that cannot install a release by itself shows the command that
// does, with the project's address. The release is made up here.
for (const mode of ['light', 'dark'] as const) {
	test(`the updates panel gives the command to update by hand (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.route(/\/api\/v1\/update(\?.*)?$/, (r) =>
			r.fulfill({
				json: {
					current: 'v0.0.1',
					available: true,
					canApply: false,
					checkedAt: new Date().toISOString(),
					latest: { version: 'v0.0.2', notes: 'Made-up notes.', url: 'https://example.com/v0.0.2', publishedAt: new Date().toISOString() }
				}
			})
		);
		await page.goto('/settings/server#updates');
		const command = page.locator('code', { hasText: 'install.sh' });
		await command.scrollIntoViewIfNeeded();
		await expect(command).toHaveText(
			'curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server'
		);
		// All of it is seen, on a phone too.
		expect(await command.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
		await noSidewaysScroll(page);
		await page.screenshot({ path: `test-results/update-manual-${mode}-${test.info().project.name}.png` });
	});
}
