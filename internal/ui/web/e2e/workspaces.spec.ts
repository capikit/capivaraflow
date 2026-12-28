import { test, expect, member, noSidewaysScroll, theme, shot } from './fixtures';
import type { Page } from '@playwright/test';

// A workspace from beginning to end on the screen: made, renamed, shared,
// passed on, left and deleted. The people here have accounts of their own.

const H = { 'X-Requested-With': 'capivaraflow' };
const at = (page: Page, name: string) => page.getByRole('button', { name: `Workspace: ${name}`, exact: true });
/** The pages this person opens from here on show that workspace. */
const stayIn = (page: Page, ws: string) => page.addInitScript((id) => localStorage.setItem('capivaraflow.ws', id), ws);

/** Fills in the "New workspace" dialog and returns the id of what it made. */
async function create(page: Page, name: string): Promise<string> {
	const ask = page.getByRole('dialog', { name: 'New workspace' });
	await ask.getByLabel('Name').fill(name);
	await ask.getByRole('button', { name: 'Create' }).click();
	await expect(at(page, name)).toBeVisible();
	return page.evaluate(() => localStorage.getItem('capivaraflow.ws')!);
}

for (const mode of ['light', 'dark'] as const) {
	test(`a workspace is made, renamed, passed on and left (${mode})`, async ({ page, isMobile }) => {
		const ana = await member(page, 'Ana Lima', 'viewer');
		const bruno = await member(page, 'Bruno Reis', 'viewer');
		try {
			await theme(ana, mode);
			await ana.goto('/');
			await ana.getByRole('button', { name: /^Workspace: / }).click();
			await expect(ana.getByRole('menuitem', { name: 'New workspace' })).toBeVisible();
			await shot(ana, 'ws-menu');
			await ana.getByRole('menuitem', { name: 'New workspace' }).click();
			await stayIn(ana, await create(ana, 'Harbor'));

			// Its home has nothing yet, and the box that says so ends with the page.
			await ana.goto('/');
			const nothing = ana.locator('[data-slot=empty]').first();
			await expect(nothing).toBeVisible();
			const box = (await nothing.boundingBox())!;
			expect(box.x + box.width).toBeLessThanOrEqual(ana.viewportSize()!.width - 16);
			await shot(ana, 'home-empty');

			await ana.goto('/settings/workspace');
			const save = ana.locator('#name').getByRole('button', { name: 'Save' });
			await expect(save).toBeDisabled();
			await ana.getByLabel('Name of the workspace').fill('Harbor Coffee');
			await shot(ana, 'ws-name');
			await save.click();
			await expect(at(ana, 'Harbor Coffee')).toBeVisible();

			// Bruno comes in as an editor. Only an admin can be given the workspace.
			const members = ana.locator('#members');
			const { user } = await (await bruno.request.get('/api/v1/auth/me', { headers: H })).json();
			await members.getByLabel('E-mail').fill(user.email);
			await members.getByRole('button', { name: 'Add member' }).click();
			const his = members.getByRole('listitem').filter({ hasText: 'Bruno Reis' });
			await his.getByLabel('Role').click();
			await expect(ana.getByRole('option', { name: 'Editor' })).toBeVisible();
			await expect(ana.getByRole('option', { name: 'Owner' })).toHaveCount(0);
			await ana.getByRole('option', { name: 'Admin' }).click();
			await expect(his.getByLabel('Role')).toContainText('Admin');
			await his.getByLabel('Role').click();
			await ana.getByRole('option', { name: 'Owner' }).click();
			const ask = ana.getByRole('alertdialog', { name: 'Pass the workspace on to Bruno Reis?' });
			await expect(ask).toBeVisible();
			await shot(ana, 'ws-pass-on');
			await ask.getByRole('button', { name: 'Cancel' }).click();
			await expect(his.getByLabel('Role')).toContainText('Admin');
			await his.getByLabel('Role').click();
			await ana.getByRole('option', { name: 'Owner' }).click();
			await ask.getByRole('button', { name: 'Pass it on' }).click();
			await expect(his).toContainText('Owner');

			// It is no longer hers to rename or delete, and now she may leave.
			await expect(ana.locator('#name')).toHaveCount(0);
			await expect(ana.locator('#delete')).toHaveCount(0);
			const leave = members.getByRole('listitem').filter({ hasText: 'Ana Lima' }).getByRole('button', { name: 'Leave' });
			if (isMobile) expect((await leave.boundingBox())!.height).toBeGreaterThanOrEqual(40);
			await leave.scrollIntoViewIfNeeded();
			await noSidewaysScroll(ana);
			await shot(ana, 'ws-members');
			await leave.click();
			await ana
				.getByRole('alertdialog', { name: 'Leave the workspace “Harbor Coffee”?' })
				.getByRole('button', { name: 'Leave' })
				.click();
			await expect(ana.getByText('You left “Harbor Coffee”')).toBeVisible();
			await expect(at(ana, 'Harbor Coffee')).toHaveCount(0);
		} finally {
			await ana.context().close();
			await bruno.context().close();
		}
	});

	test(`a deleted workspace says what goes with it, and nobody is left without a way on (${mode})`, async ({ page }) => {
		const bruno = await member(page, 'Bruno Reis', 'viewer');
		try {
			await theme(bruno, mode);
			const all = await (await bruno.request.get('/api/v1/workspaces', { headers: H })).json();
			const own = all.find((w: { role: string }) => w.role === 'owner');
			await stayIn(bruno, own.id);
			const api = `/api/v1/workspaces/${own.id}`;
			const post = async (path: string, data: object) => {
				const r = await bruno.request.post(api + path, { headers: H, data });
				expect(r.ok(), await r.text()).toBeTruthy();
			};
			await post('/tables', { name: 'orders', columns: [{ name: 'item', type: 'text' }] });
			await post('/infra/config', { kind: 'config', name: 'shop', data: { greeting: 'hello' } });

			await bruno.goto('/settings/workspace');
			await bruno.locator('#delete').getByRole('button', { name: 'Delete workspace' }).click();
			const dialog = bruno.getByRole('dialog', { name: `Delete the workspace “${own.name}”?` });
			await expect(dialog).toContainText('Delete its infrastructure (config: 1).');
			await expect(dialog.getByRole('link', { name: 'Infrastructure' })).toBeVisible();
			await shot(bruno, 'ws-delete-first');
			const gone = await bruno.request.delete(`${api}/infra/config/shop`, { headers: H });
			expect(gone.ok(), await gone.text()).toBeTruthy();
			await dialog.getByRole('button', { name: 'Check again' }).click();

			await expect(dialog).toContainText('Tables');
			const forGood = dialog.getByRole('button', { name: 'Delete for good' });
			await expect(forGood).toBeDisabled();
			await dialog.getByLabel('To confirm, write its name').fill('something else');
			await expect(forGood).toBeDisabled();
			await dialog.getByLabel('To confirm, write its name').fill(own.name);
			await shot(bruno, 'ws-delete');
			await noSidewaysScroll(bruno);
			await forGood.click();
			await expect(bruno.getByText(`Workspace “${own.name}” deleted`)).toBeVisible();
			expect((await bruno.request.get(api, { headers: H })).status()).toBe(404);

			// Out of the only other one too: the panel says what to do.
			await bruno.goto('/settings/workspace');
			await bruno.locator('#members').getByRole('button', { name: 'Leave' }).click();
			await bruno.getByRole('alertdialog').getByRole('button', { name: 'Leave' }).click();
			await expect(bruno.getByText('You are in no workspace')).toBeVisible();
			await expect(bruno.getByRole('button', { name: 'Open the assistant' })).toHaveCount(0);
			await noSidewaysScroll(bruno);
			await shot(bruno, 'ws-none');
			await bruno.getByRole('main').getByRole('button', { name: 'New workspace' }).click();
			await create(bruno, 'Reis');
		} finally {
			await bruno.context().close();
		}
	});
}
