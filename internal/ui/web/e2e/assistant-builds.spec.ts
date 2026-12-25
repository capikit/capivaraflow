import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { test, expect, openDock, noSidewaysScroll, theme, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

type Turn = { say?: string; call?: string; args?: object; hold?: boolean };

/** A workspace of the test's own, where the assistant asks before it acts. */
async function asking(page: Page, name: string): Promise<string> {
	const made = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `${name} ${Date.now()}` } });
	expect(made.ok(), await made.text()).toBeTruthy();
	const ws = (await made.json()).id;
	await page.addInitScript((id) => {
		localStorage.setItem('capivaraflow.ws', id);
		localStorage.setItem('capivaraflow.mode', 'ask');
	}, ws);
	return ws;
}

/** Makes the played provider the workspace's. */
async function provide(page: Page, ws: string, url: string) {
	const r = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
		headers: H,
		data: { kind: 'openai_compat', name: 'Player', baseUrl: url, defaultModel: 'player' }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
}

/** A provider that plays the turns given, one per request; a held one is
 *  answered when release is called. */
function played(turns: Turn[]): Promise<{ server: Server; url: string; release: () => void }> {
	let n = 0;
	let release = () => {};
	const held = new Promise<void>((ok) => (release = ok));
	const server = createServer(async (req, res) => {
		if (!req.url!.includes('chat')) {
			res.end(JSON.stringify({ data: [{ id: 'player' }] }));
			return;
		}
		const turn = turns[n++] ?? { say: 'OK' };
		if (turn.hold) await held;
		res.setHeader('content-type', 'text/event-stream');
		const delta = turn.call
			? { tool_calls: [{ index: 0, id: `call-${n}`, type: 'function', function: { name: turn.call, arguments: JSON.stringify(turn.args ?? {}) } }] }
			: { content: turn.say };
		for (const choice of [{ delta, finish_reason: null }, { delta: {}, finish_reason: turn.call ? 'tool_calls' : 'stop' }])
			res.write(`data: ${JSON.stringify({ choices: [choice] })}\n\n`);
		res.end('data: [DONE]\n\n');
	});
	return new Promise((ok) =>
		server.listen(0, '127.0.0.2', () =>
			ok({ server, url: `http://127.0.0.2:${(server.address() as AddressInfo).port}/v1`, release: () => release() })
		)
	);
}

// Asked on the Automations screen, the assistant makes a workflow there: the
// list shows it at once, the approval says what it is about, and the panel
// tells when the work is being checked.
for (const mode of ['light', 'dark'] as const) {
	test(`the workspace assistant builds a workflow (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await asking(page, `Builds ${mode}`);
		const ai = await played([
			{ call: 'create_workflow', args: { name: 'Weekly news', description: 'Writes the title of the news.' } },
			{
				call: 'apply_patch',
				args: {
					summary: 'Starts by hand and writes the title',
					operations: [
						{ op: 'add_node', id: 'start', type: 'trigger.manual', name: 'Start' },
						{ op: 'add_node', id: 'title', type: 'core.set', name: 'Write the title', params: { fields: [{ name: 'title', value: 'News' }] } },
						{ op: 'connect', source: 'start', target: 'title' }
					]
				}
			},
			{ call: 'run_workflow' },
			{ say: 'Your workflow is ready.' },
			{ say: 'OK', hold: true }
		]);
		await provide(page, ws, ai.url);
		const shot = async (what: string) => {
			if (shots) await page.screenshot({ path: `${shots}/builds-${what}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		};
		try {
			await page.goto('/');
			await openDock(page);
			const panel = page.getByRole('dialog');
			await panel.getByRole('textbox').fill('Write the title of the news every week');
			await panel.getByRole('button', { name: 'Send', disabled: false }).click();

			await expect(panel.getByText('Created a workflow: Weekly news')).toBeVisible();
			await expect(page.getByRole('link', { name: /Weekly news/ }).first()).toBeAttached();
			await expect(panel.getByText('The assistant wants to change the workflow “Weekly news”')).toBeVisible();
			await expect(panel.getByText('Start, Write the title')).toBeVisible();
			// What was asked stays above what was done about it, however fast.
			const top = async (text: string) => (await panel.getByText(text).first().boundingBox())!.y;
			expect(await top('Write the title of the news every week')).toBeLessThan(await top('Created a workflow: Weekly news'));
			await noSidewaysScroll(page);
			await shot('approval');
			await panel.getByRole('button', { name: 'Approve' }).click();

			await expect(panel.getByText('Your workflow is ready.')).toBeVisible();
			await expect(panel.getByText('Checking the work against what you asked')).toBeVisible();
			await shot('checking');
			ai.release();
			await expect(panel.getByText('Checking the work against what you asked')).toHaveCount(0);
			await expect(panel.getByRole('button', { name: 'Send' })).toBeVisible();
			// The look over the work is not part of what the person reads.
			await expect(panel.getByText('OK', { exact: true })).toHaveCount(0);
			await shot('done');
		} finally {
			ai.release();
			ai.server.closeAllConnections();
			ai.server.close();
		}
	});
}

// A test that goes past an approval is answered by the assistant, so whoever
// allows it is told, and the activity page keeps it.
for (const mode of ['light', 'dark'] as const) {
	test(`a test says which decisions the assistant answers (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await asking(page, `Decides ${mode}`);
		const step = (id: string, type: string, name: string, params: object, x: number) => ({ id, type, name, params, position: { x, y: 0 } });
		const flow = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
			headers: H,
			data: {
				name: 'Purchases',
				graph: {
					nodes: [
						step('s', 'trigger.manual', 'Start', {}, 0),
						step('a', 'core.approval', 'Ask the boss', { message: 'Buy it for 900?' }, 400),
						step('k', 'table.insert', 'Keep the purchase', { table: 'purchases', values: [{ name: 'item', value: 'chair' }] }, 800)
					],
					edges: [
						{ id: '1', source: 's', sourcePort: 'main', target: 'a', targetPort: 'main' },
						{ id: '2', source: 'a', sourcePort: 'approved', target: 'k', targetPort: 'main' }
					]
				}
			}
		});
		expect(flow.ok(), await flow.text()).toBeTruthy();
		const ai = await played([
			{ call: 'run_workflow', args: { answers: { 'Ask the boss': 'approved' } } },
			{ say: 'Tested: an approved purchase is kept.' }
		]);
		await provide(page, ws, ai.url);
		const shot = async (what: string) => {
			if (shots) await page.screenshot({ path: `${shots}/decides-${what}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		};
		try {
			await page.goto(`/workflow/${(await flow.json()).id}`);
			await openDock(page);
			const panel = page.getByRole('dialog');
			await panel.getByRole('textbox').fill('Test an approved purchase');
			await panel.getByRole('button', { name: 'Send', disabled: false }).click();

			await expect(panel.getByText('The assistant wants to run a test with real side effects')).toBeVisible();
			await expect(panel.getByText('Keep the purchase (Add rows)')).toBeVisible();
			await expect(panel.getByText('In this test the assistant answers:')).toBeVisible();
			await expect(panel.getByText('Ask the boss (approved)')).toBeVisible();
			await noSidewaysScroll(page);
			await shot('card');
			await panel.getByRole('button', { name: 'Allow run' }).click();
			await expect(panel.getByText('Tested: an approved purchase is kept.')).toBeVisible();

			await panel.getByRole('button', { name: 'Close', exact: true }).first().click();
			await expect(panel).toHaveCount(0);
			await page.goto('/executions?view=activity');
			await expect(page.getByText('In this test the assistant answers: Ask the boss (approved)')).toBeVisible();
			await noSidewaysScroll(page);
			await shot('activity');
		} finally {
			ai.server.closeAllConnections();
			ai.server.close();
		}
	});
}
