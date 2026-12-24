import { test as base, expect, type Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };

/** The id of the person's first workspace. */
export async function workspace(page: Page): Promise<string> {
	const r = await page.request.get('/api/v1/workspaces', { headers: H });
	const body = await r.json();
	return (body.items ?? body)[0].id;
}

/** Creates a workflow through the API and returns its id. */
export async function createWorkflow(
	page: Page,
	name: string,
	nodes: object[] = []
): Promise<string> {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
		headers: H,
		data: { name, graph: { nodes, edges: [] } }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	return (await r.json()).id;
}

/** Installs an official module, as the administrator the tests sign in as. */
export async function installModule(page: Page, module: string) {
	const r = await page.request.put(`/api/v1/modules/${module}`, { headers: H });
	expect(r.ok(), await r.text()).toBeTruthy();
}

/** Chooses the light or dark theme before the page loads. */
export async function theme(page: Page, mode: 'light' | 'dark') {
	await page.addInitScript((m) => localStorage.setItem('mode-watcher-mode', m), mode);
}

/** Fails when the page is wider than the screen (sideways scrolling). */
export async function noSidewaysScroll(page: Page) {
	const [scroll, client] = await page.evaluate(() => [
		document.documentElement.scrollWidth,
		document.documentElement.clientWidth
	]);
	expect(scroll, 'the page scrolls sideways').toBeLessThanOrEqual(client + 1);
}

export const test = base;
export { expect };

/** Opens the assistant from its round button, then switches to the rooms
 *  ("Room" in a workflow's editor) when asked. */
export async function openDock(page: Page, view: 'Assistant' | 'Rooms' | 'Room' = 'Assistant') {
	await page.getByRole('button', { name: 'Open the assistant' }).click();
	if (view !== 'Assistant') await page.getByRole('radio', { name: view, exact: true }).click();
}
