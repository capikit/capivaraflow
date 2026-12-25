import { test, expect, createWorkflow, noSidewaysScroll, theme, workspace } from './fixtures';

const shots = process.env.SHOTS;

const codeStep = {
	id: 'code',
	type: 'core.code',
	name: 'Join quotes',
	params: { code: 'return items;' },
	position: { x: 0, y: 0 }
};

test.describe('on a phone', () => {
	test.skip(({ isMobile }) => !isMobile, 'phone layout');

	// v0.1.41: an empty workflow opened on a blank Steps view.
	test('an empty workflow shows how to start', async ({ page }) => {
		const id = await createWorkflow(page, 'Empty one');
		await page.goto(`/workflow/${id}`);
		await page.getByRole('button', { name: 'Steps' }).click();
		await expect(page.getByText('What should this workflow do?')).toBeVisible();
		await expect(page.getByText('or add the first step yourself')).toBeVisible();
		await noSidewaysScroll(page);
	});

	// v0.1.41: a step's settings were squeezed beside its data.
	test('a step opens full screen with tabs', async ({ page }) => {
		const id = await createWorkflow(page, 'With a step', [codeStep]);
		await page.goto(`/workflow/${id}`);
		await page.getByRole('button', { name: 'Steps' }).click();
		await page
			.getByRole('listitem')
			.getByRole('button', { name: /Join quotes/ })
			.click();
		for (const tab of ['Parameters', 'Settings', 'Input', 'Output']) {
			await expect(page.getByRole('tab', { name: tab, exact: true })).toBeVisible();
		}
		await expect(page.getByRole('tab', { name: 'Node settings' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Test', exact: true })).toBeVisible();
		await page.getByRole('tab', { name: 'Output' }).click();
		await expect(page.getByRole('tab', { name: 'Output' })).toHaveAttribute('data-state', 'active');
		await noSidewaysScroll(page);
	});
});

test.describe('on a desktop', () => {
	test.skip(({ isMobile }) => !!isMobile, 'desktop layout');

	test('a step opens beside its data, without phone tabs', async ({ page }) => {
		const id = await createWorkflow(page, 'Desktop step', [codeStep]);
		await page.goto(`/workflow/${id}`);
		await page.getByText('Join quotes').first().dblclick();
		// The desktop split: settings and data side by side.
		await expect(page.getByRole('tab', { name: 'Node settings' })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Parameters' })).toBeVisible();
		await expect(page.getByRole('tab', { name: 'Input' })).toBeVisible();
	});
});

// Bug from a phone: the full code editor's menu bar ran past the screen's edge
// (Run and Close cut off) and long lines ran off it too.
test.describe('the full code editor on a phone', () => {
	test.skip(({ isMobile }) => !isMobile, 'phone layout');

	test('fits the screen and wraps long lines', async ({ page }) => {
		const long = `// ${'a long comment that does not fit on a phone '.repeat(3)}\nreturn items;`;
		const id = await createWorkflow(page, 'Code on a phone', [
			{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
			{ ...codeStep, params: { code: long }, position: { x: 300, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		await page
			.getByRole('listitem')
			.getByRole('button', { name: /Join quotes/ })
			.click();
		await page
			.getByRole('button', { name: 'Open in full editor' })
			.filter({ visible: true })
			.first()
			.click();
		const dialog = page.getByRole('dialog');
		await expect(dialog.locator('.cm-editor')).toBeVisible();

		// Nothing of the window lies outside the screen, and its buttons show.
		const width = page.viewportSize()!.width;
		const box = (await dialog.boundingBox())!;
		expect(box.x).toBeGreaterThanOrEqual(0);
		expect(box.x + box.width).toBeLessThanOrEqual(width + 1);
		for (const name of ['Menu', 'Run', 'Close']) {
			const b = (await dialog.getByRole('button', { name, exact: true }).boundingBox())!;
			expect(b.x + b.width, `${name} is on screen`).toBeLessThanOrEqual(width);
		}
		// The editor does not scroll sideways: the comment wraps.
		const scroller = dialog.locator('.cm-scroller');
		expect(await scroller.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);

		// The menus are one tap away.
		await dialog.getByRole('button', { name: 'Menu', exact: true }).click();
		await page.getByRole('menuitem', { name: 'View' }).click();
		await expect(page.getByRole('menuitemcheckbox', { name: 'Wrap long lines' })).toBeChecked();
		await page.keyboard.press('Escape');
	});
});

// v0.1.44: while the assistant worked, its notice sat centred over the canvas
// and covered the canvas buttons (Arrange, Note) at the top left.
test('the assistant-at-work notice covers no canvas button', async ({ page, isMobile }) => {
	const id = await createWorkflow(page, 'Busy assistant', [
		{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
		codeStep
	]);
	// The assistant is busy, as the server says while a turn runs.
	await page.route('**/conversation', async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		const res = await route.fetch();
		await route.fulfill({ response: res, json: { ...(await res.json()), busy: true } });
	});
	await page.goto(`/workflow/${id}`);
	if (isMobile) await page.getByRole('button', { name: 'Canvas' }).click();
	const notice = page.getByRole('status').filter({ hasText: /assistant is working|Working/ });
	await expect(notice).toBeVisible();
	const n = (await notice.boundingBox())!;
	for (const name of ['Arrange', 'Note']) {
		const b = page.getByRole('button', { name, exact: true }).filter({ visible: true }).first();
		const r = (await b.boundingBox())!;
		const apart =
			r.x + r.width <= n.x ||
			n.x + n.width <= r.x ||
			r.y + r.height <= n.y ||
			n.y + n.height <= r.y;
		expect(apart, `the notice covers ${name}`).toBe(true);
	}
	expect(n.x + n.width).toBeLessThanOrEqual(page.viewportSize()!.width);
});

// Before 0.1.76 a step with two inputs added with "+" got a connection to an
// input it does not have: no line on the canvas, and nothing arrived.
for (const mode of ['dark', 'light'] as const) {
	test(`a step with two inputs added after another is connected (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await createWorkflow(page, 'Two inputs', [codeStep]);
		await page.goto(`/workflow/${id}`);
		if (isMobile) await page.getByRole('button', { name: 'Canvas' }).click();
		const step = page.locator('.svelte-flow__node').filter({ hasText: 'Join quotes' });
		await expect(step.getByText('JavaScript · 1 line', { exact: true })).toBeVisible();
		await step.getByRole('button', { name: 'Add step' }).click();
		const dialog = page.getByRole('dialog');
		await dialog.getByRole('combobox').fill('Join branches');
		await dialog.getByRole('option', { name: 'Join branches' }).first().click();
		// The new step opens for its settings.
		const settings = page.getByRole('complementary', { name: 'Join branches' }).filter({ visible: true });
		await expect(settings).toBeVisible();
		await settings.getByRole('button', { name: 'Close' }).click();
		await expect(page.locator('.svelte-flow__edge')).toHaveCount(1);
		if (shots) {
			await page.getByRole('button', { name: 'Arrange', exact: true }).filter({ visible: true }).first().click();
			await page.waitForTimeout(600);
			await page.screenshot({ path: `${shots}/two-inputs-${mode}-${isMobile ? 390 : 1280}.png` });
		}
		const ws = await workspace(page);
		const wf = await (
			await page.request.get(`/api/v1/workspaces/${ws}/workflows/${id}`, { headers: { 'X-Requested-With': 'capivaraflow' } })
		).json();
		expect(wf.graph.edges).toHaveLength(1);
		expect(wf.graph.edges[0].targetPort).toBe('input1');
	});
}
