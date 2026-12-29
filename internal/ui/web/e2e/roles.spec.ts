import { test, expect, member, installModule, noSidewaysScroll, theme, shot } from './fixtures';

// What the server allows each role is what the screen offers it, and what is
// left out says who can do it.

for (const mode of ['light', 'dark'] as const) {
	test(`an admin reads who adds AI providers (${mode})`, async ({ page, isMobile }) => {
		const ana = await member(page, 'Ana Lima', 'admin');
		try {
			await theme(ana, mode);
			await ana.goto('/settings/workspace#providers');
			const providers = ana.locator('#providers');
			await expect(providers.getByText('Only the owner of this workspace adds, changes or removes AI providers.')).toBeVisible();
			await expect(providers.getByRole('button')).toHaveCount(0);
			// Members are theirs to manage.
			const members = ana.locator('#members');
			await expect(members.getByRole('button', { name: 'Add member' })).toBeVisible();
			if (isMobile)
				for (const target of [members.getByLabel('Role').first(), members.getByRole('button', { name: /^Remove / }).first()])
					expect((await target.boundingBox())!.height).toBeGreaterThanOrEqual(40);
			await noSidewaysScroll(ana);
			await shot(ana, 'roles-providers');
		} finally {
			await ana.context().close();
		}
		await page.goto('/settings/workspace');
		await expect(page.locator('#providers').getByRole('button', { name: 'Add provider' })).toBeVisible();
	});

	test(`an editor saves an account connection and somebody else signs in (${mode})`, async ({ page }) => {
		await installModule(page, 'gmail');
		const bruno = await member(page, 'Bruno Reis', 'editor');
		const name = `Shop mail ${Date.now()}`;
		try {
			await theme(bruno, mode);
			await bruno.goto('/credentials');
			await bruno.getByRole('button', { name: 'New connection' }).click();
			const form = bruno.getByRole('dialog', { name: 'New connection' });
			await form.getByRole('combobox', { name: 'Type' }).click();
			await bruno.getByPlaceholder('Search').fill('Gmail');
			await bruno.getByRole('option', { name: 'Gmail account' }).click();
			await form.getByLabel('Name', { exact: true }).fill(name);
			await form.getByLabel('Client ID').fill('harbor-coffee');
			await form.getByLabel('Client secret').fill('made-up');
			await expect(form.getByText('an admin or the owner of this workspace opens it in Connections')).toBeVisible();
			await expect(form.getByRole('button', { name: 'Save and connect account' })).toHaveCount(0);
			// Everything fits the width of the dialog, the long address too.
			const inside = (await form.boundingBox())!;
			const copy = (await form.getByRole('button', { name: 'Copy' }).boundingBox())!;
			expect(copy.x + copy.width).toBeLessThan(inside.x + inside.width);
			await noSidewaysScroll(bruno);
			await shot(bruno, 'roles-account');
			await form.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(form).toBeHidden();
			const row = bruno.getByRole('listitem').filter({ hasText: name });
			await expect(row).toContainText('Not connected');
			await expect(row.getByRole('button')).toHaveCount(0);
		} finally {
			await bruno.context().close();
		}
		// The owner is offered to sign in to the account.
		await page.goto('/credentials');
		await page.getByRole('listitem').filter({ hasText: name }).getByRole('button', { name: 'Edit' }).click();
		await expect(page.getByRole('button', { name: 'Connect account' })).toBeVisible();

		// Access that the service ended is asked for again.
		await theme(page, mode);
		await page.route(/\/credentials\/[^/?]+$/, async (r) => {
			const res = await r.fetch();
			await r.fulfill({ response: res, json: { ...(await res.json()), oauth: { connected: false, ended: true } } });
		});
		await page.reload();
		await page.getByRole('listitem').filter({ hasText: name }).getByRole('button', { name: 'Edit' }).click();
		await expect(page.getByText('The access ended. Connect the account again.')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Connect again' })).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'connection-ended');
	});
}
