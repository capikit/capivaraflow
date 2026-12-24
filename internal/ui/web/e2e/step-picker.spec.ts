import { test, expect, createWorkflow, noSidewaysScroll } from './fixtures';

const shots = process.env.SHOTS;

for (const theme of ['dark', 'light'] as const) {
	test(`steps are found by tool (${theme})`, async ({ page, isMobile }) => {
		await page.emulateMedia({ colorScheme: theme });
		await page.addInitScript((t) => localStorage.setItem('mode-watcher-mode', t), theme);
		const shot = async (name: string) => {
			if (shots)
				await page.screenshot({ path: `${shots}/${name}-${theme}-${isMobile ? 390 : 1280}.png` });
		};
		const id = await createWorkflow(page, 'Picker', [
			{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		await page.waitForTimeout(500);
		await page.keyboard.press('Tab');
		const dialog = page.getByRole('dialog');
		await expect(dialog.getByText('Conditions and loops')).toBeVisible();
		await noSidewaysScroll(page);
		await page.waitForTimeout(300);
		await shot('all');

		// One tool holds everything it can do, built in or from a module.
		await dialog.getByRole('option', { name: 'Slack' }).click();
		await expect(dialog.getByRole('heading', { name: 'Slack' })).toBeVisible();
		await expect(dialog.getByText('Posts a message through an incoming webhook.')).toBeVisible();
		expect(await dialog.getByRole('option').count()).toBeGreaterThan(4);
		await expect(dialog.locator('svg[data-brand="Slack"]').first()).toBeVisible();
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
	});
}
