import { test, expect, theme } from './fixtures';

// A phone that slept misses the "finished" event: when the page is back in
// view, the panel asks the server, stops showing "Working…" and shows why
// the turn ended. The conversation is played here: a real one needs a model.
for (const mode of ['light', 'dark'] as const) {
	test(`the assistant catches up after missed events (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const at = new Date().toISOString();
		let ended = false;
		await page.route('**/assistant/conversation', (r) =>
			r.fulfill({
				json: {
					busy: !ended,
					lastError: ended ? 'nvidia: the answer stopped coming for 1m30s' : '',
					messages: [{ id: 'm1', role: 'user', createdAt: at, parts: [{ type: 'text', text: 'Dollar rate every hour' }] }],
					pending: []
				}
			})
		);
		await page.goto('/data');
		await page.getByRole('button', { name: /assistant/i }).first().click();
		const panel = page.getByRole('dialog');
		await expect(panel.getByRole('separator').filter({ hasText: 'Today' })).toBeVisible();
		await expect(panel.getByText('Working…')).toBeVisible();
		ended = true;
		await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
		await expect(panel.getByText('Working…')).toHaveCount(0);
		await expect(panel.getByText('the answer stopped coming')).toBeVisible();
	});
}
