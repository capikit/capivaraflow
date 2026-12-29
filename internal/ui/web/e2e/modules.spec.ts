import { test, expect, createWorkflow, noSidewaysScroll, openSteps } from './fixtures';

const shots = process.env.SHOTS;
const shop = {
	module: 'shop', version: '1.2.0', name: 'Example shop', description: 'Orders and customers of a shop.', license: 'MIT',
	icon: 'shopping-cart', hosts: ['api.shop.example.com', 'files.shop.example.com'], nodes: ['shop.orders', 'shop.customers'],
	triggers: ['shop.sold'], credentials: ['shop.key'], adds: ['List orders', 'List customers', 'New sale'], installed: true, community: true, source: 'gitlab.com/group/shop@v1.2.0', digest: 'abc'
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
		await expect(panel.getByRole('listitem').filter({ hasText: shop.name }).getByText('Community', { exact: true })).toBeVisible();
		await panel.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot('modules');
	});
}

test('a community module is read in the language of the person', async ({ page, isMobile }) => {
	await page.addInitScript(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
	const gone = { ...shop, module: 'gone', name: 'Old shop', error: 'its folder was deleted, but it is still running until the server restarts: Old shop is used by 2 workflow(s) or connection(s); take it out of them first' };
	await page.route('**/api/v1/modules/options', (r) => r.fulfill({ json: { community: true } }));
	await page.route('**/api/v1/modules/preview', (r) => r.fulfill({ json: { ...shop, descriptions: { 'pt-BR': 'Pedidos e clientes de uma loja.' } } }));
	await page.route('**/api/v1/modules', async (r) => r.fulfill({ json: [...(await (await r.fetch()).json()), gone] }));

	await page.goto('/settings/server');
	const panel = page.locator('#modules');
	const old = panel.getByRole('listitem').filter({ hasText: gone.name });
	await old.scrollIntoViewIfNeeded();
	await expect(old).toContainText('A pasta dele foi apagada, mas ele continua funcionando até o servidor reiniciar: Old shop está em uso. Fluxos ou conexões que usam este módulo: 2.');
	await noSidewaysScroll(page);
	if (shots) await page.screenshot({ path: `${shots}/gone-pt-${isMobile ? 390 : 1280}.png` });
	await panel.getByRole('textbox', { name: 'Origem do módulo' }).fill(shop.source);
	await panel.getByRole('button', { name: 'Ver módulo' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByText('Pedidos e clientes de uma loja.')).toBeVisible();
	await expect(dialog.getByText(shop.description)).toHaveCount(0);
	if (shots) await page.screenshot({ path: `${shots}/install-pt-${isMobile ? 390 : 1280}.png` });
});

// Each run installs its own module: the server is shared by the tests.
const pick = { 'dark-1280': 'Asana', 'light-1280': 'Brevo', 'dark-390': 'Calendly', 'light-390': 'ClickUp' };

for (const theme of ['dark', 'light'] as const) {
	test(`an official module is installed from the step picker (${theme})`, async ({ page, isMobile }) => {
		await page.emulateMedia({ colorScheme: theme });
		await page.addInitScript((t) => localStorage.setItem('mode-watcher-mode', t), theme);
		const run = `${theme}-${isMobile ? 390 : 1280}` as keyof typeof pick;
		const name = pick[run];
		const shot = async (what: string) => {
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/${what}-${run}.png` });
		};
		const id = await createWorkflow(page, 'Install', [
			{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
		]);
		const dialog = await openSteps(page, id);
		const tool = dialog.getByRole('group', { name: 'More tools to install' }).getByRole('option', { name });
		await tool.scrollIntoViewIfNeeded();
		await shot('more');
		await tool.click();
		await expect(dialog.getByText('What it adds')).toBeVisible();
		await noSidewaysScroll(page);
		await shot('offer');
		await dialog.getByRole('combobox').press('Enter'); // the install is chosen
		await expect(page.getByText(`${name} installed`)).toBeVisible();
		await expect(dialog.getByText('What it adds')).toHaveCount(0);
		await expect(dialog.getByRole('option').first()).toHaveAttribute('data-selected', '');
		await shot('added');
		await dialog.getByRole('option').first().click();
		await expect(page.locator('[data-slot="command-list"]')).toHaveCount(0); // the step's settings open
		await page.waitForTimeout(1500); // the workflow saves itself

		// In the settings it shows as installed, and stays while a workflow uses it.
		await page.goto('/settings/server');
		const panel = page.locator('#modules');
		await panel.getByRole('textbox', { name: 'Search official modules' }).fill(name);
		await expect(panel.getByText('Installed', { exact: true })).toBeVisible();
		await panel.getByRole('button', { name: `Remove ${name}` }).click();
		await page.getByRole('button', { name: 'Remove', exact: true }).click();
		await expect(page.getByText(`${name} is used by 1 workflow(s)`)).toBeVisible();
		await panel.getByRole('textbox', { name: 'Search official modules' }).fill('');
		await panel.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot('official');
	});
}
