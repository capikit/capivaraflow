import { test, expect, createWorkflow, workspace, noSidewaysScroll, theme, shot } from './fixtures';
import type { Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };

/** Picks one of the choices over a list: buttons on a computer, a list on a phone. */
async function pick(page: Page, group: string, choice: string, isMobile: boolean) {
	if (!isMobile) return page.getByRole('radio', { name: choice, exact: true }).click();
	const list = page.getByLabel(group).filter({ visible: true });
	expect((await list.boundingBox())!.height).toBeGreaterThanOrEqual(40);
	await list.click();
	await page.getByRole('option', { name: choice, exact: true }).click();
}

for (const mode of ['light', 'dark'] as const) {
	test(`runs that wait for somebody are found in the history (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const name = `Purchase ${mode} ${Date.now()}`;
		const made = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
			headers: H,
			data: {
				name,
				graph: {
					nodes: [
						{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
						{ id: 'a', type: 'core.approval', name: 'Ask the boss', params: { title: 'New chair', message: 'Buy it for 900?' }, position: { x: 400, y: 0 } }
					],
					edges: [{ id: '1', source: 's', sourcePort: 'main', target: 'a', targetPort: 'main' }]
				}
			}
		});
		expect(made.ok(), await made.text()).toBeTruthy();
		const id = (await made.json()).id;
		const done = await createWorkflow(page, `Finished ${name}`, [
			{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
		]);
		for (const wf of [id, done]) {
			const run = await page.request.post(`/api/v1/workspaces/${ws}/workflows/${wf}/run`, { headers: H, data: {} });
			expect(run.ok(), await run.text()).toBeTruthy();
		}

		await page.goto('/executions');
		const run = (of: string) => page.getByRole('link', { name: of, exact: true }).filter({ visible: true });
		await expect(run(`Finished ${name}`)).toBeVisible();
		await pick(page, 'Status', 'Waiting', isMobile);
		await expect(run(name)).toBeVisible();
		await expect(run(`Finished ${name}`)).toHaveCount(0);
		await noSidewaysScroll(page);
		await shot(page, 'history-waiting');
	});

	test(`the activity shows changes to everything, not only to workflows (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const table = `orders_${mode}_${Date.now()}`;
		const made = await page.request.post(`/api/v1/workspaces/${ws}/tables`, {
			headers: H,
			data: { name: table, columns: [{ name: 'item', type: 'text' }] }
		});
		expect(made.ok(), await made.text()).toBeTruthy();
		await page.goto('/executions');
		await page.getByRole('tab', { name: 'Activity' }).click();
		await pick(page, 'Filter activity', 'Changes', isMobile);
		await expect(page.getByText(table).filter({ visible: true }).first()).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'activity-changes');
	});

	test(`administrators read what happened to the server (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const email = `ana-${mode}-${Date.now()}@example.com`;
		const made = await page.request.post('/api/v1/users', { headers: H, data: { name: 'Ana Lima', email, password: `e2e-${Date.now()}-password` } });
		expect(made.ok(), await made.text()).toBeTruthy();
		await page.goto('/settings/server#activity');
		const activity = page.locator('#activity');
		await expect(activity.getByText(email)).toBeVisible();
		await expect(activity.getByText('created the account of').first()).toBeVisible();
		await activity.scrollIntoViewIfNeeded();
		await shot(page, 'activity-server');
		const signIns = async () => {
			if (!isMobile) return activity.getByRole('radio', { name: 'Sign-ins' }).click();
			await activity.getByLabel('Filter activity').filter({ visible: true }).click();
			await page.getByRole('option', { name: 'Sign-ins' }).click();
		};
		await signIns();
		await expect(activity.getByText(email)).toHaveCount(0);
		await expect(activity.getByText('signed in').first()).toBeVisible();
		await expect(activity.getByText(/^from [\d.:a-f]+$/).first()).toBeVisible(); // the address they came from
		await noSidewaysScroll(page);
	});

	test(`a failed look for updates is said in plain words (${mode})`, async ({ page }) => {
		await theme(page, mode);
		await page.route(/\/api\/v1\/update(\?.*)?$/, (r) =>
			r.fulfill({ json: { current: 'v0.0.1', available: false, canApply: false, checkedAt: new Date().toISOString(), error: 'dial tcp: lookup releases.example.com: no such host' } })
		);
		await page.goto('/settings/server#updates');
		await expect(page.getByText('Could not check for updates. This server needs to reach the internet')).toBeVisible();
		await expect(page.getByText('no such host')).toBeHidden();
		await page.getByRole('button', { name: 'Technical details' }).click();
		await expect(page.getByText('no such host')).toBeVisible();
		await noSidewaysScroll(page);
		await shot(page, 'update-error');
	});

	test(`the assistant's button leaves the message box of a room free (${mode})`, async ({ page, isMobile }) => {
		test.skip(!isMobile, 'on a computer it is beside the room');
		await theme(page, mode);
		const ws = await workspace(page);
		const made = await page.request.post(`/api/v1/workspaces/${ws}/rooms`, { headers: H, data: { name: `Opening ${Date.now()}` } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const body = await made.json();
		await page.goto(`/rooms/${(body.room ?? body).id}`);
		const box = page.getByRole('textbox').last();
		await expect(box).toBeVisible();
		const button = page.getByRole('button', { name: 'Open the assistant' });
		await expect
			.poll(async () => {
				const b = (await button.boundingBox())!;
				return b.y + b.height - (await box.boundingBox())!.y;
			})
			.toBeLessThanOrEqual(0);
		await shot(page, 'room-box');
	});

	test(`a room says how many tokens each answer used (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const made = await page.request.post(`/api/v1/workspaces/${ws}/rooms`, { headers: H, data: { name: `Menu ${Date.now()}` } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const body = await made.json();
		const id = (body.room ?? body).id;
		// No AI model answers in the tests: the answer is made up here.
		await page.route(/\/rooms\/[^/]+\/messages\?/, (r) =>
			r.fulfill({
				json: {
					hasMore: false,
					messages: [
						{
							id: 'm1', roomId: id, seq: 1, authorKind: 'agent', authorId: 'a1', authorName: 'Numbers', provider: 'ollama', model: 'small-model',
							text: 'Sundays pay for themselves with 40 coffees.', kind: 'message', state: 'answered', inputTokens: 1234, outputTokens: 56, createdAt: new Date().toISOString()
						}
					]
				}
			})
		);
		await page.goto(`/rooms/${id}`);
		await expect(page.getByText('Sundays pay for themselves')).toBeVisible();
		await expect(page.getByText('1,290 tokens')).toBeVisible();
		if (isMobile) expect((await page.getByRole('button', { name: 'Reply to' }).boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await noSidewaysScroll(page);
		await shot(page, 'room-tokens');
	});

	test(`administrators see how full the server's disk is (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const GB = 1024 ** 3;
		await page.goto('/settings/server#backups');
		const data = page.getByRole('group', { name: 'Disk of the server' });
		await expect(data.getByText(/ free of /)).toBeVisible(); // what this computer has
		// One that is almost full, and backups on another one.
		await page.route(/\/api\/v1\/backups(\?.*)?$/, async (r) => {
			const res = await r.fetch();
			const disks = [
				{ path: '/var/lib/capivaraflow', used: 36 * GB, free: 4 * GB },
				{ path: '/mnt/copies', used: 20 * GB, free: 80 * GB }
			];
			await r.fulfill({ response: res, json: { ...(await res.json()), disks } });
		});
		await page.reload();
		await expect(data.getByText('4.0 GB free of 40.0 GB')).toBeVisible();
		await expect(data.getByText('Almost full. Keep fewer backups')).toBeVisible();
		const copies = page.getByRole('group', { name: 'Disk of the backups' });
		await expect(copies.getByText('80.0 GB free of 100.0 GB')).toBeVisible();
		await expect(copies.getByText('Almost full')).toHaveCount(0);
		if (isMobile) expect((await page.getByRole('button', { name: 'Back up now' }).boundingBox())!.height).toBeGreaterThanOrEqual(40);
		await copies.scrollIntoViewIfNeeded();
		await noSidewaysScroll(page);
		await shot(page, 'server-disk');
	});
}
