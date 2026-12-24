import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test, expect, createWorkflow } from './fixtures';

const shots = process.env.SHOTS;

// Someone writes a module in the server's folder while a workflow is open:
// its step can be added without reloading the page or clicking anything.
test('a module put in the folder shows up in the open editor', async ({ page, isMobile, baseURL }) => {
	const data = readFileSync(join(process.env.TMPDIR ?? tmpdir(), `capi-e2e-${new URL(baseURL!).port}.dir`), 'utf8').trim();
	const id = isMobile ? 'handmade-phone' : 'handmade-desk';
	const name = isMobile ? 'Pocket birds' : 'Desk birds';
	const dir = join(data, 'modules', id);
	const module = (step: string) =>
		`module: ${id}\nversion: 1.0.0\nname: ${name}\nhosts: [birds.example.com]\nnodes:\n  - {type: list, displayName: ${step}, description: Lists the birds seen today., request: {method: GET, url: 'https://birds.example.com/'}}\n`;
	const wf = await createWorkflow(page, 'Birds', [
		{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
	]);
	await page.goto(`/workflow/${wf}`);
	await page.waitForTimeout(500);
	await page.keyboard.press('Tab');
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('combobox').fill('birds');
	await expect(dialog.getByRole('option', { name })).toHaveCount(0);
	try {
		mkdirSync(dir, { recursive: true });
		writeFileSync(join(dir, 'module.yaml'), module('List birds'));
		await expect(dialog.getByText(name).first()).toBeVisible({ timeout: 15_000 });
		if (shots) await page.screenshot({ path: `${shots}/folder-${isMobile ? 390 : 1280}.png` });

		// A mistake in the file: the step stays, and the settings say why.
		writeFileSync(join(dir, 'module.yaml'), 'module: [');
		await page.goto('/settings/server');
		const panel = page.locator('#modules');
		await expect(panel.getByText('still running until the server restarts')).toBeVisible({ timeout: 15_000 });
		await panel.getByText('still running until the server restarts').scrollIntoViewIfNeeded();
		if (shots) await page.screenshot({ path: `${shots}/folder-error-${isMobile ? 390 : 1280}.png` });
	} finally {
		rmSync(dir, { recursive: true, force: true });
	}
	await expect(page.locator('#modules').getByText(name)).toHaveCount(0, { timeout: 15_000 });
});
