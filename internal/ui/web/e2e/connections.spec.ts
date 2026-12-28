import { test, expect, noSidewaysScroll, theme, shot } from './fixtures';

// The kind of a connection is found by its name, by what its form asks and by
// the steps that use it, in the person's language.
for (const mode of ['light', 'dark'] as const) {
	test(`the kind of a connection is found by what people type (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.goto('/credentials');
		await page.getByRole('button', { name: 'New connection' }).first().click();
		const form = page.getByRole('dialog', { name: 'New connection' });
		const kind = form.getByRole('combobox', { name: 'Type' });
		const search = page.getByPlaceholder('Search');
		await kind.click();
		await search.fill('ssh');
		await expect(page.getByRole('option').first()).toHaveText('SSH');
		await shot(page, 'connection-search');
		await search.press('Enter');
		await expect(kind).toHaveText('SSH');
		await expect(form.getByLabel('Host', { exact: true })).toBeVisible();

		// "e-mail" is not in its name, but steps that send e-mail use it.
		await kind.click();
		await search.fill('email');
		await page.getByRole('option', { name: /SMTP/ }).click();
		await expect(kind).toContainText('SMTP');
		await noSidewaysScroll(page);
	});

	test(`the kinds of connection have names in Portuguese (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.addInitScript(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
		await page.goto('/credentials');
		await page.getByRole('button', { name: 'Nova conexão' }).first().click();
		const form = page.getByRole('dialog', { name: 'Nova conexão' });
		await expect(form.getByRole('button', { name: 'Fechar' })).toBeVisible();
		await form.getByRole('combobox', { name: 'Tipo' }).click();
		await expect(page.getByRole('option', { name: 'Banco de dados PostgreSQL' })).toBeAttached();
		await page.getByPlaceholder('Buscar').fill('senha usuario');
		await expect(page.getByRole('option', { name: 'Usuário e senha (Basic auth)' })).toBeVisible();
		await shot(page, 'connection-search-pt');
		await page.getByRole('option', { name: 'Usuário e senha (Basic auth)' }).click();
		await expect(form.getByLabel('Usuário', { exact: true })).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'connection-form-pt');
	});
}
