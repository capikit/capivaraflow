import { test, expect, theme } from './fixtures';

// These start signed out.
test.use({ storageState: { cookies: [], origins: [] } });
import { email, password } from '../playwright.config';

for (const mode of ['light', 'dark'] as const) {
	test(`signs in from the login page (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.goto('/login');
		await page.getByLabel('E-mail').fill(email);
		await page.getByLabel('Password').fill(password);
		await page.getByRole('button', { name: 'Sign in' }).click();
		await expect(page).not.toHaveURL(/\/login/);
		await expect(page.getByRole('link', { name: 'capivaraflow' }).first()).toBeVisible();
	});
}

test('a wrong password is refused', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'once is enough');
	await page.goto('/login');
	await page.getByLabel('E-mail').fill(email);
	await page.getByLabel('Password').fill('not-the-password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page).toHaveURL(/\/login/);
});
