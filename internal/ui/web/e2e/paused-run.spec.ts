import { test, expect, workspace, noSidewaysScroll, theme, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

/** A purchase that waits for somebody's word. */
async function purchase(page: Page, name: string): Promise<string> {
	const ws = await workspace(page);
	const at = (x: number) => ({ x, y: 0 });
	const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
		headers: H,
		data: {
			name,
			graph: {
				nodes: [
					{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: at(0) },
					{
						id: 'a',
						type: 'core.approval',
						name: 'Ask the boss',
						params: { title: 'New chair', message: 'Buy it for 900?' },
						position: at(400)
					},
					{ id: 'd', type: 'core.noop', name: 'Order it', params: {}, position: at(800) }
				],
				edges: [
					{ id: '1', source: 's', sourcePort: 'main', target: 'a', targetPort: 'main' },
					{ id: '2', source: 'a', sourcePort: 'approved', target: 'd', targetPort: 'main' }
				]
			}
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	return (await r.json()).id;
}

// A run that waits for a person shows where it is, also after the page is
// opened again, and is answered right there.
for (const mode of ['light', 'dark'] as const) {
	test(`a paused step is answered in the editor (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const id = await purchase(page, `Purchase ${mode} ${Date.now()}`);
		await page.goto(`/workflow/${id}`);
		const step = (name: string) =>
			isMobile
				? page.getByRole('listitem').filter({ hasText: name })
				: page.locator('.svelte-flow__node').filter({ hasText: name });
		await expect(step('Ask the boss')).toBeVisible();
		await page.getByRole('button', { name: 'Test run' }).click();
		await expect(step('Ask the boss').getByText('Waiting', { exact: true })).toBeVisible();

		// The page is opened again: the run is where it was, and does not
		// keep another test from starting.
		await page.reload();
		await expect(step('Ask the boss').getByText('Waiting', { exact: true })).toBeVisible();
		await expect(page.getByRole('button', { name: 'Test run' })).toBeEnabled();
		if (shots) await page.screenshot({ path: `${shots}/paused-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });

		await step('Ask the boss').getByText('Answer', { exact: true }).click();
		const asked = page.getByRole('region', { name: 'Waiting' });
		await expect(asked.getByText('New chair')).toBeVisible();
		await expect(asked.getByText('Buy it for 900?')).toBeVisible();
		await noSidewaysScroll(page);
		if (shots) await page.screenshot({ path: `${shots}/paused-answer-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		await asked.getByRole('textbox', { name: 'Your answer' }).fill('Cheaper one, please');
		await asked.getByRole('button', { name: 'Approve' }).click();

		// The run goes on under the eyes of whoever answered.
		await expect(asked).toHaveCount(0);
		await page.getByRole('button', { name: 'Close', exact: true }).click();
		await expect(step('Ask the boss').getByText('Waiting', { exact: true })).toHaveCount(0);
		const ws = await workspace(page);
		await expect
			.poll(async () => {
				const list = await (
					await page.request.get(`/api/v1/workspaces/${ws}/executions?workflowId=${id}&limit=1`, { headers: H })
				).json();
				return list[0].status;
			})
			.toBe('success');
		if (!isMobile) await expect(step('Order it').getByText('1 item')).toBeVisible();
	});
}

// Rejecting takes the other way, and a wait for a call can be let go.
test('a wait for a call shows its address and can be let go', async ({ page, isMobile }) => {
	test.skip(!!isMobile, 'the same panel as above');
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
		headers: H,
		data: {
			name: `Payment ${Date.now()}`,
			graph: {
				nodes: [
					{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
					{ id: 'w', type: 'core.wait', name: 'The bank answers', params: { mode: 'webhook' }, position: { x: 400, y: 0 } }
				],
				edges: [{ id: '1', source: 's', sourcePort: 'main', target: 'w', targetPort: 'main' }]
			}
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	await page.goto(`/workflow/${(await r.json()).id}`);
	await page.getByRole('button', { name: 'Test run' }).click();
	const step = page.locator('.svelte-flow__node').filter({ hasText: 'The bank answers' });
	await step.getByRole('button', { name: 'Answer', exact: true }).click();
	const asked = page.getByRole('region', { name: 'Waiting' });
	await expect(asked.getByRole('textbox')).toHaveValue(/^http/);
	await asked.getByRole('button', { name: 'Go on without waiting' }).click();
	await expect(asked).toHaveCount(0);
	await page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).click();
	await expect(step.getByText('1 item')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Test run' })).toBeVisible();

	// Nobody is going to call: the run is stopped from the same place.
	await page.getByRole('button', { name: 'Test run' }).click();
	await step.getByRole('button', { name: 'Answer', exact: true }).click();
	await asked.getByRole('button', { name: 'Stop the run' }).click();
	await expect(asked).toHaveCount(0);
	const id = new URL(page.url()).pathname.split('/').pop();
	await expect
		.poll(async () => {
			const list = await (await page.request.get(`/api/v1/workspaces/${ws}/executions?workflowId=${id}&limit=2`, { headers: H })).json();
			return list.map((x: { status: string }) => x.status).join(' ');
		})
		.toBe('canceled success');
});
