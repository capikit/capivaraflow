import type { Page } from '@playwright/test';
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
	const name = `${test.info().project.name}${Date.now() % 100000}.example.org`;
	await page.goto('/infra/domain');
	await page.getByRole('button', { name: 'New domain' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Domain', { exact: true }).fill(name);
	await dialog.getByRole('button', { name: 'Review changes' }).click();
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(dialog).toBeHidden();

	await page.getByRole('link', { name, exact: true }).locator('visible=true').click();
	await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
	// It leads nowhere yet: the page says so, and its button opens the form.
	const trouble = page.getByTestId('trouble');
	await expect(trouble).toContainText('Nobody said where the domain leads', { ignoreCase: true });
	await trouble.getByRole('button', { name: 'say where the domain leads' }).click();
	await expect(dialog.getByText('Goes to', { exact: true })).toBeVisible();
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await noSidewaysScroll(page);

	await page.getByRole('button', { name: `Actions for ${name}` }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/infra\/domain$/);
});

// A domain leads somewhere or sends its visitors to another one: writing one
// takes the place of the other, here and in the review of an edit.
for (const mode of ['light', 'dark'] as const) {
	test(`a domain sends its visitors to another one (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const project = test.info().project.name;
		const shot = async (what: string) => {
			if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/domain-${what}-${project}-${mode}.png` });
		};
		const plain = `${project}-${mode}${Date.now() % 100000}.example.org`;
		const name = `www.${plain}`;
		await page.goto('/infra/domain');
		await page.getByRole('button', { name: 'New domain' }).click();
		const dialog = page.getByRole('dialog');
		await dialog.getByLabel('Domain', { exact: true }).fill(name);
		await dialog.getByLabel('Redirect to').fill(plain);
		await shot('redirect-form');
		await noSidewaysScroll(page);
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(dialog).toBeHidden();

		await page.goto(`/infra/domain/${name}`);
		await expect(page.getByRole('tabpanel', { name: 'Details' })).toContainText(plain);
		await shot('redirect-page');
		await noSidewaysScroll(page);

		// Leading somewhere instead: the review says that it no longer sends on.
		await page.getByRole('button', { name: 'Edit', exact: true }).click();
		await expect(dialog.getByLabel('Redirect to')).toHaveValue(plain);
		await dialog.getByRole('tab', { name: 'YAML' }).click();
		await expect(dialog.locator('.cm-content')).toContainText(`redirect: ${plain}`);
		await dialog.getByRole('tab', { name: 'General' }).click();
		await dialog.getByLabel('Goes to').click();
		await page.getByRole('option', { name: 'Nowhere yet' }).click();
		await expect(dialog.getByLabel('Redirect to')).toHaveValue(plain);
		await dialog.getByLabel('Redirect to').fill('');
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog.getByRole('cell', { name: 'Redirect to' })).toBeVisible();
		await dialog.getByRole('button', { name: 'Save' }).click();
		await expect(dialog).toBeHidden();
		await expect(page.getByTestId('trouble')).toContainText('Nobody said where the domain leads', { ignoreCase: true });
		const ws = await workspace(page);
		await page.request.delete(`/api/v1/workspaces/${ws}/infra/domain/${name}`, { headers: { 'X-Requested-With': 'capivaraflow' } });
	});
}

// The panel's own address is a domain of the System workspace: only there
// its form offers the panel.
test('a domain of the System workspace may lead to the panel', async ({ page }) => {
	const all = await (await page.request.get('/api/v1/workspaces', { headers: { 'X-Requested-With': 'capivaraflow' } })).json();
	const system = (all.items ?? all).find((w: { system?: boolean }) => w.system);
	const open = async () => {
		await page.goto('/infra/domain');
		await page.getByRole('button', { name: 'New domain' }).click();
		await page.getByRole('dialog').getByLabel('Goes to').click();
		await expect(page.getByRole('option', { name: 'Nowhere yet' })).toBeVisible();
	};
	await open();
	await expect(page.getByRole('option', { name: /^The panel/ })).toHaveCount(0);
	await page.addInitScript((id) => localStorage.setItem('capivaraflow.ws', id), system.id);
	await open();
	await expect(page.getByRole('option', { name: /^The panel/ })).toBeVisible();
	if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/domain-panel-${test.info().project.name}.png` });
	await page.getByRole('option', { name: /^The panel/ }).click();
	await expect(page.getByRole('dialog').getByLabel('Goes to')).toContainText('The panel');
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
		await expect(nav.getByText('Day to day')).toBeVisible();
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

// This server runs no containers: the ones below are answers made up in the
// shape the API gives, so that the pages about them are used all the same.
const container = (name: string, state: string, more: object = {}) => ({
	kind: 'container',
	name,
	image: 'site:1',
	copies: 1,
	port: 8080,
	...more,
	status: { state, summary: state === 'ready' ? '1/1 ready' : '0/1 ready', details: { ready: state === 'ready' ? 1 : 0, desired: 1, replicas: [{ id: `${name}-id`, name: `${name}-a1b2c`, state: 'running', ready: state === 'ready', exitCode: 0 }] } }
});
const shot = async (page: Page, name: string) => {
	if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/${name}-${test.info().project.name}.png` });
};

// The page of a container follows the path to it, says the cause and has a
// button for what solves it: turning on another one, or giving it memory.
for (const mode of ['light', 'dark'] as const) {
	test(`a container's page says what is wrong and solves it (${mode})`, async ({ page }) => {
		await theme(page, mode);
		let solved = false;
		const sent: string[] = [];
		await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: container('shop', solved ? 'ready' : 'failed') }));
		await page.route('**/api/**/infra/container/shop/actions/why', (r) =>
			r.fulfill({
				json: solved
					? { kind: 'container', name: 'shop', works: true, path: [{ what: 'copies', state: 'ok', code: 'copies', args: { name: 'shop', ready: '1', desired: '1' }, text: 'shop: 1 of 1' }] }
					: {
							kind: 'container',
							name: 'shop',
							works: false,
							path: [
								{ what: 'domain', state: 'ok', code: 'made.up', text: 'shop.example.com' },
								{ what: 'https', state: 'ok', code: 'made.up', text: 'certificate valid' },
								{ what: 'copies', state: 'failed', code: 'made.up', text: 'shop: 0 of 1' }
							],
							reason: { code: 'made.up', text: 'the program ended (code 1)' },
							cause: { code: 'made.up', text: 'the container db, which it uses, is turned off' },
							solve: { code: 'why.unknown', text: 'turn db on', command: 'capi container start db', kind: 'container', name: 'db', action: 'start' },
							lines: ['connecting to db:5432', 'connection refused']
						}
			})
		);
		await page.route('**/api/**/infra/container/db/actions/start', (r) => {
			sent.push('start db');
			solved = true;
			return r.fulfill({ json: { message: 'container/db turned on' } });
		});
		await page.goto('/infra/container/shop');
		const why = page.getByTestId('why');
		await expect(why.locator('[data-stop]')).toHaveCount(3);
		await expect(why.locator('[data-stop=copies]')).toHaveAttribute('data-state', 'failed');
		const trouble = page.getByTestId('trouble');
		await expect(trouble).toContainText('which it uses, is turned off');
		await expect(trouble).toContainText('connection refused');
		await expect(trouble).toContainText('capi container start db');
		await expect(page.getByText('shop-a1b2c')).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, `why-${mode}`);
		await trouble.getByRole('button', { name: 'turn db on' }).click();
		await expect(trouble).toBeHidden();
		expect(sent).toEqual(['start db']);
	});
}

// While a new version is in trouble, visitors get the one before: the page says
// that it works, and what is wrong with the new one, with what solves it.
for (const mode of ['light', 'dark'] as const) {
	test(`a container's page tells a new version in trouble from the one that answers (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const status = { state: 'progressing', reason: 'Updating', summary: '0/1 ready, 1 of the version before', message: 'copy shop-b2 stopped (exit code 1)', details: { ready: 0, desired: 1, replicas: [{ id: 'a', name: 'shop-a1', state: 'running', ready: true, exitCode: 0 }, { id: 'b', name: 'shop-b2', state: 'exited', ready: false, exitCode: 1 }] } };
		await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: { ...container('shop', 'ready'), status } }));
		await page.route('**/api/**/infra/container/shop/actions/why', (r) =>
			r.fulfill({
				json: {
					kind: 'container',
					name: 'shop',
					works: true,
					path: [
						{ what: 'domain', state: 'ok', code: 'made.up', text: 'shop.example.com' },
						{ what: 'copies', state: 'ok', code: 'copies.before', args: { name: 'shop' }, text: 'shop: the version before answers until the new one works' }
					],
					reason: { code: 'reason.ended', args: { code: '1', line: 'no answer from db:5432' }, text: 'the program ended (exit code 1): no answer from db:5432' },
					cause: { code: 'cause.needs.off', args: { name: 'db' }, text: 'the container db, which it uses, is turned off' },
					solve: { code: 'solve.start', args: { name: 'db' }, text: 'turn db on', command: 'capi container start db', kind: 'container', name: 'db', action: 'start' },
					lines: ['connecting to db:5432', 'no answer from db:5432']
				}
			})
		);
		await page.goto('/infra/container/shop');
		const copies = page.getByTestId('why').locator('[data-stop=copies]');
		await expect(copies).toHaveAttribute('data-state', 'ok');
		await expect(copies).toContainText('the version before answers');
		const trouble = page.getByTestId('trouble');
		await expect(trouble).toContainText('The new version does not work yet. The one before goes on answering.');
		await expect(trouble).toContainText('which it uses, is turned off', { ignoreCase: true });
		await expect(trouble).toContainText('no answer from db:5432');
		await expect(trouble.getByRole('button', { name: 'turn db on' })).toBeVisible();
		// Said once: what is wrong took the place of the state's own message.
		await expect(page.getByRole('main').getByText('Updating', { exact: true })).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, `new-version-${mode}`);
	});
}

// An update that was undone does not make the version that works look broken:
// its page says that it works, and apart from that what was refused and why.
for (const mode of ['light', 'dark'] as const) {
	test(`a container's page tells a refused version from the one that works (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const path = [
			{ what: 'domain', state: 'ok', code: 'made.up', text: 'shop.example.com' },
			{ what: 'copies', state: 'ok', code: 'copies', args: { name: 'shop', ready: '1', desired: '1' }, text: 'shop: 1 of 1' }
		];
		const refused = {
			version: 5,
			reason: { code: 'reason.ended', args: { code: '1', line: 'no such table: orders' }, text: 'the program ended (exit code 1): no such table: orders' },
			lines: ['starting', 'reading /srv/app/a-very-long-name-that-does-not-break-anywhere-at-all/settings.production.json', 'no such table: orders'],
			back: 4,
			now: 6
		};
		await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: container('shop', 'ready') }));
		await page.route('**/api/**/infra/container/shop/actions/why', (r) => r.fulfill({ json: { kind: 'container', name: 'shop', works: true, path, refused } }));
		await page.goto('/infra/container/shop');
		await expect(page.getByTestId('why').locator('[data-stop=copies]')).toHaveAttribute('data-state', 'ok');
		await expect(page.getByTestId('trouble')).toHaveCount(0);
		const note = page.getByTestId('refused');
		await expect(note).toContainText('Version 5 was refused');
		await expect(note).toContainText('The program ended (exit code 1): no such table: orders', { ignoreCase: true });
		await expect(note).toContainText('starting');
		await expect(note).toContainText('Version 4 is back in its place, as version 6, and works.');
		await noSidewaysScroll(page);
		await shot(page, `refused-${mode}`);
	});
}

for (const mode of ['light', 'dark']) {
	test(`a container whose image was never built here offers to build it (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const image = 'local/shop:latest';
		await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: container('shop', 'failed', { image }) }));
		await page.route('**/api/**/infra/container/shop/actions/why', (r) =>
			r.fulfill({
				json: {
					kind: 'container',
					name: 'shop',
					works: false,
					path: [{ what: 'copies', state: 'failed', code: 'copies', args: { name: 'shop', ready: '0', desired: '1' }, text: 'shop: 0 of 1' }],
					reason: { code: 'reason.other', args: { text: `image ${image} is built on the server, not pulled, and this server does not have it` }, text: 'made up' },
					cause: { code: 'cause.image.built', args: { image }, text: 'made up' },
					solve: { code: 'solve.build', args: { name: 'shop' }, text: 'made up', command: 'capi infra build run shop', kind: 'build', name: 'shop', action: 'run' }
				}
			})
		);
		let built = false;
		await page.route('**/api/**/infra/build/shop/actions/run', (r) => {
			built = true;
			return r.fulfill({ json: { message: 'build/shop started' } });
		});
		await page.goto('/infra/container/shop');
		const trouble = page.getByTestId('trouble');
		await expect(trouble).toContainText('the image local/shop:latest was never built on this server, or was removed from it', { ignoreCase: true });
		await expect(trouble).toContainText('capi infra build run shop');
		await noSidewaysScroll(page);
		await shot(page, `never-built-${mode}`);
		await trouble.getByRole('button', { name: 'build the image shop again' }).click();
		await expect.poll(() => built).toBe(true);
	});
}

for (const mode of ['light', 'dark'] as const) {
	test(`deleting a build says what happens to its image (${mode})`, async ({ page }) => {
		await theme(page, mode);
		let deleted = false;
		await page.route('**/api/**/infra/build/shop', (r) => {
			if (r.request().method() === 'DELETE') {
				deleted = true;
				return r.fulfill({ json: { kind: 'build', name: 'shop', action: 'deleted' } });
			}
			return r.fulfill({ json: { kind: 'build', name: 'shop', dockerfile: 'FROM alpine:3', status: { state: 'ready', summary: 'built local/shop:latest' } } });
		});
		await page.goto('/infra/build/shop');
		await page.getByRole('button', { name: 'Actions for shop' }).click();
		await page.getByRole('menuitem', { name: 'Delete' }).click();
		const ask = page.getByRole('alertdialog');
		await expect(ask).toContainText('The image it made goes too, unless a container, a job or another build uses it.');
		await noSidewaysScroll(page);
		await shot(page, `delete-build-${mode}`);
		await ask.getByRole('button', { name: 'Delete' }).click();
		await expect.poll(() => deleted).toBe(true);
	});
}

test('what solves a container can be a field: its button saves it', async ({ page }) => {
	let sent: unknown;
	await page.route('**/api/**/infra/container/hog', (r) => {
		if (r.request().method() === 'PATCH') {
			sent = r.request().postDataJSON();
			return r.fulfill({ json: { kind: 'container', name: 'hog', action: 'updated' } });
		}
		return r.fulfill({ json: container('hog', 'failed', { memoryMb: 32 }) });
	});
	await page.route('**/api/**/infra/container/hog/actions/why', (r) =>
		r.fulfill({ json: { kind: 'container', name: 'hog', works: false, path: [], cause: { code: 'made.up', text: 'it needs more memory' }, solve: { code: 'why.unknown', text: 'give it 64 MB', kind: 'container', name: 'hog', set: { memoryMb: 64 } } } })
	);
	await page.goto('/infra/container/hog');
	await page.getByRole('button', { name: 'give it 64 MB' }).click();
	await expect.poll(() => sent).toEqual({ kind: 'container', name: 'hog', memoryMb: 64 });
});

test('deleting a container says which domains lead to it', async ({ page }) => {
	await page.route('**/api/**/infra/container/shop?dryRun=1', (r) => r.fulfill({ json: { kind: 'container', name: 'shop', action: 'deleted', domains: ['shop.example.com'] } }));
	await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: container('shop', 'ready') }));
	await page.route('**/api/**/infra/container/shop/actions/why', (r) => r.fulfill({ json: { kind: 'container', name: 'shop', works: true, path: [] } }));
	await page.goto('/infra/container/shop');
	await page.getByRole('button', { name: 'Actions for shop' }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	const ask = page.getByRole('alertdialog');
	await expect(ask).toContainText('shop.example.com');
	await noSidewaysScroll(page);
	await ask.getByRole('button', { name: 'Cancel' }).click();
	await expect(ask).toBeHidden();
});

// A container starts from an image or from a template: choosing one asks
// only what it needs, and the review shows what the template writes.
const templates = [
	{ template: 'postgres', title: 'PostgreSQL', brand: 'postgres', help: 'a database', versions: ['17', '16'], container: { image: 'postgres:17', port: 5432, login: { type: 'postgres' } } },
	{ template: 'blog', title: 'Blog', help: 'a site that keeps its posts in a database', versions: ['2'], container: { image: 'blog:2', port: 80 }, with: { database: { label: 'Database', help: 'its database', login: ['postgres'] } } }
];
for (const mode of ['light', 'dark'] as const) {
	test(`a container is made from a template (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const sent: unknown[] = [];
		await page.route('**/api/**/infra/container/actions/templates', (r) => r.fulfill({ json: templates }));
		await page.route(/\/infra\/container(\?.*)?$/, (r) => {
			if (r.request().resourceType() === 'document') return r.fallback();
			if (r.request().method() !== 'POST') return r.fulfill({ json: [{ ...container('db', 'ready'), login: { type: 'postgres' } }] });
			sent.push(r.request().postDataJSON());
			return r.fulfill({ json: { kind: 'container', name: 'news', action: 'created', filled: [{ what: 'image', value: 'blog:2' }, { what: 'port', value: '80' }] } });
		});
		await page.goto('/infra/container');
		await page.getByRole('button', { name: 'New container' }).click();
		const dialog = page.getByRole('dialog');
		await dialog.getByLabel('Name', { exact: true }).fill('news');
		await dialog.getByText('Blog', { exact: true }).click();
		await dialog.getByRole('combobox', { name: 'Database' }).click();
		await page.getByRole('option', { name: 'db' }).click();
		await noSidewaysScroll(page);
		await shot(page, `template-${mode}`);
		await dialog.getByRole('button', { name: 'Review changes' }).click();
		await expect(dialog).toContainText('news will be created.');
		await expect(dialog).toContainText('blog:2');
		expect(sent.at(-1)).toMatchObject({ kind: 'container', name: 'news', template: 'blog', with: { database: 'db' } });
	});
}

// The Container step has the same form, which writes the step's YAML.
test('a container step is filled in with the form', async ({ page }) => {
	await page.route('**/api/**/infra/container/actions/templates', (r) => r.fulfill({ json: templates }));
	const id = await createWorkflow(page, `Step form ${Date.now() % 100000}`, [
		{ id: 't', type: 'trigger.manual', name: 'Start', position: { x: 0, y: 0 }, params: {} },
		{ id: 'c', type: 'infra.container', name: 'Shop', position: { x: 0, y: 160 }, params: { resource: 'name: shop\nimage: shop:1\n' } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByText('Shop', { exact: true }).last().dblclick();
	await page.getByRole('button', { name: 'Fill in with a form' }).click();
	const form = page.getByRole('dialog').last();
	await expect(form.getByLabel('Name', { exact: true })).toHaveValue('shop');
	await form.getByLabel('Image', { exact: true }).fill('shop:2');
	await noSidewaysScroll(page);
	await form.getByRole('button', { name: 'Use in the step' }).click();
	await expect(page.locator('.cm-content').first()).toContainText('image: shop:2');
});

// What programs write: a job's runs are chosen in the window, a container's
// copies are told apart, and what goes to the error stream stands out.
const ndjson = (lines: object[]) => ({ contentType: 'application/x-ndjson', body: lines.map((l) => JSON.stringify(l) + '\n').join('') });
const ago = (minutes: number) => new Date(Date.now() - minutes * 60000).toISOString();
for (const mode of ['light', 'dark'] as const) {
	test(`the output of a job's runs and of a container's copies (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const job = { kind: 'job', name: 'nightly', image: 'copy:1', schedule: '0 3 * * *', status: { state: 'progressing', summary: '1 running' } };
		const runs = [
			{ id: 'run-2', status: 'running', startedAt: ago(1) },
			{ id: 'run-1', status: 'error', startedAt: ago(1440) }
		];
		let ran = false;
		await page.route('**/api/**/infra/job/nightly', (r) => r.fulfill({ json: job }));
		await page.route('**/api/**/infra/job/nightly/actions/runs', (r) => r.fulfill({ json: ran ? runs : [] }));
		await page.route('**/api/**/infra/job/nightly/logs?*', (r) => {
			const old = new URL(r.request().url()).searchParams.get('run') === 'run-1';
			return r.fulfill(
				old
					? ndjson([{ text: 'copying the orders' }, { text: 'the disk is full' }])
					: ndjson([
							{ time: ago(1), stream: 'stdout', text: 'copying the orders' },
							{ time: ago(0), stream: 'stderr', text: 'slow: 3 orders a second' }
						])
			);
		});
		await page.goto('/infra/job/nightly');
		const button = page.getByRole('button', { name: 'Logs', exact: true });
		await button.click();
		const dialog = page.getByRole('dialog');
		await expect(dialog).toContainText('This job has not run yet.');
		await dialog.getByRole('button', { name: 'Close' }).click();

		ran = true;
		await button.click();
		await expect(dialog.getByText('copying the orders')).toBeVisible();
		await expect(dialog.getByText('slow: 3 orders a second')).toHaveAttribute('data-s', 'stderr');
		await expect(dialog.locator('time')).toHaveCount(2);
		const which = dialog.getByRole('combobox', { name: 'Which run' });
		// (The window grows into place as it opens.)
		if (isMobile) await expect.poll(async () => (await which.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await noSidewaysScroll(page);
		await shot(page, `logs-job-${mode}`);
		await which.click();
		await page.getByRole('option', { name: /Failed/ }).click();
		await expect(dialog.getByText('the disk is full')).toBeVisible();
		await dialog.getByRole('button', { name: 'Close' }).click();

		// A run going on is stopped by its name, not turned off.
		await page.getByRole('button', { name: 'Actions for nightly' }).click();
		await expect(page.getByRole('menuitem', { name: 'Stop the run' })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: 'Turn off' })).toHaveCount(0);
		await page.keyboard.press('Escape');

		await page.route('**/api/**/infra/container/shop', (r) => r.fulfill({ json: container('shop', 'ready', { copies: 2 }) }));
		await page.route('**/api/**/infra/container/shop/actions/why', (r) => r.fulfill({ json: { kind: 'container', name: 'shop', works: true, path: [] } }));
		await page.route('**/api/**/infra/container/shop/logs?*', (r) =>
			r.fulfill(
				ndjson([
					{ copy: 'shop-a1b2c', time: ago(3), stream: 'stdout', text: 'listening on 8080' },
					{ copy: 'shop-d3e4f', time: ago(2), stream: 'stderr', text: 'the table orders is locked, trying again in a moment' }
				])
			)
		);
		await page.goto('/infra/container/shop');
		await button.click();
		await expect(dialog.getByText('shop-d3e4f')).toBeVisible();
		await expect(dialog.getByText('the table orders is locked')).toHaveAttribute('data-s', 'stderr');
		await noSidewaysScroll(page);
		await shot(page, `logs-copies-${mode}`);
	});

	test(`a firewall's page counts its visits, and a secret's names its keys (${mode})`, async ({ page }) => {
		await theme(page, mode);
		const wide = 'https://this-is-a-very-long-name-of-a-shop.example.com/admin';
		await page.route('**/api/**/infra/firewall/staff', (r) =>
			r.fulfill({
				json: {
					kind: 'firewall',
					name: 'staff',
					mode: 'observe',
					allow: ['office'],
					status: {
						state: 'idle',
						reason: 'Observing',
						summary: 'observes everything that comes in (refuses nothing); refused 0, would refuse 2',
						message: 'latest: …',
						details: {
							passed: 1204,
							refused: 0,
							wouldRefuse: 2,
							last: [
								{ at: ago(5), route: wide, address: '203.0.113.7', why: 'its address is not allowed', observed: true },
								{ at: ago(50), route: 'shop.example.com', address: '2001:db8::7', why: 'it did not come through proxy', observed: true }
							]
						}
					}
				}
			})
		);
		await page.goto('/infra/firewall/staff');
		const counts = page.getByRole('region', { name: 'Since the server started' });
		await expect(counts).toContainText('1204');
		await expect(counts).toContainText('Would refuse');
		await expect(counts.getByText('203.0.113.7')).toBeVisible();
		await expect(page.getByText('Only watching: it refuses nothing')).toHaveCount(1);
		await expect(page.getByText('latest:')).toHaveCount(0); // it is the first of the list
		await expect(counts.getByText('its address is not allowed (let in: it only watches)')).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, `firewall-counts-${mode}`);

		const refused = { passed: 9, refused: 3, wouldRefuse: 0, last: [{ at: ago(5), route: wide, address: '203.0.113.7', why: 'its address is denied' }] };
		await page.route('**/api/**/infra/firewall', (r) =>
			r.fulfill({ json: [{ kind: 'firewall', name: 'staff', status: { state: 'ready', summary: 'guards everything that comes in', message: 'latest: …', details: refused } }] })
		);
		await page.goto('/infra/firewall');
		const line = page.getByText('Refused since the server started: 3').filter({ visible: true });
		await line.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot(page, `firewall-list-${mode}`);

		const name = `keys-${mode}-${test.info().project.name}-${Date.now() % 100000}`;
		const r = await page.request.post(`/api/v1/workspaces/${await workspace(page)}/infra/secret`, {
			headers: { 'X-Requested-With': 'capivaraflow' },
			data: { name, data: { DB_PASSWORD: 'made-up', api_token: 'made-up' } }
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		await page.goto(`/infra/secret/${name}`);
		await expect(page.getByText('DB_PASSWORD', { exact: true })).toBeVisible();
		await expect(page.getByText('api_token', { exact: true })).toBeVisible();
		await expect(page.getByText('made-up')).toHaveCount(0);
		await noSidewaysScroll(page);
		await shot(page, `secret-keys-${mode}`);
	});

	test(`who came in through a published port (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		let asked: unknown;
		await page.route('**/api/**/infra/container/db', (r) => r.fulfill({ json: container('db', 'ready', { port: 5432, publish: '30432:5432' }) }));
		await page.route('**/api/**/infra/container/db/actions/why', (r) => r.fulfill({ json: { kind: 'container', name: 'db', works: true, path: [] } }));
		await page.route('**/api/**/infra/container/db/actions/visits', (r) => {
			asked = r.request().postDataJSON();
			return r.fulfill({
				json: [
					{ id: 'b', at: ago(2), method: 'TCP', host: '', path: 'tcp:30432', status: 403, durationMs: 0, bytes: 0, ip: '203.0.113.7', tls: false },
					{ id: 'a', at: ago(9), method: 'TCP', host: '', path: 'tcp:30432', status: 200, durationMs: 5300, bytes: 20480, ip: '198.51.100.4', tls: false, service: 'db' }
				]
			});
		});
		await page.goto('/infra/container/db');
		await page.getByRole('tab', { name: 'Access' }).click();
		const panel = page.getByRole('tabpanel');
		await expect(panel.getByText('203.0.113.7').filter({ visible: true })).toBeVisible();
		await expect(panel.getByText('Last 24 hours')).toHaveCount(0); // that is a domain's
		await noSidewaysScroll(page);
		await shot(page, `port-visits-${mode}`);
		const answer = panel.getByRole('combobox', { name: 'Answer' });
		if (isMobile) expect((await answer.boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await answer.click();
		await page.getByRole('option', { name: '4xx' }).click();
		await expect.poll(() => asked).toEqual({ args: { limit: 200, status: '4xx' } });
	});
}

// A container goes back by itself when an update fails: its switch says so
// without having been touched, and only turning it off is written.
test('a switch shows what the server does when it is left alone', async ({ page }) => {
	const name = `sw-${test.info().project.name}-${Date.now() % 100000}`;
	await page.goto('/infra/container');
	await page.getByRole('button', { name: 'New container' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Name', { exact: true }).fill(name);
	await dialog.getByLabel('Image', { exact: true }).fill('site:1');
	await dialog.getByRole('tab', { name: 'Updates' }).click();
	const back = dialog.getByRole('switch', { name: 'Go back when an update fails' });
	await expect(back).toBeChecked();
	await back.click();
	await expect(back).not.toBeChecked();
	const yaml = dialog.locator('.cm-content');
	await dialog.getByRole('tab', { name: 'YAML' }).click();
	await expect(yaml).toContainText('autoRollback: false');
	await dialog.getByRole('tab', { name: 'Updates' }).click();
	await back.click();
	await dialog.getByRole('tab', { name: 'YAML' }).click();
	await expect(yaml).not.toContainText('autoRollback');
});

// What the server says in a few English words is in the reader's language,
// and so is the X that closes a window.
test('the infrastructure screens speak Portuguese to who reads it', async ({ page }) => {
	await page.addInitScript(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
	const job = (name: string, summary: string) => ({ kind: 'job', name, status: { state: 'idle', summary } });
	await page.route('**/api/**/infra/job', (r) =>
		r.fulfill({ json: [job('nightly', 'last run: success'), job('report', 'never ran'), job('held', 'last run: error (paused)')] })
	);
	await page.goto('/infra/job');
	for (const said of ['Última execução: sucesso', 'Ainda não rodou', 'Última execução: falhou (pausado)']) {
		await page.getByText(said, { exact: true }).filter({ visible: true }).scrollIntoViewIfNeeded();
	}
	await noSidewaysScroll(page);
	await shot(page, 'jobs-portuguese');
	const ready = (kind: string, name: string, summary: string) =>
		page.route(`**/api/**/infra/${kind}`, (r) => r.fulfill({ json: [{ kind, name, status: { state: 'ready', summary } }] }));
	await ready('network', 'default', '10.89.1.0/24, 2 using it');
	await ready('firewall', 'office-only', 'guards shop.localhost');
	await ready('service', 'shop', 'shop:80 (2 ready)');
	for (const [kind, said] of [['network', '10.89.1.0/24, 2 usando'], ['firewall', 'Protege shop.localhost'], ['service', 'shop:80 (2 no ar)']]) {
		await page.goto(`/infra/${kind}`);
		await expect(page.getByText(said, { exact: true }).filter({ visible: true })).toBeVisible();
	}
	await page.goto('/infra/job');
	await page.getByRole('button', { name: 'Novo job' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('button', { name: 'Fechar' }).click();
	await expect(dialog).toHaveCount(0);
});

// One project or all of them: the lists and the counts follow the choice at
// the top, and what is made goes into it.
test('the infrastructure follows the chosen project', async ({ page }) => {
	const H = { 'X-Requested-With': 'capivaraflow' };
	const ws = await workspace(page);
	const api = `/api/v1/workspaces/${ws}`;
	const tag = Date.now().toString(36);
	const project = `Shop ${tag}`;
	const made = await page.request.post(`${api}/projects`, { headers: H, data: { name: project } });
	const { id } = await made.json();
	const configs = `${api}/infra/config`;
	for (const c of [{ name: `menu-${tag}`, project }, { name: `loose-${tag}` }])
		expect((await page.request.post(configs, { headers: H, data: { kind: 'config', data: { A: '1' }, ...c } })).ok()).toBeTruthy();
	try {
		await page.goto('/infra/config');
		await expect(page.getByRole('link', { name: `loose-${tag}` }).locator('visible=true')).toBeVisible();
		await page.goto(`/infra/config?project=${id}`);
		await expect(page.getByRole('link', { name: `menu-${tag}` }).locator('visible=true')).toBeVisible();
		await expect(page.getByRole('link', { name: `loose-${tag}` })).toHaveCount(0);
		// The choice stays from one list to the next.
		await page.goto('/infra/volume');
		await expect(page.getByText(`Nothing in ${project} here yet.`)).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`project=${id}`));
		await page.goto('/infra');
		await expect(page.locator('a[data-kind=config]').getByTestId('infra-count')).toHaveText('1');
		await page.goto('/infra/config');
		await page.getByRole('button', { name: 'New config' }).click();
		await expect(page.getByRole('dialog').getByRole('combobox', { name: 'Project' })).toContainText(project);
	} finally {
		await page.evaluate((k) => localStorage.removeItem(k), `capivaraflow.project.${ws}`);
		for (const n of [`menu-${tag}`, `loose-${tag}`]) await page.request.delete(`${configs}/${n}`, { headers: H });
		await page.request.delete(`${api}/projects/${id}`, { headers: H });
	}
});
