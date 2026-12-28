import { test, expect, noSidewaysScroll, openDock, theme, type Page } from './fixtures';
import { choose, H, onPhone, saved, set, shop, shot, type Shop } from './apps';
import { played, provide } from './player';

// Going back: Undo takes back what was done here, by the person or by the
// assistant for them, and the versions keep what the app was before today.

const heading = (text: string) => ({ type: 'heading', x: 0, y: 0, w: 12, h: 2, props: { text } });
const canvas = (page: Page) => page.locator('.app-root').first();
const titles = async (s: Shop) => (await s.saved()).pages.map((p: { title: string }) => p.title);

/** Changes the app from somewhere else than its editor: with capi. */
async function withCapi(page: Page, s: Shop, change: (app: any) => void) {
	const app = await s.saved();
	change(app);
	const r = await page.request.put(`${s.api}/apps/${s.id}`, { headers: { ...H, 'User-Agent': 'capivaraflow-ctl' }, data: app });
	expect(r.ok(), await r.text()).toBeTruthy();
}

test('what the assistant did about one message is one step of Undo', async ({ page }) => {
	const made = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `Undo ${Date.now()}` } });
	const ws = (await made.json()).id;
	await page.addInitScript((id) => localStorage.setItem('capivaraflow.ws', id), ws);
	const s = await shop(page, () => [{ title: 'Home', path: '', blocks: [heading('Welcome in')] }], {}, ws);
	const { slug } = await s.saved();
	const add = (title: string) => ({ call: 'save_app_page', args: { app: slug, page: { title, path: title.toLowerCase(), blocks: [heading(title)] } } });
	const ai = await played([add('Prices'), add('Hours'), { say: 'Two pages are ready.' }, { say: 'OK' }]);
	await provide(page, ws, ai.url);
	const undo = page.getByRole('button', { name: 'Undo', exact: true });
	const pages = page.getByRole('tab');
	try {
		await page.goto(`/apps/${s.id}/edit`);
		await expect(undo).toBeDisabled();
		// Something of the person's own first.
		await page.locator('[data-block] [role=button], [data-block] button').first().click();
		await set(page, 'Text*', 'Good morning');
		await saved(page);

		await openDock(page);
		const panel = page.getByRole('dialog');
		await panel.getByRole('textbox').fill('Add the prices and the hours');
		await panel.getByRole('button', { name: 'Send', disabled: false }).click();
		await expect(panel.getByText('Two pages are ready.')).toBeVisible();
		await panel.getByRole('button', { name: 'Close', exact: true }).first().click();
		await expect(panel).toHaveCount(0);
		await expect(page.getByRole('tab', { name: 'Hours' })).toBeVisible();
		expect(await titles(s)).toEqual(['Home', 'Prices', 'Hours']);

		// One press takes back both pages, and leaves what the person wrote.
		await undo.click();
		await expect(page.getByRole('tab', { name: 'Prices' })).toHaveCount(0);
		await expect(page.getByRole('tab', { name: 'Hours' })).toHaveCount(0);
		await expect(canvas(page).getByText('Good morning')).toBeVisible();
		await expect.poll(() => titles(s)).toEqual(['Home']);
		await undo.click();
		await expect(canvas(page).getByText('Welcome in')).toBeVisible();
		await choose(page, 'Redo');
		await choose(page, 'Redo');
		await expect(page.getByRole('tab', { name: 'Hours' })).toBeVisible();
		await expect(pages.first()).toBeVisible();
		await expect.poll(() => titles(s)).toEqual(['Home', 'Prices', 'Hours']);

		// The versions say who did what.
		await choose(page, 'Versions');
		await expect(page.getByRole('dialog').getByText('with the assistant')).toBeVisible();
	} finally {
		ai.server.closeAllConnections();
		ai.server.close();
	}
});

for (const mode of ['light', 'dark'] as const) {
	test(`the app goes back to a version (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const s = await shop(page, (table) => [
			{
				title: 'Home',
				path: '',
				blocks: [
					heading('Open from seven'),
					{ type: 'stat', x: 0, y: 2, w: 4, h: 3, props: { label: 'Orders', table, op: 'count' } },
					{ type: 'table', x: 0, y: 5, w: 12, h: 5, props: { table, columns: 'item, amount' } }
				]
			}
		]);
		const versions = page.getByRole('dialog', { name: 'Versions' });
		try {
			await page.goto(`/apps/${s.id}/edit`);
			await choose(page, 'Versions');
			await expect(versions.getByText('There is only what the app is now.')).toBeVisible();
			await shot(page, `versions-none-${mode}`);
			await versions.getByRole('button', { name: 'Close' }).click();

			await withCapi(page, s, (app) => {
				app.pages[0].sections[0].blocks[0].props.text = 'Closed on Mondays';
				app.pages.push({ title: 'Prices', path: 'prices', blocks: [heading('Prices')] });
				app.theme = { ...app.theme, accent: '#b4532a' };
			});
			await page.reload();
			await page.locator('[data-block] [role=button], [data-block] button').first().click();
			await set(page, 'Subtitle', 'Until further notice');
			await saved(page);

			await choose(page, 'Versions');
			const row = (n: number) => versions.getByRole('button', { name: new RegExp(`^Version ${n}\\b`) });
			await expect(row(3)).toContainText('Current');
			await expect(row(3)).toContainText('in the editor');
			await expect(row(3)).toContainText('Changed: Home');
			await expect(row(2)).toContainText('with capi');
			await expect(row(2)).toContainText('New: Prices');
			await expect(row(2)).toContainText('Theme');
			await shot(page, `versions-list-${mode}`);

			// Looked at first, with the data there is now. What the app is now
			// has nothing to go back to.
			await row(3).click();
			await expect(versions.getByText('Until further notice')).toBeVisible();
			await expect(versions.getByRole('button', { name: 'Go back to this one' })).toHaveCount(0);
			if (onPhone(page)) await versions.getByRole('button', { name: 'Back', exact: true }).click();
			await row(1).click();
			await expect(versions.getByText('Open from seven')).toBeVisible();
			await expect(versions.getByText('Cheese bread')).toBeVisible();
			await noSidewaysScroll(page);
			await shot(page, `versions-one-${mode}`);
			await versions.getByRole('button', { name: 'Go back to this one' }).click();
			await expect(versions).toHaveCount(0);
			await expect(page.getByText('The app is again as it was in version 1.')).toBeVisible();
			await expect(canvas(page).getByText('Open from seven')).toBeVisible();
			await expect(page.getByRole('tab', { name: 'Prices' })).toHaveCount(0);
			await expect.poll(() => titles(s)).toEqual(['Home']);

			// And back again, with Undo.
			await page.getByRole('button', { name: 'Undo', exact: true }).click();
			await expect(canvas(page).getByText('Until further notice')).toBeVisible();
			await expect(page.getByRole('tab', { name: 'Prices' })).toBeVisible();
			await expect.poll(() => titles(s)).toEqual(['Home', 'Prices']);
		} finally {
			await s.remove();
		}
	});
}
