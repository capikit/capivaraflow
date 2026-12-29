import { test, expect, noSidewaysScroll, shot } from './fixtures';

// What the server answers is shown in the language of the person: signing in,
// and what a form is told.
for (const [locale, refused, nobody] of [
	['pt-BR', 'E-mail ou senha incorretos', 'Ninguém neste servidor tem este e-mail. Peça antes a um administrador para criar a conta'],
	['es', 'Correo o contraseña incorrectos', 'Nadie en este servidor tiene este correo. Pide antes a un administrador que cree la cuenta']
] as const) {
	test(`the server's answers are in the person's language (${locale})`, async ({ page, browser }) => {
		const visitor = await browser.newPage({ storageState: { cookies: [], origins: [] }, viewport: page.viewportSize() });
		await visitor.addInitScript((l) => localStorage.setItem('capivaraflow.locale', l), locale);
		await visitor.goto('/login');
		await visitor.locator('#email').fill('nobody@example.com');
		await visitor.locator('#password').fill('not-the-password');
		await visitor.locator('button[type=submit]').click();
		await expect(visitor.getByRole('alert')).toHaveText(refused);
		await shot(visitor, `said-login-${locale}`);
		await visitor.close();

		await page.addInitScript((l) => localStorage.setItem('capivaraflow.locale', l), locale);
		await page.goto('/settings/workspace');
		const members = page.locator('#members');
		await members.locator('input[type=email]').fill('nobody@example.com');
		await members.locator('form button[type=submit]').click();
		await expect(page.getByText(nobody)).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, `said-member-${locale}`);
	});
}
