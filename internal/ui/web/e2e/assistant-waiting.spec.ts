import { test, expect, theme, noSidewaysScroll } from './fixtures';

// When the assistant stops to ask something, the round button and the panel
// say it waits for an answer instead of showing it at work. The conversation
// is played here: a real one needs a model.
for (const mode of ['light', 'dark'] as const) {
	test(`the assistant says it waits for an answer (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.route('**/assistant/conversation', (r) =>
			r.fulfill({
				json: {
					busy: true,
					messages: [{ id: 'm1', role: 'user', parts: [{ type: 'text', text: 'Dollar rate every hour' }] }],
					pending: [
						{
							id: 'q1',
							kind: 'question',
							questions: [{ id: 'source', question: 'Which source should I use?', options: ['Central bank', 'Another one'] }]
						}
					]
				}
			})
		);
		await page.goto('/data');
		const fab = page.getByRole('button', { name: 'The assistant is waiting for your answer' });
		await expect(fab).toBeVisible();
		await expect(page.getByTestId('dock-waiting')).toBeVisible();
		await fab.click();
		const panel = page.getByRole('dialog');
		await expect(panel.getByRole('status').filter({ hasText: 'Waiting for your answer to go on' })).toBeVisible();
		await expect(panel.getByText('Working…')).toHaveCount(0);
		await expect(panel.getByRole('button', { name: 'Central bank' })).toBeVisible();
		await noSidewaysScroll(page);
	});
}
