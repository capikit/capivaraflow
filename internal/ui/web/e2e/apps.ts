import { expect, type Page } from '@playwright/test';
import { workspace } from './fixtures';

export const H = { 'X-Requested-With': 'capivaraflow' };

export interface Shop {
	id: string;
	ws: string;
	/** The table of orders: item, amount, paid. */
	table: string;
	/** The address of the workspace in the API. */
	api: string;
	/** The app as it is saved. */
	saved(): Promise<any>;
	remove(): Promise<void>;
}

/** A table of made-up orders and an app over it, in the first workspace or in
 *  one of the test's own (at). pages gets the table's name. */
export async function shop(page: Page, pages: (table: string) => object[] = () => [{ title: 'Home', path: '' }], extra: object = {}, at = ''): Promise<Shop> {
	const ws = at || (await workspace(page));
	// Two projects run at once on one server: every name is of this test.
	const tag = `${Date.now()}_${Math.random().toString(36).slice(2, 6)}`;
	const table = `orders_${tag}`;
	const api = `/api/v1/workspaces/${ws}`;
	const send = async (method: 'post' | 'put', path: string, data: object) => {
		const r = await page.request[method](api + path, { headers: H, data });
		expect(r.ok(), await r.text()).toBeTruthy();
		return r.json();
	};
	await send('post', '/tables', {
		name: table,
		columns: [
			{ name: 'item', type: 'text' },
			{ name: 'amount', type: 'number' },
			{ name: 'paid', type: 'boolean' }
		]
	});
	for (const row of [
		{ item: 'Espresso', amount: 6, paid: true },
		{ item: 'Cheese bread', amount: 9 }
	]) await send('post', `/tables/${table}/rows`, row);
	const { id } = await send('post', '/apps', { name: 'Harbor Coffee', slug: `harbor-${tag.replace('_', '-')}`, pages: pages(table), ...extra });
	return {
		id,
		ws,
		table,
		api,
		saved: async () => (await page.request.get(`${api}/apps/${id}`, { headers: H })).json(),
		remove: async () => {
			await page.request.delete(`${api}/apps/${id}`, { headers: H });
			await page.request.delete(`${api}/tables/${table}`, { headers: H });
		}
	};
}

/** Adds a block from the Add menu of the editor; its settings open. */
export async function add(page: Page, block: string) {
	await page.getByRole('button', { name: 'Add', exact: true }).click();
	await page.getByRole('menuitem', { name: new RegExp(`^${block}\\b`) }).first().click();
}

/** Whether the page is shown as on a phone. */
export const onPhone = (page: Page) => (page.viewportSize()?.width ?? 0) < 768;

/** Chooses what the editor has in its header: on a phone it is under More. */
export async function choose(page: Page, name: 'App settings' | 'Theme' | 'Versions' | 'Redo') {
	if (!onPhone(page)) return page.getByRole('button', { name, exact: true }).click();
	await page.getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name, exact: true }).click();
}

/** Waits until the app is saved as it is on the screen. */
export const saved = (page: Page) => expect(page.getByRole('button', { name: 'Saved', exact: true })).toBeVisible();

/** Sets a text setting of the selected block the way a person does. */
export async function set(page: Page, label: string, value: string) {
	const field = page.getByLabel(label, { exact: true });
	await field.fill(value);
	await field.press('Tab');
}

/** Keeps a picture of the screen to look at, when SHOTS says where. */
export async function shot(page: Page, name: string) {
	const phone = (page.viewportSize()?.width ?? 0) < 640;
	if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${phone ? 'phone' : 'desktop'}-${name}.png`, animations: 'disabled' });
}
