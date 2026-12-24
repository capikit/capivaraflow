import { test, expect, noSidewaysScroll } from './fixtures';

// The hosted services have a type of their own: a key is all they ask for.
test('a hosted provider asks only for its key', async ({ page }) => {
	await page.goto('/settings/workspace');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const type = page.getByRole('combobox', { name: 'Type' });
	for (const name of ['Groq', 'Gemini (Google AI Studio)', 'Cerebras', 'OpenRouter']) {
		await type.click();
		await page.getByRole('option', { name, exact: true }).click();
		await expect(type).toContainText(name);
		await expect(page.getByRole('textbox', { name: 'API key' })).toBeVisible();
		await expect(page.getByRole('textbox', { name: 'Name' })).toHaveAttribute('placeholder', name);
		await expect(page.getByText('Base URL')).toHaveCount(0);
	}
	await noSidewaysScroll(page);
});
