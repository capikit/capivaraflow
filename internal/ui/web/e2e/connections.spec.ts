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
		await expect(form.getByRole('textbox', { name: 'Host*' })).toBeVisible();

		// "e-mail" is not in its name, but steps that send e-mail use it.
		await kind.click();
		await search.fill('email');
		await page.getByRole('option', { name: /SMTP/ }).click();
		await expect(kind).toContainText('SMTP');
		await noSidewaysScroll(page);
	});

	test(`a connection is tried before and after it is saved (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const name = `Shop cache ${mode} ${Date.now()}`;
		const failed = (problem: string, message: string) => ({ status: 502, json: { error: { code: 'connection_failed', problem, message } } });
		let answer: object = failed('login', 'WRONGPASS invalid username-password pair or user is disabled.');
		await page.route(/\/credentials\/(.+\/)?test$/, (r) => r.fulfill(answer));
		await page.goto('/credentials');
		await page.getByRole('button', { name: 'New connection' }).first().click();
		const form = page.getByRole('dialog', { name: 'New connection' });
		// A key for any address has nothing to be tried on.
		await form.getByRole('combobox', { name: 'Type' }).click();
		await page.getByPlaceholder('Search').fill('bearer');
		await page.getByPlaceholder('Search').press('Enter');
		await expect(form.getByRole('combobox', { name: 'Type' })).toHaveText('Bearer token');
		await expect(form.getByRole('button', { name: 'Test', exact: true })).toHaveCount(0);
		await form.getByRole('combobox', { name: 'Type' }).click();
		await page.getByPlaceholder('Search').fill('redis');
		await page.getByPlaceholder('Search').press('Enter');
		await form.getByLabel('Name', { exact: true }).fill(name);
		await form.getByRole('textbox', { name: 'Host*' }).fill('cache.example.com');
		await form.getByRole('textbox', { name: 'Password' }).fill('test-only');
		await form.getByRole('button', { name: 'Test', exact: true }).click();
		await expect(form.getByRole('status')).toContainText('The service answered, but refused the user name or the password.');
		await expect(form.getByRole('status')).toContainText('WRONGPASS');
		await noSidewaysScroll(page);
		await shot(page, 'connection-test-form');

		// Another password, and the old answer is gone.
		await form.getByRole('textbox', { name: 'Password' }).fill('test-only-2');
		await expect(form.getByText('WRONGPASS')).toHaveCount(0);
		answer = { json: { ok: true } };
		await form.getByRole('button', { name: 'Test', exact: true }).click();
		await expect(form.getByRole('status')).toContainText('It works: the service let capivaraflow in.');
		await form.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(form).toBeHidden();

		const row = page.getByRole('listitem').filter({ hasText: name });
		const test = row.getByRole('button', { name: `Test ${name}` });
		if (isMobile) expect((await test.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await test.click();
		await expect(row.getByRole('status')).toContainText('It works');
		answer = failed('address', 'dial tcp: lookup cache.example.com: no such host');
		await test.click();
		await expect(row.getByRole('status')).toContainText('Nobody answered there. Check the address and the port.');
		await noSidewaysScroll(page);
		await shot(page, 'connection-test-list');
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
		// Others ask for a user and a password too: the one named so comes first.
		await expect(page.getByRole('option').first()).toHaveText('Usuário e senha (Basic auth)');
		expect(await page.getByRole('option').count()).toBeGreaterThan(3);
		await shot(page, 'connection-search-pt');
		await page.getByRole('option', { name: 'Usuário e senha (Basic auth)' }).click();
		await expect(form.getByRole('textbox', { name: 'Usuário*' })).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'connection-form-pt');
	});
}
