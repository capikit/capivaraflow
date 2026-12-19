import { test, expect, noSidewaysScroll, theme } from './fixtures';

// The Infrastructure page: a resource is created and edited as YAML in a
// centered dialog that shows what changes before saving, then deleted.

for (const mode of ['light', 'dark'] as const) {
	test(`a config is created, edited and deleted from its tab (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const name = `cfg-${mode}-${Date.now() % 100000}`;
		await page.goto('/infra?tab=config');
		await page.getByRole('button', { name: 'New config' }).click();

		const dialog = page.getByRole('dialog');
		const editor = dialog.locator('.cm-content');
		await editor.click();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.insertText(`kind: config\nname: ${name}\ndata:\n  LOG_LEVEL: info\n`);
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog).toContainText(`${name} will be created.`);
		await noSidewaysScroll(page);
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(dialog).toBeHidden();

		const menu = page.getByRole('button', { name: `Actions for ${name}` }).locator('visible=true');
		await expect(menu).toBeVisible();

		// Edit: the review lists the field that changes, before and after.
		await menu.click();
		await page.getByRole('menuitem', { name: 'Edit' }).click();
		await expect(editor).toContainText(`name: ${name}`);
		await editor.click();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.insertText(`kind: config\nname: ${name}\ndata:\n  LOG_LEVEL: debug\n`);
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog.getByRole('cell', { name: 'data' })).toBeVisible();
		await expect(dialog).toContainText('debug');
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toBeHidden();

		await menu.click();
		await page.getByRole('menuitem', { name: 'Delete' }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
		await expect(menu).toBeHidden();
	});
}
