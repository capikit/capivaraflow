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
	await expect(page).toHaveURL(/\/settings\/workspace$/);
	await expect(page.getByRole('tab', { name: 'Workspace' })).toHaveAttribute('aria-selected', 'true');

	await page.getByRole('button', { name: 'Account and settings' }).click();
	const html = page.locator('html');
	const dark = (await html.getAttribute('class'))?.includes('dark');
	await page.getByRole('menuitem', { name: dark ? 'Light mode' : 'Dark mode' }).click();
	await expect(html).toHaveClass(dark ? /^(?!.*\bdark\b)/ : /\bdark\b/);
	// The menu stays open, so the change can be undone at once.
	await expect(page.getByRole('menuitem', { name: dark ? 'Dark mode' : 'Light mode' })).toBeVisible();
});

// The tab is the path; an old ?tab= address still opens it and is replaced.
test('settings tabs have their own address', async ({ page }) => {
	await page.goto('/settings?tab=workspace');
	await expect(page).toHaveURL(/\/settings\/workspace$/);
	await page.getByRole('tab', { name: 'My account' }).click();
	await expect(page).toHaveURL(/\/settings$/);
	await page.goto('/settings/users');
	await expect(page).toHaveURL(/\/settings\/server#users$/);
	await expect(page.getByRole('tab', { name: 'Server' })).toHaveAttribute('aria-selected', 'true');
	await expect(page.getByRole('heading', { name: 'Users', exact: true })).toBeInViewport();
});

// Each tab says who it concerns, the same split as the command line.
test('each settings tab says who it concerns', async ({ page }) => {
	for (const width of [1280, 390])
		for (const theme of ['dark', 'light'] as const) {
			await page.setViewportSize({ width, height: 844 });
			await page.emulateMedia({ colorScheme: theme });
			await page.goto('/settings');
			await page.evaluate((v) => localStorage.setItem('mode-watcher-mode', v), theme);
			for (const [path, says] of [
				['', 'Only for you'],
				['/workspace', 'Only for the workspace'],
				['/server', 'For the whole server']
			]) {
				await page.goto('/settings' + path);
				await expect(page.getByText(says)).toBeVisible();
				expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
				if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/settings${path.replace('/', '-')}-${theme}-${width}.png` });
			}
			await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Modules' }).click();
			await expect(page.getByRole('heading', { name: 'Modules', exact: true })).toBeInViewport();
			await page.goto('/settings/workspace');
			await page.getByRole('link', { name: 'Open connections' }).click();
			await expect(page).toHaveURL(/\/credentials/);
		}
});
