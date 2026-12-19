import { test, expect, noSidewaysScroll, theme } from './fixtures';

// The Infrastructure page: a resource is created with the form, edited as
// YAML in the same centered dialog (which shows what changes before
// saving), then opened on its own page and deleted from there.

for (const mode of ['light', 'dark'] as const) {
	test(`a config is created, edited, opened and deleted (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const name = `cfg-${mode}-${Date.now() % 100000}`;
		await page.goto('/infra?tab=config');
		await page.getByRole('button', { name: 'New config' }).click();

		// The form: name and one key, in the General tab.
		const dialog = page.getByRole('dialog');
		await dialog.getByLabel('Name', { exact: true }).fill(name);
		await dialog.getByRole('button', { name: 'Add' }).last().click();
		await dialog.getByLabel('Keys and values: Key 1').fill('LOG_LEVEL');
		await dialog.getByLabel('Keys and values: Value 1').fill('info');

		// The YAML tab shows what the form holds.
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		const editor = dialog.locator('.cm-content');
		await expect(editor).toContainText(`name: ${name}`);
		await expect(editor).toContainText('LOG_LEVEL: info');

		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog).toContainText(`${name} will be created.`);
		await noSidewaysScroll(page);
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(dialog).toBeHidden();

		const menu = page.getByRole('button', { name: `Actions for ${name}` }).locator('visible=true');
		await expect(menu).toBeVisible();

		// Edit as YAML: the review lists the field that changes, by its label.
		await menu.click();
		await page.getByRole('menuitem', { name: 'Edit' }).click();
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		await expect(editor).toContainText(`name: ${name}`);
		await editor.click();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.insertText(`kind: config\nname: ${name}\ndata:\n  LOG_LEVEL: debug\n`);
		// Back to the form: it took the file's value.
		await dialog.getByRole('tab', { name: 'General' }).click();
		await expect(dialog.getByLabel('Keys and values: Value 1')).toHaveValue('debug');
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog.getByRole('cell', { name: 'Keys and values › LOG_LEVEL' })).toBeVisible();
		await expect(dialog).toContainText('debug');
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toBeHidden();

		// Its own page: fields, YAML and the same menu.
		await page.getByRole('link', { name, exact: true }).locator('visible=true').click();
		await expect(page).toHaveURL(new RegExp(`/infra/config/${name}$`));
		await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
		await expect(page.getByRole('tabpanel', { name: 'Details' }).getByText('LOG_LEVEL: debug')).toBeVisible();
		await page.getByRole('tab', { name: 'YAML' }).click();
		await expect(page.locator('.cm-content')).toContainText('LOG_LEVEL: debug');
		await noSidewaysScroll(page);

		await page.getByRole('button', { name: `Actions for ${name}` }).click();
		await page.getByRole('menuitem', { name: 'Delete' }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
		await expect(page).toHaveURL(/\/infra\?tab=config$/);
		await expect(page.getByRole('button', { name: `Actions for ${name}` }).locator('visible=true')).toBeHidden();
	});
}

test('a resource that is not there says so', async ({ page }) => {
	await page.goto('/infra/config/no-such-config');
	await expect(page.getByText('There is no no-such-config here')).toBeVisible();
});

test('a domain is claimed for the workspace and given up', async ({ page }) => {
	const name = `d${Date.now() % 100000}.example.org`;
	await page.goto('/infra?tab=domain');
	await page.getByRole('button', { name: 'New domain' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Name', { exact: true }).fill(name);
	await dialog.getByRole('button', { name: 'Review changes' }).click();
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(dialog).toBeHidden();

	await page.getByRole('link', { name, exact: true }).locator('visible=true').click();
	await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
	await expect(page.getByText('0 routes').first()).toBeVisible();
	await noSidewaysScroll(page);

	await page.getByRole('button', { name: `Actions for ${name}` }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/infra\?tab=domain$/);
});
