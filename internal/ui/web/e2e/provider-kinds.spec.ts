import { test, expect, noSidewaysScroll, workspace } from './fixtures';

// The hosted services have a type of their own: a key is all they ask for.
test('a hosted provider asks only for its key', async ({ page }) => {
	await page.goto('/settings/workspace');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const form = page.locator('#providers').getByRole('form');
	const type = form.getByRole('combobox', { name: 'Type' });
	for (const name of ['Groq', 'Gemini (Google AI Studio)', 'Cerebras', 'OpenRouter']) {
		await type.click();
		await page.getByRole('option', { name, exact: true }).click();
		await expect(type).toContainText(name);
		await expect(form.getByRole('textbox', { name: 'API key' })).toBeVisible();
		await expect(form.getByRole('textbox', { name: 'Name' })).toHaveAttribute('placeholder', name);
		await expect(form.getByText('Base URL')).toHaveCount(0);
	}
	await noSidewaysScroll(page);
});

// Each hosted service shows its own logo in the list of providers and in the
// assistant's model menu.
test('hosted providers show their logos', async ({ page }) => {
	const ws = await workspace(page);
	const headers = { 'X-Requested-With': 'capivaraflow' };
	const made: string[] = [];
	const kinds = { groq: 'Groq', gemini: 'Gemini', cerebras: 'Cerebras', openrouter: 'OpenRouter' };
	try {
		for (const [kind, name] of Object.entries(kinds)) {
			const r = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
				headers,
				data: { kind, name: `Logo ${name}`, apiKey: 'example', defaultModel: 'example-model' }
			});
			expect(r.ok(), await r.text()).toBeTruthy();
			made.push((await r.json()).id);
		}
		await page.goto('/settings/workspace');
		for (const name of Object.values(kinds)) {
			await expect(page.getByRole('img', { name, exact: true }).first()).toBeVisible();
		}
		await noSidewaysScroll(page);
	} finally {
		for (const id of made) await page.request.delete(`/api/v1/workspaces/${ws}/providers/${id}`, { headers });
	}
});
