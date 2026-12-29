import { test as base, expect, type Locator, type Page } from '@playwright/test';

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

/** Opens a workflow and, with the keyboard, its list of steps to add. The key
 *  is pressed once the canvas is there: before, nothing hears it. */
export async function openSteps(page: Page, workflow: string): Promise<Locator> {
	await page.goto(`/workflow/${workflow}`);
	await expect(page.locator('.svelte-flow__node').first()).toBeVisible();
	await page.keyboard.press('Tab');
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByRole('combobox')).toBeVisible();
	return dialog;
}

/** Installs an official module, as the administrator the tests sign in as. */
export async function installModule(page: Page, module: string) {
	const r = await page.request.put(`/api/v1/modules/${module}`, { headers: H });
	expect(r.ok(), await r.text()).toBeTruthy();
}

/** Somebody else at work: a new account with the role given in a workspace
 *  (the test person's first one, or ws), signed in on a page of its own with
 *  that workspace open. Close its context when done. */
export async function member(
	page: Page,
	name: string,
	role: 'admin' | 'editor' | 'viewer',
	ws?: string
): Promise<Page> {
	const id = ws ?? (await workspace(page));
	const unique = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
	const email = `${name.toLowerCase().replaceAll(' ', '.')}-${unique}@example.com`;
	const password = `e2e-${unique}-password`;
	const post = async (path: string, data: object) => {
		const r = await page.request.post(`/api/v1${path}`, { headers: H, data });
		expect(r.ok(), await r.text()).toBeTruthy();
	};
	await post('/users', { name, email, password });
	await post(`/workspaces/${id}/members`, { email, role });
	// The browser is a clean one, but for what the test person already closed
	// for good (the cookie notice).
	const { origins } = await page.context().storageState();
	const context = await page.context().browser()!.newContext({ storageState: { cookies: [], origins } });
	// From an address of their own, as people at work: many sign-ins of one
	// address in a minute are refused.
	const from = `203.0.113.${1 + Math.floor(Math.random() * 250)}`;
	const r = await context.request.post('/api/v1/auth/login', { headers: { ...H, 'X-Forwarded-For': from }, data: { email, password } });
	expect(r.ok(), await r.text()).toBeTruthy();
	await context.request.patch('/api/v1/auth/me', { headers: H, data: { welcomed: true } });
	await context.addInitScript((open) => localStorage.setItem('capivaraflow.ws', open), id);
	return context.newPage();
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

/** Takes a picture of the screen for whoever reviews it, when SHOTS names a
 *  folder: NAME-desktop-dark.png. */
export async function shot(page: Page, name: string) {
	if (!process.env.SHOTS) return;
	const at = page.viewportSize()!.width < 768 ? 'phone' : 'desktop';
	const mode = await page.evaluate(() => (document.documentElement.classList.contains('dark') ? 'dark' : 'light'));
	await page.screenshot({ path: `${process.env.SHOTS}/${name}-${at}-${mode}.png`, animations: 'disabled' });
}

export const test = base;
export { expect };

/** Opens the assistant from its round button, then switches to the rooms
 *  ("Room" in a workflow's editor) when asked. */
export async function openDock(page: Page, view: 'Assistant' | 'Rooms' | 'Room' = 'Assistant') {
	await page.getByRole('button', { name: 'Open the assistant' }).click();
	if (view !== 'Assistant') await page.getByRole('radio', { name: view, exact: true }).click();
}
