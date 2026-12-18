import { test, expect } from './fixtures';

// Settings and the theme live in the account menu, once each: the top bar has
// no theme button of its own and the sections do not list Settings.
test('the account menu holds Settings and the theme', async ({ page }) => {
	await page.goto('/');
	const banner = page.getByRole('banner').first();
	await expect(banner.getByRole('button', { name: /light mode|dark mode/i })).toHaveCount(0);
	await expect(page.getByRole('link', { name: 'Settings', exact: true })).toHaveCount(0);

	await page.getByRole('button', { name: 'Account and settings' }).click();
	await page.getByRole('menuitem', { name: 'Workspace' }).click();
	await expect(page).toHaveURL(/\/settings\?tab=workspace/);

	await page.getByRole('button', { name: 'Account and settings' }).click();
	const html = page.locator('html');
	const dark = (await html.getAttribute('class'))?.includes('dark');
	await page.getByRole('menuitem', { name: dark ? 'Light mode' : 'Dark mode' }).click();
	await expect(html).toHaveClass(dark ? /^(?!.*\bdark\b)/ : /\bdark\b/);
	// The menu stays open, so the change can be undone at once.
	await expect(page.getByRole('menuitem', { name: dark ? 'Dark mode' : 'Light mode' })).toBeVisible();
});
