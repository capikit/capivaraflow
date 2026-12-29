import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { test, expect, noSidewaysScroll, theme, shot, workspace } from './fixtures';

/** A model service on this machine: its key is "right-key", its list is under /v1. */
async function modelService() {
	const server: Server = createServer((req, res) => {
		res.setHeader('Content-Type', 'application/json');
		if (!req.url?.startsWith('/v1/')) {
			res.statusCode = 404;
			res.end('{"error":{"message":"No such page"}}');
		} else if (req.headers.authorization !== 'Bearer right-key') {
			res.statusCode = 401;
			res.end('{"error":{"message":"Invalid API Key"}}');
		} else res.end('{"data":[{"id":"small-model"},{"id":"large-model"}]}');
	});
	await new Promise<void>((done) => server.listen(0, '127.0.0.2', done));
	return { url: `http://127.0.0.2:${(server.address() as AddressInfo).port}`, close: () => new Promise((done) => server.close(done)) };
}

// Saving a provider tests it. What it answers is said beside the form, which
// stays open to be corrected; the key it has does not have to be typed again.
for (const mode of ['light', 'dark'] as const) {
	test(`a provider is tested when it is saved, and edited (${mode})`, async ({ page, isMobile }) => {
		const service = await modelService();
		const name = `Harbor models ${Date.now()}`;
		const ws = await workspace(page);
		try {
			await theme(page, mode);
			await page.goto('/settings/workspace');
			const providers = page.locator('#providers');
			await providers.getByRole('button', { name: 'Add provider' }).click();
			const form = providers.getByRole('form');
			await form.getByRole('combobox', { name: 'Type' }).click();
			await page.getByRole('option', { name: 'OpenAI-compatible' }).click();
			await form.getByLabel('Name').fill(name);
			await form.getByLabel('API key').fill('wrong-key');
			await form.getByLabel('Base URL').fill(`${service.url}/v1`);
			await form.getByRole('button', { name: 'Save' }).click();

			const alert = form.getByRole('alert');
			await expect(alert).toContainText('Saved, but the provider refused the key');
			await expect(alert).toContainText('Invalid API Key');
			await expect(alert).toBeInViewport();
			// It is in the list, and the form now changes that one.
			const row = providers.getByRole('listitem').filter({ hasText: name });
			await expect(row).toBeVisible();
			await expect(form.getByRole('heading', { name: `Edit ${name}` })).toBeVisible();
			await expect(form.getByRole('combobox', { name: 'Type' })).toBeDisabled();
			await expect(form.getByLabel('API key')).toHaveValue('');
			await expect(form.getByText('Leave it empty to keep the key it already has.')).toBeVisible();
			await noSidewaysScroll(page);
			await shot(page, 'provider-refused');

			await form.getByLabel('API key').fill('right-key');
			await form.getByRole('button', { name: 'Save' }).click();
			await expect(page.getByText('Saved. The provider answered. Models it offers: 2')).toBeVisible();
			await expect(form).toBeHidden();
			await expect(providers.getByRole('listitem').filter({ hasText: name })).toHaveCount(1);

			// Another model, with the key left alone.
			const edit = row.getByRole('button', { name: `Edit ${name}` });
			if (isMobile) expect((await edit.boundingBox())!.height).toBeGreaterThanOrEqual(40);
			await edit.click();
			await expect(form.getByLabel('Name')).toBeFocused();
			await form.getByLabel('Default model').fill('small-model');
			await shot(page, 'provider-edit');
			await form.getByRole('button', { name: 'Save' }).click();
			await expect(form).toBeHidden();
			await expect(row).toContainText('small-model');

			// An address without a list of models: saved, and said so.
			await edit.click();
			await form.getByLabel('Base URL').fill(service.url);
			await form.getByRole('button', { name: 'Save' }).click();
			await expect(alert).toContainText('Saved, but not tested: this address has no list of models');
			await expect(alert).toContainText('No such page');
			await expect(alert).toBeInViewport({ ratio: 1 });
			await shot(page, 'provider-nolist');
			await form.getByRole('button', { name: 'Close' }).click();
			await expect(form).toBeHidden();

			await row.getByRole('button', { name: `Delete ${name}` }).click();
			await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
			await expect(row).toHaveCount(0);
		} finally {
			await service.close();
			const headers = { 'X-Requested-With': 'capivaraflow' };
			const left = await (await page.request.get(`/api/v1/workspaces/${ws}/providers`)).json();
			for (const p of left.filter((p: { name: string }) => p.name === name)) await page.request.delete(`/api/v1/workspaces/${ws}/providers/${p.id}`, { headers });
		}
	});
}
