import { test, expect, workspace, noSidewaysScroll, theme, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

type Step = { id: string; type: string; name: string; params?: object; position?: { x: number; y: number } };

/** Steps in a row unless they say their place, each joined to the next. */
async function flow(page: Page, name: string, steps: Step[]): Promise<string> {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
		headers: H,
		data: {
			name,
			graph: {
				nodes: steps.map((s, i) => ({ params: {}, position: { x: i * 380, y: 0 }, ...s })),
				edges: steps.slice(1).map((s, i) => ({ id: `e${i}`, source: steps[i].id, sourcePort: 'main', target: s.id, targetPort: 'main' }))
			}
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	return (await r.json()).id;
}

const form = (path: string): Step => ({
	id: 'ask',
	type: 'trigger.form',
	name: 'Ask',
	params: { path, title: 'Quotes', fields: [{ name: 'who', label: 'Who are you?', type: 'text', required: true }] }
});
const set = (id: string, name: string, value = '{{ $json.who }}'): Step => ({
	id,
	type: 'core.set',
	name,
	params: { fields: [{ name: 'said', value }] }
});

const step = (page: Page, isMobile: boolean | undefined, name: string) =>
	isMobile ? page.getByRole('listitem').filter({ hasText: name }) : page.locator('.svelte-flow__node').filter({ hasText: name });

/** Opens a step and answers its panel. */
async function openStep(page: Page, isMobile: boolean | undefined, name: string) {
	if (isMobile) await step(page, isMobile, name).getByRole('button').first().click();
	else await step(page, isMobile, name).getByText(name, { exact: true }).dblclick();
	const panel = page.getByRole('complementary', { name, exact: true });
	await expect(panel.getByRole('textbox', { name: 'Rename' })).toHaveValue(name);
	return panel;
}

/** How each run of a workflow began and whose name it had, the latest first. */
async function begun(page: Page, id: string): Promise<string[]> {
	const ws = await workspace(page);
	const read = async (p: string) => (await page.request.get(`/api/v1/workspaces/${ws}/executions${p}`, { headers: H })).json();
	const out: string[] = [];
	for (const { id: run } of await read(`?workflowId=${id}`)) {
		const { mode, check, triggerData } = await read(`/${run}`);
		out.push(`${check ? 'check' : mode} ${triggerData?.who ?? triggerData?.body?.name}`);
	}
	return out;
}

for (const mode of ['light', 'dark'] as const) {
	const shot = async (page: Page, isMobile: boolean | undefined, what: string) => {
		if (!shots) return;
		await page.waitForTimeout(500); // whatever slides or fades in has arrived
		await page.screenshot({ path: `${shots}/${what}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
	};

	// The first step of a form said only the end of its address, and testing
	// the workflow went on with an empty answer.
	test(`a form gives its address and is tested by filling it in (${mode})`, async ({ page, isMobile, context }) => {
		await theme(page, mode);
		const path = `quotes-${mode}-${Date.now()}`;
		const id = await flow(page, `Quotes ${mode}`, [form(path), set('say', 'Say it')]);
		await page.goto(`/workflow/${id}`);
		await expect(page.getByText('This workflow only runs on its own once published.')).toBeVisible();

		const asks = await openStep(page, isMobile, 'Ask');
		await expect(page.getByLabel('Address of the form')).toHaveValue(new RegExp(`^http://[^/]+/form/${path}$`));
		await expect(page.getByLabel('To test this draft')).toHaveValue(new RegExp(`/form-test/${path}$`));
		await expect(page.getByText('It answers once the workflow is published and switched on.')).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'form-address');
		await asks.getByRole('button', { name: 'Close', exact: true }).click();

		await page.getByRole('button', { name: 'Test run' }).click();
		await expect(page.getByRole('heading', { name: 'This workflow starts with a form' })).toBeVisible();
		await shot(page, isMobile, 'form-test-start');
		const [visitor] = await Promise.all([context.waitForEvent('page'), page.getByRole('link', { name: 'Open the form' }).click()]);
		await visitor.getByLabel('Who are you?').fill('Ana Lima');
		await visitor.getByRole('button', { name: 'Send' }).click();
		await expect(visitor.getByText('Thank you')).toBeVisible();
		await visitor.close();
		// The test is followed in the editor.
		const says = await openStep(page, isMobile, 'Say it');
		await page.getByRole('tab', { name: 'Output' }).click();
		await expect(page.getByRole('cell', { name: 'Ana Lima' }).first()).toBeVisible();
		// The next one does not have to be filled in again.
		await says.getByRole('button', { name: 'Close', exact: true }).click();
		await page.getByRole('button', { name: 'Test run' }).click();
		await page.getByRole('button', { name: 'Repeat the last answers' }).click();
		await expect.poll(() => begun(page, id)).toEqual(['manual Ana Lima', 'form Ana Lima']);
	});

	// "Test" inside a step ran everything, also what came after.
	test(`a step is tested without what comes after it (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await flow(page, `Call ${mode}`, [
			{ id: 'call', type: 'trigger.webhook', name: 'Call', params: { path: `call-${mode}-${Date.now()}` } },
			set('name', 'Take the name', '{{ $json.body.name }}'),
			{ id: 'stop', type: 'core.stop', name: 'Never here', params: { message: 'It went too far' } }
		]);
		await page.goto(`/workflow/${id}`);
		const takes = await openStep(page, isMobile, 'Take the name');
		await takes.getByRole('button', { name: 'Test', exact: true }).click();
		// It starts with an example of what arrives, to change.
		const data = page.getByLabel('Data (JSON)');
		await expect(data).toHaveValue(/Ana Lima/);
		await shot(page, isMobile, 'test-data');
		await data.fill('{ "body": { "name": ');
		await page.getByRole('dialog').getByRole('button', { name: 'Test run' }).click();
		await expect(page.getByText('This is not valid JSON')).toBeVisible();
		await data.fill('{ "body": { "name": "Bruno Reis" } }');
		await page.getByRole('dialog').getByRole('button', { name: 'Test run' }).click();
		await expect(page.getByRole('cell', { name: 'Bruno Reis' }).first()).toBeVisible();
		await takes.getByRole('button', { name: 'Close', exact: true }).click();
		const ws = await workspace(page);
		const [last] = await (await page.request.get(`/api/v1/workspaces/${ws}/executions?workflowId=${id}&limit=1`, { headers: H })).json();
		const run = await (await page.request.get(`/api/v1/workspaces/${ws}/executions/${last.id}`, { headers: H })).json();
		expect(run.nodeRuns.map((n: { nodeName: string }) => n.nodeName)).toEqual(['Call', 'Take the name']);

		// The whole test reaches it: the step opens on its error.
		await page.getByRole('button', { name: 'Test run' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Test run' }).click();
		await expect(page.getByRole('dialog')).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Test run' })).toBeEnabled();
		await openStep(page, isMobile, 'Never here');
		await expect(page.getByRole('alert').filter({ hasText: 'It went too far' })).toBeVisible();
		await expect(page.getByText('No output yet')).toHaveCount(0);
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'step-error');
	});

	// "Run for real", after a simulation, starts with what the simulation had.
	test(`a simulation runs for real with the same data (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await flow(page, `Simulate ${mode}`, [
			{ id: 'call', type: 'trigger.webhook', name: 'Call', params: { path: `simulate-${mode}-${Date.now()}` } },
			set('name', 'Take the name', '{{ $json.body.name }}')
		]);
		await page.goto(`/workflow/${id}`);
		const called = await openStep(page, isMobile, 'Call');
		await expect(page.getByLabel('Address to call')).toHaveValue(new RegExp(`^http://[^/]+/webhook/simulate-${mode}-`));
		await expect(page.getByLabel('To test this draft')).toHaveValue(/\/webhook-test\/simulate-/);
		await shot(page, isMobile, 'webhook-address');
		await called.getByRole('button', { name: 'Close', exact: true }).click();
		await page.getByRole('banner').getByRole('button', { name: 'More' }).click();
		await page.getByRole('menuitem', { name: /^Simulate/ }).click();
		await page.getByLabel('Data (JSON)').fill('{ "body": { "name": "Bruno Reis" } }');
		await page.getByRole('dialog').getByRole('button', { name: 'Simulate' }).click();
		await page.getByRole('button', { name: 'Run for real' }).click({ trial: true });
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'simulated');
		await page.getByRole('button', { name: 'Run for real' }).click();
		await expect.poll(() => begun(page, id)).toEqual(['manual Bruno Reis', 'check Bruno Reis']);
	});

	test(`a schedule is chosen in plain words (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await flow(page, `Every morning ${mode}`, [
			{ id: 'when', type: 'trigger.schedule', name: 'When', params: { mode: 'cron', cron: '30 8 * * 1,2,3,4,5', timezone: 'America/Sao_Paulo' } }
		]);
		await page.goto(`/workflow/${id}`);
		await expect(step(page, isMobile, 'When').getByText('Weekdays (Monday to Friday) at 08:30')).toBeVisible();
		await openStep(page, isMobile, 'When');
		await expect(page.getByText('Next runs, in the clock of America/Sao_Paulo')).toBeVisible();
		await expect(page.getByRole('group', { name: 'Time', exact: true })).toBeVisible(); // not "server clock"
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'schedule');
		// Opening it changes nothing; choosing does.
		const ws = await workspace(page);
		const line = async () => (await (await page.request.get(`/api/v1/workspaces/${ws}/workflows/${id}`, { headers: H })).json()).graph.nodes[0].params.cron;
		expect(await line()).toBe('30 8 * * 1,2,3,4,5');
		await page.getByLabel('How often').click();
		await page.getByRole('option', { name: 'Every day' }).click();
		await expect.poll(line).toBe('30 8 * * *');
		// The end of the month has no number of its own.
		await page.getByLabel('How often').click();
		await page.getByRole('option', { name: 'Once a month' }).click();
		await expect.poll(line).toBe('30 8 1 * *');
		await page.getByLabel('Day of the month').click();
		await page.getByRole('option', { name: 'Last day' }).click();
		await expect.poll(line).toBe('30 8 L * *');
		const ends = await page.request.get('/api/v1/schedule/next?cron=30%208%20L%20*%20*&timezone=America/Sao_Paulo', { headers: H });
		const day = new Date((await ends.json()).next[1]).toLocaleString('en', { day: 'numeric', month: 'short', timeZone: 'America/Sao_Paulo' });
		await expect(page.getByText('Next runs, in the clock of America/Sao_Paulo')).toContainText(day);
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'month-end');
		// It says so again when the workflow is opened another day.
		await page.reload();
		await expect(step(page, isMobile, 'When').getByText('The last day of every month at 08:30')).toBeVisible();
		await openStep(page, isMobile, 'When');
		await expect(page.getByLabel('Day of the month')).toContainText('Last day');
		// Neither has the day people are paid on: the last one from Monday to Friday.
		await page.getByLabel('Day of the month').click();
		await page.getByRole('option', { name: 'Last weekday (Monday to Friday)' }).scrollIntoViewIfNeeded();
		await shot(page, isMobile, 'last-weekday-list');
		await page.getByRole('option', { name: 'Last weekday (Monday to Friday)' }).click();
		await expect.poll(line).toBe('30 8 LW * *');
		await expect(page.getByText('It does not know the holidays: the day may be one.')).toBeVisible();
		// The choice is read whole.
		const chosen = page.getByLabel('Day of the month').locator('[data-slot="select-value"]');
		expect(await chosen.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
		const paid = await page.request.get('/api/v1/schedule/next?cron=30%208%20LW%20*%20*&n=10&timezone=America/Sao_Paulo', { headers: H });
		const runs: string[] = (await paid.json()).next;
		const as = (run: string, o: Intl.DateTimeFormatOptions) => new Date(run).toLocaleString('en', { ...o, timeZone: 'America/Sao_Paulo' });
		expect(runs.map((r) => as(r, { weekday: 'short' })).filter((d) => d.startsWith('S'))).toEqual([]);
		await expect(page.getByText('Next runs, in the clock of America/Sao_Paulo')).toContainText(as(runs[1], { day: 'numeric', month: 'short' }));
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'last-weekday');
		await page.reload();
		await expect(step(page, isMobile, 'When').getByText('The last weekday of every month at 08:30')).toBeVisible();
		await shot(page, isMobile, 'last-weekday-said');
		await openStep(page, isMobile, 'When');
		await expect(page.getByLabel('Day of the month')).toContainText('Last weekday');
	});

	// Going back to a version needed a terminal.
	test(`a workflow goes back to an earlier version (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await flow(page, `Versions ${mode}`, [{ id: 'start', type: 'trigger.manual', name: 'Start' }, set('say', 'Say it', 'first words'), set('more', 'Say more')]);
		const ws = await workspace(page);
		const at = `/api/v1/workspaces/${ws}/workflows/${id}`;
		const publish = async (message: string) => {
			const r = await page.request.post(`${at}/publish`, { headers: H, data: { message } });
			expect(r.ok(), await r.text()).toBeTruthy();
		};
		await publish('The first one');
		const operations = [
			{ op: 'update_node', id: 'say', params: { fields: [{ name: 'said', value: 'other words' }] } },
			{ op: 'remove_node', id: 'more' },
			{ op: 'add_node', id: 'extra', type: 'core.set', name: 'Something new' }
		];
		const r = await page.request.post(`${at}/patch`, { headers: H, data: { operations } });
		expect(r.ok(), await r.text()).toBeTruthy();
		await publish('Other words');

		await page.goto(`/workflow/${id}`);
		await expect(step(page, isMobile, 'Something new')).toBeVisible();
		await page.getByRole('banner').getByRole('button', { name: 'More' }).click();
		await page.getByRole('menuitem', { name: 'Versions' }).click();
		const box = page.getByRole('dialog');
		await expect(box.getByRole('button', { name: /Version 2/ })).toContainText('Published');
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'versions');
		await box.getByRole('button', { name: /Version 1/ }).click();
		await expect(box.getByRole('listitem').filter({ hasText: 'Say it' })).toContainText('Different in the draft');
		await expect(box.getByRole('listitem').filter({ hasText: 'Say more' })).toContainText('No longer in the draft');
		await expect(box.getByRole('listitem').filter({ hasText: 'Something new' })).toContainText('Only in the draft');
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'version-one');
		await box.getByRole('button', { name: 'Go back to this version' }).click();
		await expect(page.getByText('Version 1 is in the draft again.')).toBeVisible();
		await expect(box).toHaveCount(0);
		await expect(step(page, isMobile, 'Say more')).toBeVisible();
		await expect(step(page, isMobile, 'Something new')).toHaveCount(0);
		// What works is still version 2, and the draft from before is one Undo away.
		const wf = await (await page.request.get(at, { headers: H })).json();
		const versions = await (await page.request.get(`${at}/versions`, { headers: H })).json();
		expect(versions.find((v: { id: string }) => v.id === wf.publishedVersionId).number).toBe(2);
		await page.keyboard.press('Control+z');
		await expect(step(page, isMobile, 'Something new')).toBeVisible();
	});

	// An approval nobody is asked for waited until its time was over.
	test(`an approval says when nobody is asked for it (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await flow(page, `Approve ${mode}`, [{ id: 'start', type: 'trigger.manual', name: 'Start' }, { id: 'ok', type: 'core.approval', name: 'The boss agrees' }]);
		await page.goto(`/workflow/${id}`);
		if (!isMobile) await expect(step(page, isMobile, 'The boss agrees').getByText('Nobody is asked for this answer')).toBeVisible();
		await openStep(page, isMobile, 'The boss agrees');
		await expect(page.getByText('Send them the link in a step before this one')).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'unasked');
	});

	// The page for who approves showed names and values as a program writes them.
	test(`who approves reads the data in plain words (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const fields = [
			{ name: 'full_name', value: 'Ana Lima' },
			{ name: 'paidInAdvance', value: '{{ true }}' },
			{ name: 'total', value: '{{ 1234.5 }}' },
			{ name: 'products', value: "{{ ['Beans', 'Mugs'] }}" },
			{ name: 'day', value: '2026-12-31' }
		];
		const id = await flow(page, `Order to approve ${mode}`, [
			{ id: 'start', type: 'trigger.manual', name: 'Start' },
			{ id: 'order', type: 'core.set', name: 'Order', params: { fields } },
			{ id: 'ok', type: 'core.approval', name: 'Agree', params: { title: 'New order', message: 'Send it?', showData: true } }
		]);
		const ws = await workspace(page);
		const run = await page.request.post(`/api/v1/workspaces/${ws}/workflows/${id}/run`, { headers: H, data: {} });
		const { executionId } = await run.json();
		let link = '';
		await expect
			.poll(async () => {
				const waits = await (await page.request.get(`/api/v1/workspaces/${ws}/waits`, { headers: H })).json();
				link = waits.find((w: { executionId: string }) => w.executionId === executionId)?.links?.approvalUrl ?? '';
				return link;
			})
			.toContain('/approval/');
		await page.addInitScript(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
		await page.goto(new URL(link).pathname);
		const said = async (name: string, value: string) =>
			expect(page.locator('dt', { hasText: name }).locator('xpath=following-sibling::dd[1]')).toHaveText(value);
		await said('Full name', 'Ana Lima');
		await said('Paid in advance', 'sim');
		await said('Total', '1234,5');
		await said('Products', 'Beans, Mugs');
		await said('Day', '31 de dez. de 2026');
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'approval-data');
	});

	// A connection went away with no word of the steps that stopped with it.
	test(`deleting a connection says which steps use it (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const name = `Shop mail ${mode} ${Date.now()}`;
		const r = await page.request.post(`/api/v1/workspaces/${ws}/credentials`, {
			headers: H,
			data: { name, type: 'smtp', data: { host: 'mail.example.com', port: 587, username: 'shop@example.com', password: 'made-up', from: 'shop@example.com' } }
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		const credential = (await r.json()).id;
		await flow(page, `Tell the team ${mode}`, [{ id: 'mail', type: 'email.send', name: 'Tell Ana', credential } as Step]);
		await page.goto('/credentials');
		const row = page.getByRole('listitem').filter({ hasText: name }).or(page.getByRole('row').filter({ hasText: name })).first();
		await row.getByRole('button', { name: 'Delete' }).click();
		const ask = page.getByRole('alertdialog').or(page.getByRole('dialog'));
		await expect(ask).toContainText(`Tell the team ${mode} (Tell Ana)`);
		await noSidewaysScroll(page);
		await shot(page, isMobile, 'connection-in-use');
		await ask.getByRole('button', { name: 'Delete anyway' }).click();
		await expect(page.getByText(name)).toHaveCount(0);
	});

	test(`publishing says what is missing, and who has the address (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const path = `orders-${mode}-${Date.now()}`;
		await flow(page, `Orders of the shop ${mode}`, [form(path)]).then(async (id) => {
			const ws = await workspace(page);
			const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows/${id}/publish`, { headers: H, data: {} });
			expect(r.ok(), await r.text()).toBeTruthy();
		});
		await page.addInitScript(() => localStorage.setItem('capivaraflow.locale', 'pt-BR'));
		await page.goto(`/workflow/${await flow(page, 'Copy', [form(path)])}`);
		await page.getByRole('button', { name: 'Publicar', exact: true }).first().click();
		await expect(page.getByText(`O fluxo “Orders of the shop ${mode}” já usa o endereço “${path}”.`)).toBeVisible();
		await shot(page, isMobile, 'address-taken');
		await page.goto(`/workflow/${await flow(page, 'Empty', [form('')])}`);
		await page.getByRole('button', { name: 'Publicar', exact: true }).first().click();
		await expect(page.getByText('Antes de publicar, preencha “Caminho” no passo “Ask”.')).toBeVisible();
	});
}

test('a step goes in the middle of a line', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'a line is clicked with a mouse');
	const id = await flow(page, 'In the middle', [{ id: 's', type: 'trigger.manual', name: 'Start' }, set('last', 'Last')]);
	await page.goto(`/workflow/${id}`);
	// The canvas slides into place when it opens: click once the line stands still.
	const line = page.locator('.svelte-flow__edge').first();
	let place = '';
	await expect
		.poll(async () => {
			const before = place;
			place = JSON.stringify(await line.boundingBox());
			return place !== 'null' && before === place;
		}, { intervals: [200] })
		.toBe(true);
	await line.click({ button: 'right', force: true });
	await page.getByRole('menuitem', { name: 'Insert a step here' }).click();
	await page.getByRole('dialog').getByRole('combobox').fill('Filter');
	await page.getByRole('option', { name: /^Filter/ }).first().click();
	const ws = await workspace(page);
	const lines = async () => {
		const g = (await (await page.request.get(`/api/v1/workspaces/${ws}/workflows/${id}`, { headers: H })).json()).graph;
		const name = (x: string) => g.nodes.find((n: { id: string }) => n.id === x).name;
		return g.edges.map((e: { source: string; target: string }) => `${name(e.source)} > ${name(e.target)}`).sort();
	};
	await expect.poll(lines).toEqual(['Filter > Last', 'Start > Filter']);
	await page.keyboard.press('Escape');
	if (shots) {
		await page.waitForTimeout(500);
		await page.screenshot({ path: `${shots}/in-the-middle.png` });
	}
});

test('a step is copied and deleted from its own menu', async ({ page, isMobile }) => {
	const id = await flow(page, 'Copy a step', [{ id: 's', type: 'trigger.manual', name: 'Start' }, set('one', 'One')]);
	await page.goto(`/workflow/${id}`);
	await (await openStep(page, isMobile, 'One')).getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Duplicate' }).click();
	await expect(step(page, isMobile, 'One (copy)')).toBeVisible();
	await (await openStep(page, isMobile, 'One (copy)')).getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Delete' }).click();
	await expect(step(page, isMobile, 'One (copy)')).toHaveCount(0);
	await expect(step(page, isMobile, 'One')).toHaveCount(1);
});

// A new note went behind the steps, and the small map covered some of them.
test('a note has a place of its own, and the small map waits to be of use', async ({ page, isMobile }) => {
	// Three rows of three: all of them fit the screen.
	const at = (i: number) => ({ position: { x: (i % 3) * 380, y: Math.floor(i / 3) * 170 } });
	const steps = Array.from({ length: 8 }, (_, i) => ({ ...set(`s${i}`, `Part ${i}`), ...at(i + 1) }));
	const id = await flow(page, 'Many steps', [{ id: 's', type: 'trigger.manual', name: 'Start', ...at(0) }, ...steps]);
	await page.goto(`/workflow/${id}`);
	if (isMobile) await page.getByRole('button', { name: 'Canvas' }).click();
	const map = page.locator('.svelte-flow__minimap');
	const canvas = page.locator('.svelte-flow__node');
	await expect(canvas).toHaveCount(9);
	if (!isMobile) await expect(map).toHaveCount(0);
	await page.getByRole('button', { name: 'Note', exact: true }).filter({ visible: true }).first().click();
	await expect(canvas).toHaveCount(10);
	const boxes = await canvas.evaluateAll((els) => els.map((el) => ({ note: el.classList.contains('svelte-flow__node-note'), r: el.getBoundingClientRect().toJSON() })));
	const note = boxes.find((b) => b.note)!.r;
	const covered = boxes.filter((b) => !b.note && b.r.left < note.right && note.left < b.r.right && b.r.top < note.bottom && note.top < b.r.bottom);
	expect(covered).toEqual([]);
	if (isMobile) return;
	for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Zoom In' }).click();
	await expect(map).toBeVisible();
});

// The notes for the assistant, in English, were in every step's settings.
test("a step's settings are for people", async ({ page, isMobile }) => {
	const id = await flow(page, 'For people', [{ id: 'call', type: 'trigger.webhook', name: 'Call', params: { path: 'for-people' } }]);
	await page.goto(`/workflow/${id}`);
	const panel = await openStep(page, isMobile, 'Call');
	await panel.getByRole('tab', { name: 'Settings' }).click();
	await expect(panel.getByLabel('Notes')).toBeVisible();
	await expect(panel.getByText(/Production URL|trigger\.webhook/)).toHaveCount(0);
});

// "Run from here" began with nothing: what the steps before gave was lost.
test('a run from a step goes on with what the steps before it gave', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'the menu of a step on the canvas');
	const id = await flow(page, 'From here', [
		{ id: 'start', type: 'trigger.manual', name: 'Start' },
		set('who', 'Who', 'Ana Lima'),
		set('greet', 'Greet', 'Hello, {{ $json.said }}')
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Test run' }).click();
	await expect(step(page, isMobile, 'Greet').getByText('1 item')).toBeVisible();
	await step(page, isMobile, 'Greet').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Run from here' }).click();
	const ws = await workspace(page);
	const last = async () => {
		const runs = await (await page.request.get(`/api/v1/workspaces/${ws}/executions?workflowId=${id}&limit=2`, { headers: H })).json();
		if (runs.length < 2 || runs[0].status !== 'success') return '';
		const run = await (await page.request.get(`/api/v1/workspaces/${ws}/executions/${runs[0].id}`, { headers: H })).json();
		return run.nodeRuns.map((n: { nodeName: string; output: { main: { said: string }[] } }) => `${n.nodeName}: ${n.output.main[0].said}`).join(', ');
	};
	await expect.poll(last).toBe('Greet: Hello, Ana Lima');
});

// The words a form starts with are the visitor's, unless its author wrote
// others.
test('a form that says nothing of its own is read in the language of the visitor', async ({ page, browser }) => {
	const path = `pedidos-${Date.now()}`;
	const id = await flow(page, 'Pedidos', [form(path)]);
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows/${id}/publish`, { headers: H, data: {} });
	expect(r.ok(), await r.text()).toBeTruthy();
	const visitor = await browser.newContext({ locale: 'pt-BR', storageState: { cookies: [], origins: [] } });
	const seen = await visitor.newPage();
	await seen.goto(`/form/${path}`);
	await seen.getByLabel('Who are you?').fill('Ana Lima');
	await seen.getByRole('button', { name: 'Enviar', exact: true }).click();
	await expect(seen.getByText('Obrigado! Sua resposta foi enviada.')).toBeVisible();
	await visitor.close();
});

// Pages for people without an account explained in English, whatever the
// language of the visitor.
test('a visitor reads why a page is not there', async ({ browser }) => {
	const visitor = await browser.newContext({ locale: 'pt-BR', storageState: { cookies: [], origins: [] } });
	const page = await visitor.newPage();
	await page.goto('/form/nothing-here');
	await expect(page.getByText('O formulário pode ter saído do ar')).toBeVisible();
	await page.goto('/approval/none/none');
	await expect(page.getByText('O link pode estar incompleto')).toBeVisible();
	if (shots) await page.screenshot({ path: `${shots}/visitor-missing.png` });
	await visitor.close();
});
