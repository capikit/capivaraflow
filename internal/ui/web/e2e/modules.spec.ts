import { test, expect, noSidewaysScroll } from './fixtures';

const shots = process.env.SHOTS;
const shop = {
	module: 'shop', version: '1.2.0', name: 'Example shop', description: 'Orders and customers of a shop.', license: 'MIT',
	icon: 'shopping-cart', hosts: ['api.shop.example.com', 'files.shop.example.com'], nodes: ['shop.orders', 'shop.customers'],
	triggers: ['shop.sold'], credentials: ['shop.key'], community: true, source: 'gitlab.com/group/shop@v1.2.0', digest: 'abc'
};

for (const theme of ['dark', 'light'] as const) {
	test(`community modules warn before they are installed (${theme})`, async ({ page, isMobile }) => {
		await page.emulateMedia({ colorScheme: theme });
		await page.addInitScript((t) => localStorage.setItem('mode-watcher-mode', t), theme);
		const shot = async (name: string) => {
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/${name}-${theme}-${isMobile ? 390 : 1280}.png` });
		};
		// The switch is the server's, shared by the tests that run beside this
		// one: here it is played, and the server's side has its own tests.
		let allowed = false;
		let installed = false;
		await page.route('**/api/v1/modules/options', async (r) => {
			if (r.request().method() === 'PUT') allowed = r.request().postDataJSON().community;
			await r.fulfill({ json: { community: allowed } });
		});
		await page.route('**/api/v1/modules/preview', (r) => r.fulfill({ json: shop }));
		await page.route('**/api/v1/modules', async (r) => {
			if (r.request().method() === 'POST') {
				expect(r.request().postDataJSON()).toEqual({ source: shop.source, digest: shop.digest });
				installed = true;
				return r.fulfill({ json: shop });
			}
			const list = await (await r.fetch()).json();
			return r.fulfill({ json: installed ? [...list, shop] : list });
		});

		await page.goto('/settings/server');
		const panel = page.locator('#modules');
		await panel.scrollIntoViewIfNeeded();
		await expect(panel.getByText('Notion', { exact: true })).toBeAttached();
		await expect(panel.getByRole('textbox', { name: 'Module source' })).toHaveCount(0); // off by default
		await panel.getByRole('switch').click();
		await expect(page.getByText('Allow community modules?')).toBeVisible();
		await page.getByRole('button', { name: 'Allow', exact: true }).click();
		await panel.getByRole('textbox', { name: 'Module source' }).fill(shop.source);
		await panel.getByRole('button', { name: 'See module' }).click();

		const dialog = page.getByRole('dialog');
		await expect(dialog.getByText('This module is not official')).toBeVisible();
		await expect(dialog.getByText('api.shop.example.com')).toBeVisible();
		await noSidewaysScroll(page);
		await shot('install');
		const install = dialog.getByRole('button', { name: 'Install', exact: true });
		await expect(install).toBeDisabled(); // until the person takes it on
		await dialog.getByRole('checkbox').click();
		await install.click();
		await expect(panel.getByText('Community', { exact: true })).toBeVisible();
		await panel.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot('modules');
	});
}
