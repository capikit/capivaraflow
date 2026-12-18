import { test, expect, workspace, createWorkflow, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };

/** On a phone the assistant is a tab of its own: open it. */
async function openAssistant(page: Page) {
	const tab = page.getByRole('button', { name: 'Assistant', exact: true });
	if ((page.viewportSize()?.width ?? 1280) < 768) await tab.click();
}

// With no AI provider the assistant says what one is and where to get one,
// keeps its box shut, and its button opens the form to add one.
test('without a provider the assistant explains and sends to the form', async ({ page }) => {
	const id = await createWorkflow(page, `No provider ${Date.now()}`);
	await page.goto(`/workflow/${id}`);
	await openAssistant(page);
	const box = page.getByRole('textbox', { name: 'Ask for a change, a test or an explanation…' });
	await expect(box).toBeDisabled();
	await expect(page.getByText('Connect an AI to talk to the assistant')).toBeVisible();
	await expect(page.getByText('build.nvidia.com', { exact: false })).toBeVisible();

	// The panel and the empty canvas both offer it, with the same address.
	const links = page.getByRole('link', { name: 'Connect an AI provider' });
	for (const l of await links.all()) await expect(l).toHaveAttribute('href', '/settings/workspace#providers');
	await links.first().click();
	await expect(page).toHaveURL(/\/settings\/workspace#providers$/);
	await expect(page.getByRole('tab', { name: 'Workspace' })).toHaveAttribute('aria-selected', 'true');
	// The form to add one is open already.
	await expect(page.locator('#prov-kind')).toBeVisible();
});

async function addProvider(page: Page): Promise<() => Promise<void>> {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
		headers: H,
		// Nothing answers there: every turn fails at once.
		data: { kind: 'ollama', name: 'Nowhere', baseUrl: 'http://127.0.0.1:9', defaultModel: 'none' }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const pid = (await r.json()).id;
	return async () => {
		await page.request.delete(`/api/v1/workspaces/${ws}/providers/${pid}`, { headers: H });
	};
}

// v0.1.45: a browser remembered the provider of an older install, the turn
// failed at once, and the panel stayed "working" with a Stop that did
// nothing. Now the remembered provider is forgotten, a failed turn ends the
// work, and the box is free again.
test('a remembered provider that is gone, and a turn that fails at once', async ({ page }) => {
	const remove = await addProvider(page);
	try {
		await page.addInitScript(() => {
			localStorage.setItem('capivaraflow.provider', 'provider-from-another-server');
			localStorage.setItem('capivaraflow.model', 'gone/model');
		});
		const id = await createWorkflow(page, `Fails fast ${Date.now()}`);
		await page.goto(`/workflow/${id}`);
		await openAssistant(page);
		const box = page.getByRole('textbox', { name: 'Ask for a change, a test or an explanation…' });
		const composer = box.locator('xpath=..');
		await box.fill('hello');
		await composer.getByRole('button', { name: 'Send' }).click();

		// The turn ended (the provider cannot be reached), not stuck working.
		await expect(composer.getByRole('button', { name: 'Send' })).toBeVisible({ timeout: 15_000 });
		await expect(composer.getByRole('button', { name: 'Stop' })).toHaveCount(0);
		await expect(page.getByText(/AI provider .* not found/)).toHaveCount(0);
		expect(await page.evaluate(() => localStorage.getItem('capivaraflow.provider'))).toBeNull();
	} finally {
		await remove();
	}
});
