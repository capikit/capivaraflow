import { test, expect, noSidewaysScroll, theme } from './fixtures';

const shots = process.env.SHOTS;

// The server is shared by the tests, so the versions are played here; the
// server's side (what is signed, updated and put back) has its own tests.
for (const mode of ['dark', 'light'] as const) {
	test(`official modules are updated and put back (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const shot = async (name: string) => {
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/${name}-${mode}-${isMobile ? 390 : 1280}.png` });
		};
		let notion: Record<string, unknown> = { installed: true, version: '1.0.0', update: '1.1.0' };
		let problem = 'the list of official modules could not be downloaded: no such host';
		const calls: string[] = [];
		await page.route('**/api/v1/modules/options', (r) => r.fulfill({ json: { community: false, problem } }));
		await page.route('**/api/v1/modules', async (r) => {
			const list = await (await r.fetch()).json();
			await r.fulfill({
				json: list.map((m: { module: string }) =>
					m.module === 'notion' ? { ...m, ...notion } : m.module === 'zendesk' ? { ...m, needs: '9.0.0' } : m
				)
			});
		});
		await page.route('**/api/v1/modules/refresh', (r) => {
			calls.push('refresh');
			problem = '';
			return r.fulfill({ json: [] });
		});
		await page.route('**/api/v1/modules/notion', (r) => {
			calls.push(r.request().method());
			notion = { installed: true, version: '1.1.0', previous: '1.0.0' };
			return r.fulfill({ json: { name: 'Notion', ...notion } });
		});
		await page.route('**/api/v1/modules/notion/rollback', (r) => {
			calls.push('rollback');
			notion = { installed: true, version: '1.0.0', previous: '1.1.0', update: '1.1.0' };
			return r.fulfill({ json: { name: 'Notion', ...notion } });
		});

		await page.goto('/settings/server');
		const panel = page.locator('#modules');
		await panel.scrollIntoViewIfNeeded();
		await expect(panel.getByText('The list of official modules could not be updated')).toBeVisible();
		await shot('problem');
		await panel.getByRole('button', { name: 'Look for updates' }).click();
		await expect(panel.getByText('The list of official modules could not be updated')).toHaveCount(0);

		const search = panel.getByRole('textbox', { name: 'Search official modules' });
		await search.fill('zendesk');
		await expect(panel.getByText('Needs capivaraflow 9.0.0 or later')).toBeVisible();
		await expect(panel.getByRole('button', { name: 'Install Zendesk' })).toHaveCount(0);
		await search.fill('n');
		const update = panel.getByRole('button', { name: 'Update Notion to 1.1.0' });
		await update.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot('update');
		await update.click();
		const back = panel.getByRole('button', { name: 'Go back to Notion 1.0.0' });
		await expect(back).toBeVisible();
		await expect(update).toHaveCount(0);
		await shot('updated');
		await back.click();
		await shot('back');
		await page.getByRole('button', { name: 'Go back to 1.0.0', exact: true }).click();
		await expect(update).toBeVisible();
		await noSidewaysScroll(page);
		expect(calls).toEqual(['refresh', 'PUT', 'rollback']);
	});
}
