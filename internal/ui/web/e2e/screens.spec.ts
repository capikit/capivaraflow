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

// v0.1.40: the light theme showed the logo on its dark badge. Since the mark
// is the mascot (a sticker with its own outline), one picture serves both
// themes, and the sign-in panel shows the same capybara.
for (const mode of ['light', 'dark'] as const) {
	test(`one logo, shown on the ${mode} theme`, async ({ page }) => {
		const logo = page.getByRole('banner').locator('img[src*="logo"]');
		await theme(page, mode);
		await page.goto('/');
		await expect(logo).toHaveCount(1);
		await expect(logo).toBeVisible();
		// The picture has a transparent corner: no badge behind the capybara.
		const corner = await logo.evaluate(async (img: HTMLImageElement) => {
			await img.decode();
			const c = document.createElement('canvas');
			c.width = img.naturalWidth;
			c.height = img.naturalHeight;
			const g = c.getContext('2d')!;
			g.drawImage(img, 0, 0);
			return g.getImageData(1, 1, 1, 1).data[3];
		});
		expect(corner).toBe(0);
	});
}
