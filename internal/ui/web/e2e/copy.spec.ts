import { test, expect, createWorkflow, workspace } from './fixtures';
import type { BrowserContext, Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };

/** What was copied, read by a page that has the browser's clipboard. */
async function copied(context: BrowserContext, page: Page) {
	await context.grantPermissions(['clipboard-read']);
	const other = await context.newPage();
	await other.goto('/healthz');
	await other.bringToFront();
	const text = await other.evaluate(() => navigator.clipboard.readText());
	await other.close();
	await page.bringToFront();
	return text;
}

// A panel opened by its address on plain HTTP has no navigator.clipboard.
test('copying works on a panel without HTTPS', async ({ page, context, isMobile }) => {
	await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { get: () => undefined }));
	const path = `copy-${Date.now()}`;
	const id = await createWorkflow(page, 'Quotes without HTTPS', [
		{ id: 'f', type: 'trigger.form', name: 'Ask', params: { path, title: 'Ask', fields: [{ name: 'item', label: 'Item', type: 'text' }] }, position: { x: 0, y: 0 } }
	]);
	await page.goto(`/workflow/${id}`);
	// In a window, which keeps the focus to itself.
	if (isMobile) await page.getByRole('button', { name: 'Ask' }).last().click();
	else await page.getByText('Ask', { exact: true }).first().dblclick();
	const panel = page.getByRole('complementary', { name: 'Ask', exact: true });
	const address = panel.getByLabel('Address of the form');
	await expect(address).toHaveValue(new RegExp(`/form/${path}$`));
	await panel.getByRole('button', { name: 'Copy', exact: true }).first().click();
	await expect(page.getByText('Copied')).toBeVisible();
	expect(await copied(context, page)).toBe(await address.inputValue());

	// In a page to read, the button itself says so; every line is kept.
	const ws = await workspace(page);
	const lines = 'every day at 6:\n\tadd up what was sold';
	const made = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: { name: 'Requests', slug: `requests-${Date.now()}`, theme: { layout: 'docs' }, pages: [{ title: 'Requests', path: '', blocks: [{ type: 'text', x: 0, y: 0, w: 12, h: 1, props: { text: '```text\n' + lines + '\n```' } }] }] }
	});
	expect(made.ok(), await made.text()).toBeTruthy();
	await page.goto(`/apps/${(await made.json()).id}`);
	await page.getByRole('button', { name: 'Copy' }).click();
	await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible();
	expect(await copied(context, page)).toBe(lines);
});
