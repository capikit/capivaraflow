import { test, expect, createWorkflow, installModule, noSidewaysScroll } from './fixtures';

const shots = process.env.SHOTS;

for (const theme of ['dark', 'light'] as const) {
	test(`steps are found by tool (${theme})`, async ({ page, isMobile }) => {
		await page.emulateMedia({ colorScheme: theme });
		await page.addInitScript((t) => localStorage.setItem('mode-watcher-mode', t), theme);
		const shot = async (name: string) => {
			if (shots)
				await page.screenshot({ path: `${shots}/${name}-${theme}-${isMobile ? 390 : 1280}.png` });
		};
		await installModule(page, 'slack-app');
		await installModule(page, 'notion');
		const id = await createWorkflow(page, 'Picker', [
			{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		await page.waitForTimeout(500);
		await page.keyboard.press('Tab');
		const dialog = page.getByRole('dialog');
		await expect(dialog.getByText('Conditions and loops')).toBeVisible();
		await expect(dialog.getByRole('option', { name: 'Start the workflow' })).toHaveAttribute('data-selected', '');
		await noSidewaysScroll(page);
		await page.waitForTimeout(300);
		await shot('all');

		// One tool holds everything it can do, built in or from a module.
		await dialog.getByRole('option', { name: 'Slack' }).click();
		await expect(dialog.getByRole('heading', { name: 'Slack' })).toBeVisible();
		await expect(dialog.getByText('Posts a message in the channel of a webhook address, without a bot.')).toBeVisible();
		expect(await dialog.getByRole('option').count()).toBeGreaterThan(4);
		// The logo is the module's own, drawn as a picture and really loaded.
		const logo = dialog.locator('img[data-logo]').first();
		await expect(logo).toBeVisible();
		expect(await logo.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
		await noSidewaysScroll(page);
		await page.waitForTimeout(300);
		await shot('slack');

		// Backspace on the empty search goes back to every tool.
		await dialog.getByRole('combobox').press('Backspace');
		await expect(dialog.getByText('Conditions and loops')).toBeVisible();

		// Typing finds tools and steps; Enter opens the tool, then adds a step.
		await dialog.getByRole('combobox').fill('postgres');
		await expect(dialog.getByRole('option', { name: 'PostgreSQL' }).first()).toBeVisible();
		await page.waitForTimeout(300);
		await shot('search');
		await dialog.getByRole('combobox').press('Enter');
		await expect(dialog.getByRole('heading', { name: 'PostgreSQL' })).toBeVisible();
		await page.waitForTimeout(150);
		await dialog.getByRole('combobox').press('Enter');
		await expect(page.getByText('PostgreSQL: run SQL').first()).toBeVisible();

		// A module speaks the person's language with the texts it brings.
		await page.evaluate(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
		await page.keyboard.press('Escape');
		await page.goto(`/workflow/${id}`);
		await page.waitForTimeout(500);
		await page.keyboard.press('Tab');
		await dialog.getByRole('combobox').fill('notion');
		await dialog.getByRole('combobox').press('Enter');
		await expect(dialog.getByRole('heading', { name: 'Notion' })).toBeVisible();
		await page.waitForTimeout(300);
		await shot('notion');
	});
}
