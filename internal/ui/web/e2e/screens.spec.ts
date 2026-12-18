import { test, expect, theme, noSidewaysScroll } from './fixtures';

// Every main screen opens without errors and fits the screen, in both themes.
const screens = [
	'/',
	'/data',
	'/apps',
	'/infra',
	'/rooms',
	'/executions',
	'/credentials',
	'/settings'
];

for (const mode of ['light', 'dark'] as const) {
	test(`main screens open and fit (${mode})`, async ({ page }) => {
		const errors: string[] = [];
		page.on('pageerror', (e) => errors.push(e.message));
		await theme(page, mode);
		for (const path of screens) {
			await page.goto(path);
			await expect(page.locator('main')).toBeVisible();
			await page.waitForLoadState('networkidle');
			await noSidewaysScroll(page);
		}
		expect(errors).toEqual([]);
	});
}

// v0.1.40: the light theme showed the logo on its dark badge.
test('the logo follows the theme', async ({ page }) => {
	const badge = page.getByRole('banner').locator('img[src*="logo."]');
	const cutout = page.getByRole('banner').locator('img[src*="logo-light"]');
	await theme(page, 'light');
	await page.goto('/');
	await expect(cutout).toBeVisible();
	await expect(badge).toBeHidden();
});

test('the logo keeps its badge on the dark theme', async ({ page }) => {
	const badge = page.getByRole('banner').locator('img[src*="logo."]');
	const cutout = page.getByRole('banner').locator('img[src*="logo-light"]');
	await theme(page, 'dark');
	await page.goto('/');
	await expect(badge).toBeVisible();
	await expect(cutout).toBeHidden();
});
