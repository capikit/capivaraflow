import { test, expect, theme, noSidewaysScroll } from './fixtures';

// While the server restarts it lets running work finish first: the updates
// panel says what it waits for and until when, and can restart at once. The
// server's answers are played here: a real one would stop.
for (const mode of ['light', 'dark'] as const) {
	test(`the updates panel shows a restart's wait and restarts now (${mode})`, async ({ page }) => {
		await theme(page, mode);
		let cut = false;
		await page.route('**/api/v1/health', (r) =>
			r.fulfill({
				json: { status: 'draining', version: 'v0.0.0', running: 0, answering: 1, until: new Date(Date.now() + 8 * 60_000).toISOString() }
			})
		);
		await page.route('**/api/v1/restart/now', (r) => {
			cut = true;
			return r.fulfill({ status: 202, json: { executionsCut: 0, answersCut: 1 } });
		});
		await page.goto('/settings/server#updates');
		const status = page.getByRole('status').filter({ hasText: 'capivaraflow is restarting' });
		await expect(status).toContainText('First it lets 1 assistant answer finish.');
		await expect(status).toContainText('It restarts by');
		await noSidewaysScroll(page);

		await status.getByRole('button', { name: 'Restart now' }).click();
		await expect(page.getByRole('alertdialog')).toContainText('This cuts 1 assistant answer halfway.');
		await page.getByRole('alertdialog').getByRole('button', { name: 'Restart now' }).click();
		await expect(page.getByText('Restarting now… the page reloads')).toBeVisible();
		expect(cut).toBe(true);
		await expect(status.getByRole('button', { name: 'Restart now' })).toHaveCount(0);
	});
}
