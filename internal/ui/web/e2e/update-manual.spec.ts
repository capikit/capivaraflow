import { test, expect, theme, noSidewaysScroll } from './fixtures';

// A server started by hand cannot install a release by itself: it shows the
// command that does. The release is made up here.
for (const mode of ['light', 'dark'] as const) {
	test(`the updates panel gives the command to update by hand (${mode})`, async ({ page, isMobile }) => {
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
		await expect(page.locator('#updates')).toContainText('They wait for an administrator, or install by themselves');
		const command = page.locator('#updates [data-slot=code-block-content]');
		await command.scrollIntoViewIfNeeded();
		await expect(command).toHaveText('capi local update');
		await expect(page.locator('#updates')).toContainText('This server was started by hand');
		// All of it is seen, on a phone too.
		expect(await command.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
		await noSidewaysScroll(page);
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/settings-${isMobile ? 'phone' : 'desktop'}-${mode}-update.png`, animations: 'disabled' });
	});
}
