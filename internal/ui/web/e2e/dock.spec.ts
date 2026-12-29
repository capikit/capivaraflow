import { test, expect, workspace, createWorkflow, openDock, noSidewaysScroll, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;
const box = (page: Page) => page.getByRole('textbox', { name: 'Ask for a change, a test or an explanation…' });
/** The panel's X. */
const closeDock = (page: Page) => page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true });
const fab = (page: Page) => page.getByRole('button', { name: 'Open the assistant' });

// The round button is on every screen; it opens the workspace assistant,
// which talks from the screen it is opened on, and the panel stays open
// from one screen to the next.
test('the assistant opens from any screen and knows the screen', async ({ page, isMobile }) => {
	const ws = await workspace(page);
	const prov = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
		headers: H,
		// Nothing answers there: the turn fails at once, which is enough here.
		data: { kind: 'ollama', name: 'Nowhere', baseUrl: 'http://127.0.0.1:9', defaultModel: 'none' }
	});
	expect(prov.ok(), await prov.text()).toBeTruthy();
	const pid = (await prov.json()).id;
	const app = await page.request.post(`/api/v1/workspaces/${ws}/apps`, { headers: H, data: { name: `Sales ${Date.now()}` } });
	expect(app.ok(), await app.text()).toBeTruthy();
	const { slug, name } = await app.json();
	try {
		await page.goto(`/apps/${slug}/edit`);
		await openDock(page, 'Assistant');
		await expect(page.getByText('Ask about what is on this screen', { exact: false })).toBeVisible();
		await noSidewaysScroll(page);

		const sent = page.waitForRequest((r) => r.url().endsWith('/assistant/conversation/messages') && r.method() === 'POST');
		await box(page).fill('add a chart of orders per day');
		await box(page).press('Enter');
		if (isMobile) {
			// A phone's keyboard has no Shift+Enter: Enter starts a new line.
			await expect(box(page)).toHaveValue('add a chart of orders per day\n');
			await page.getByRole('dialog').getByRole('button', { name: 'Send' }).click();
		}
		const body = (await sent).postDataJSON();
		expect(body.page).toMatchObject({ kind: 'app', id: slug, name });
		// The turn ends (nothing answers): the panel is free again.
		await expect(page.getByRole('button', { name: 'Send' }).last()).toBeVisible({ timeout: 15_000 });

		// A click outside closes the panel (on a phone the panel covers the
		// screen: its X closes it).
		if (test.info().project.name === 'phone') await closeDock(page).click();
		else await page.mouse.click(60, 400);
		await expect(fab(page)).toBeVisible();
		await page.goto('/data');
		// Another screen, the same conversation.
		await openDock(page);
		const said = page.getByText('add a chart of orders per day');
		await expect(said).toBeVisible();
		await expect(fab(page)).toHaveCount(0);

		// Clearing the conversation cannot be taken back, so it asks first.
		const clear = async (answer: string) => {
			await page.getByRole('dialog').getByRole('button', { name: 'More', exact: true }).click();
			await page.getByRole('menuitem', { name: 'Clear conversation' }).click();
			const ask = page.getByRole('alertdialog', { name: 'Clear this conversation?' });
			await expect(ask).toBeVisible();
			if (shots && answer === 'Cancel') await page.screenshot({ path: `${shots}/clear-${isMobile ? 'phone' : 'desktop'}.png` });
			await ask.getByRole('button', { name: answer }).click();
			await expect(ask).toHaveCount(0);
		};
		await clear('Cancel');
		await expect(said).toBeVisible();
		await clear('Clear conversation');
		await expect(said).toHaveCount(0);
		await expect(page.getByText('Ask about what is on this screen', { exact: false })).toBeVisible();
		await closeDock(page).click();
		await expect(fab(page)).toBeVisible();
	} finally {
		await page.request.post(`/api/v1/workspaces/${ws}/assistant/conversation/clear`, { headers: H });
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H });
		await page.request.delete(`/api/v1/workspaces/${ws}/providers/${pid}`, { headers: H });
	}
});

// In a workflow's editor the dock shows that workflow's own conversation,
// apart from the workspace one.
test('in the editor the dock is the workflow assistant', async ({ page }) => {
	const id = await createWorkflow(page, `Dock editor ${Date.now()}`);
	await page.goto(`/workflow/${id}`);
	await openDock(page, 'Assistant');
	// The workflow's own room (a workspace panel offers "Rooms").
	// The button opens the assistant; the room is a switch at its top.
	await expect(page.getByRole('radio', { name: 'Assistant' })).toBeChecked();
	await page.getByRole('radio', { name: 'Room', exact: true }).click();
	// The panel lies over the editor, which keeps its whole width; Esc closes it.
	expect(await page.locator('main, .svelte-flow').first().evaluate((el) => el.getBoundingClientRect().width)).toBeGreaterThan(
		(page.viewportSize()?.width ?? 0) * 0.6
	);
	await page.keyboard.press('Escape');
	await expect(fab(page)).toBeVisible();
	await openDock(page, 'Room');
	await expect(page.getByText("This workflow has no room yet", { exact: false }).first()).toBeVisible();
	await closeDock(page).click();
	await expect(fab(page)).toBeVisible();
});

// The rooms open in the panel too, without leaving the screen.
test('rooms open in the dock', async ({ page }) => {
	const ws = await workspace(page);
	const name = `Planning ${Date.now()}`;
	const r = await page.request.post(`/api/v1/workspaces/${ws}/rooms`, { headers: H, data: { name } });
	expect(r.ok(), await r.text()).toBeTruthy();
	const rid = (await r.json()).room.id;
	try {
		await page.goto('/apps');
		await openDock(page, 'Rooms');
		await page.getByRole('button', { name: new RegExp(name) }).click();
		await expect(page.getByRole('link', { name: 'Open in Rooms' })).toHaveAttribute('href', `/rooms/${rid}`);
		await page.getByRole('button', { name: 'All rooms' }).click();
		await expect(page.getByText('Pick a room to talk in', { exact: false })).toBeVisible();
		await expect(page).toHaveURL(/\/apps$/);
		await closeDock(page).click();
	} finally {
		await page.request.delete(`/api/v1/workspaces/${ws}/rooms/${rid}`, { headers: H });
	}
});

// The tour has a step for the button, and lights the real one up.
test('the tour points at the button', async ({ page }) => {
	await page.goto('/apps');
	await page.getByRole('button', { name: 'Account and settings' }).click();
	await page.getByRole('menuitem', { name: 'Tour of capivaraflow' }).click();
	await page.getByRole('button', { name: 'Help on any screen' }).click();
	await expect(page.getByRole('heading', { name: 'Help on any screen' })).toBeVisible();
	await expect(page.locator('[data-tour="dock"]')).toHaveClass(/dock-spotlight/);
	await page.keyboard.press('Escape');
	await expect(page.locator('[data-tour="dock"]')).not.toHaveClass(/dock-spotlight/);
});
