import { test, expect, noSidewaysScroll, theme, createWorkflow, workspace } from './fixtures';

// The Infrastructure page: a resource is created with the form, edited as
// YAML in the same centered dialog (which shows what changes before
// saving), then opened on its own page and deleted from there.

for (const mode of ['light', 'dark'] as const) {
	test(`a config is created, edited, opened and deleted (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const name = `cfg-${mode}-${Date.now() % 100000}`;
		await page.goto('/infra/config');
		await page.getByRole('button', { name: 'New config' }).click();

		// The form: name and one key, in the General tab.
		const dialog = page.getByRole('dialog');
		await dialog.getByLabel('Name', { exact: true }).fill(name);
		await dialog.getByRole('button', { name: 'Add' }).last().click();
		await dialog.getByLabel('Keys and values: Key 1').fill('LOG_LEVEL');
		await dialog.getByLabel('Keys and values: Value 1').fill('info');

		// The YAML tab shows what the form holds.
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		const editor = dialog.locator('.cm-content');
		await expect(editor).toContainText(`name: ${name}`);
		await expect(editor).toContainText('LOG_LEVEL: info');

		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog).toContainText(`${name} will be created.`);
		await noSidewaysScroll(page);
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(dialog).toBeHidden();

		const menu = page.getByRole('button', { name: `Actions for ${name}` }).locator('visible=true');
		await expect(menu).toBeVisible();

		// Edit as YAML: the review lists the field that changes, by its label.
		// The menu groups what it offers: a config is changed, or given to a workflow.
		await menu.click();
		await expect(page.getByRole('menuitem', { name: 'Open its page' })).toBeVisible();
		await expect(page.getByRole('group', { name: 'Change' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Attach to a workflow' })).toBeVisible();
		await page.getByRole('menuitem', { name: 'Edit' }).click();
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		await expect(editor).toContainText(`name: ${name}`);
		await editor.click();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.insertText(`kind: config\nname: ${name}\ndata:\n  LOG_LEVEL: debug\n`);
		// Back to the form: it took the file's value.
		await dialog.getByRole('tab', { name: 'General' }).click();
		await expect(dialog.getByLabel('Keys and values: Value 1')).toHaveValue('debug');
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog.getByRole('cell', { name: 'Keys and values › LOG_LEVEL' })).toBeVisible();
		await expect(dialog).toContainText('debug');
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toBeHidden();

		// Its own page: fields, YAML and the same menu.
		await page.getByRole('link', { name, exact: true }).locator('visible=true').click();
		await expect(page).toHaveURL(new RegExp(`/infra/config/${name}$`));
		await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
		await expect(page.getByRole('tabpanel', { name: 'Details' }).getByText('LOG_LEVEL: debug')).toBeVisible();
		await page.getByRole('tab', { name: 'YAML' }).click();
		await expect(page.locator('.cm-content')).toContainText('LOG_LEVEL: debug');
		await noSidewaysScroll(page);

		await page.getByRole('button', { name: `Actions for ${name}` }).click();
		await page.getByRole('menuitem', { name: 'Delete' }).click();
		await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
		await expect(page).toHaveURL(/\/infra\/config$/);
		await expect(page.getByRole('button', { name: `Actions for ${name}` }).locator('visible=true')).toBeHidden();
	});
}

test('a resource that is not there says so', async ({ page }) => {
	await page.goto('/infra/config/no-such-config');
	await expect(page.getByText('There is no no-such-config here')).toBeVisible();
});

test('a domain is claimed for the workspace and given up', async ({ page }) => {
	const name = `d${Date.now() % 100000}.example.org`;
	await page.goto('/infra/domain');
	await page.getByRole('button', { name: 'New domain' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Name', { exact: true }).fill(name);
	await dialog.getByRole('button', { name: 'Review changes' }).click();
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(dialog).toBeHidden();

	await page.getByRole('link', { name, exact: true }).locator('visible=true').click();
	await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
	await expect(page.getByText('0 routes').first()).toBeVisible();
	await noSidewaysScroll(page);

	await page.getByRole('button', { name: `Actions for ${name}` }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/infra\/domain$/);
});

// A workflow's step declares a config: publishing shows what will change,
// then the config is the workflow's; deleting the workflow asks what to do
// with it.
test('a workflow owns the infrastructure its steps declare', async ({ page }) => {
	const n = Date.now() % 100000;
	const wfName = `Owns infra ${n}`;
	const cfg = `owned-${n}`;
	const id = await createWorkflow(page, wfName, [
		{ id: 't', type: 'trigger.manual', name: 'Start', position: { x: 0, y: 0 }, params: {} },
		{ id: 'c', type: 'infra.config', name: 'Settings', position: { x: 0, y: 160 }, params: { resource: `name: ${cfg}\ndata:\n  LOG: info\n` } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Publish', exact: true }).click();
	const plan = page.getByRole('dialog');
	await expect(plan).toContainText('Publishing changes the infrastructure');
	await expect(plan.getByTestId('infra-plan')).toContainText(cfg);
	await expect(plan.getByTestId('infra-plan')).toContainText('Created');
	await noSidewaysScroll(page);
	await plan.getByRole('button', { name: 'Publish' }).click();
	await expect(plan).toBeHidden();

	await page.goto('/infra/config');
	await expect(page.getByText(`managed by the workflow ${wfName}`).locator('visible=true')).toBeVisible();

	await page.goto('/');
	await page.getByPlaceholder('Search all workflows').fill(wfName);
	await expect(page.getByRole('link', { name: `Open ${wfName}` })).toHaveCount(1);
	await page.getByRole('button', { name: 'More' }).locator('visible=true').first().click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	const ask = page.getByRole('alertdialog');
	await expect(ask).toContainText(cfg);
	await ask.getByRole('button', { name: 'Keep, with no owner' }).click();
	await expect(ask).toBeHidden();

	await page.goto('/infra/config');
	await page.getByRole('button', { name: /No owner only/ }).click();
	await expect(page.getByRole('link', { name: cfg, exact: true }).locator('visible=true')).toBeVisible();
	await expect(page.getByTestId('orphan-badge').locator('visible=true').first()).toBeVisible();
});

// A step taken out deletes nothing: publishing says its container goes on
// running and offers to turn it off (the plan is made up: this server runs
// no containers).
for (const width of [1280, 390]) {
	test(`publishing offers to turn off a container that lost its step (${width}px)`, async ({ page }) => {
		await page.setViewportSize({ width, height: 800 });
		const id = await createWorkflow(page, `Lost step ${width} ${Date.now() % 100000}`, [
			{ id: 't', type: 'trigger.manual', name: 'Start', position: { x: 0, y: 0 }, params: {} },
			{ id: 'c', type: 'infra.config', name: 'Settings', position: { x: 0, y: 160 }, params: { resource: 'name: left' } }
		]);
		await page.route('**/infra/plan', (r) =>
			r.fulfill({ json: { results: [{ kind: 'container', name: 'old-site', action: 'released' }, { kind: 'domain', name: 'old.example.com', action: 'released' }] } })
		);
		let sent: unknown;
		await page.route('**/publish', (r) => {
			sent = r.request().postDataJSON();
			return r.fulfill({ status: 409, json: { error: { code: 'conflict', message: 'made up' } } });
		});
		await page.goto(`/workflow/${id}`);
		await page.getByRole('button', { name: 'Publish', exact: true }).click();
		const plan = page.getByRole('dialog');
		await expect(plan).toContainText('It goes on running, with no owner');
		await expect(plan).toContainText('Nothing is deleted');
		await expect(plan.getByRole('checkbox')).toHaveCount(1);
		await noSidewaysScroll(page);
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/publish-lost-step-${width}-${test.info().project.name}.png` });
		await plan.getByLabel(/Turn it off when publishing/).click();
		await plan.getByRole('button', { name: 'Publish' }).click();
		await expect.poll(() => sent).toEqual({ turnOff: ['old-site'] });
	});
}

// /infra sums up every kind, grouped as in the menu, and each card opens
// its list; each list has its own address, picked from the grouped menu
// (a list to choose from on a phone); older ?tab= links go to the list.
test("the overview, the lists' addresses and the grouped menu", async ({ page, isMobile }) => {
	await page.goto('/infra?tab=secret');
	await expect(page).toHaveURL(/\/infra\/secret$/);
	await page.goto('/infra');
	await expect(page).toHaveURL(/\/infra$/);
	await expect(page.getByRole('heading', { name: 'Networking' })).toBeVisible();
	await page.getByRole('link', { name: 'Open Configs' }).click();
	await expect(page).toHaveURL(/\/infra\/config$/);
	await expect(page.getByRole('button', { name: 'New config' })).toBeVisible();
	if (isMobile) {
		await page.getByRole('combobox', { name: 'Choose what to see' }).click();
		await page.getByRole('option', { name: 'Volumes' }).click();
	} else {
		const nav = page.getByRole('navigation', { name: 'Infrastructure' });
		await expect(nav.getByText('Storage and settings')).toBeVisible();
		await nav.getByRole('link', { name: 'Volumes' }).click();
	}
	await expect(page).toHaveURL(/\/infra\/volume$/);
	await expect(page.getByRole('button', { name: 'New volume' })).toBeVisible();
	await page.goto('/infra/nothing');
	await expect(page).toHaveURL(/\/infra$/);
	await noSidewaysScroll(page);
});

// Save sends only what was changed in the window: a change made elsewhere
// while it was open (another person, capi) is kept.
test('editing keeps a change made elsewhere meanwhile', async ({ page }) => {
	const H = { 'X-Requested-With': 'capivaraflow' };
	const ws = await workspace(page);
	const name = `cfg-race-${Date.now() % 100000}`;
	const base = `/api/v1/workspaces/${ws}/infra/config`;
	expect((await page.request.post(base, { headers: H, data: { kind: 'config', name, data: { A: '1' } } })).ok()).toBeTruthy();
	await page.goto(`/infra/config/${name}`);
	await page.getByRole('button', { name: 'Edit' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByLabel('Keys and values: Value 1')).toHaveValue('1');

	// Someone else adds a key while the window is open.
	expect((await page.request.patch(`${base}/${name}`, { headers: H, data: { data: { A: '1', B: '2' } } })).ok()).toBeTruthy();

	await dialog.getByLabel('Keys and values: Value 1').fill('9');
	await dialog.getByRole('button', { name: 'Review changes' }).click();
	await expect(dialog.getByRole('cell', { name: 'Keys and values › A' })).toBeVisible();
	await expect(dialog.getByRole('cell', { name: 'Keys and values › B' })).toBeHidden();
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog).toBeHidden();

	const got = await (await page.request.get(`${base}/${name}`, { headers: H })).json();
	expect(got.data).toEqual({ A: '9', B: '2' });
	await page.request.delete(`${base}/${name}`, { headers: H });
});

// A new addresses list starts empty: an example address left in the form
// would be let in by the firewall that uses the list.
test('a new addresses list has no address filled in', async ({ page }) => {
	await page.goto('/infra/addresses');
	await page.getByRole('button', { name: 'New addresses list' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByLabel('Name', { exact: true })).toBeVisible();
	await expect(dialog.getByLabel('Addresses and ranges 1')).toHaveCount(0);
	await dialog.getByRole('tab', { name: 'YAML' }).click();
	await expect(dialog.locator('.cm-content')).not.toContainText('203.0.113.7');
	await noSidewaysScroll(page);
});

// Each card of the overview reads down one edge: the name, how many there
// are and what the kind is, beside the icon.
test('the cards of the overview line up', async ({ page }) => {
	await page.goto('/infra');
	const cards = page.locator('a[data-kind]').filter({ has: page.getByTestId('infra-count') });
	await expect(cards.first()).toBeVisible();
	for (const card of await cards.all()) {
		const [icon, name, count, help] = await Promise.all(
			[card.locator('svg').first(), card.locator('.font-medium').first(), card.getByTestId('infra-count'), card.locator('p')].map(
				async (l) => (await l.boundingBox())!
			)
		);
		expect(Math.abs(count.x - name.x)).toBeLessThan(1);
		expect(Math.abs(help.x - name.x)).toBeLessThan(1);
		expect(icon.x + icon.width).toBeLessThan(name.x);
		expect(Math.abs(icon.y + icon.height / 2 - (name.y + name.height / 2)), 'the icon is level with the name').toBeLessThan(1.5);
	}
});
