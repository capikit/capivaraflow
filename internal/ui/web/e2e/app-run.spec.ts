import { test, expect, workspace, theme, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

// Until 0.1.75 the workflow behind a button or a form of an app stopped with
// the page: a person who asked for something that somebody else approves was
// left looking at the button for two minutes, and then read an error.
for (const mode of ['light', 'dark'] as const) {
	test(`the work behind an app goes on by itself (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const stamp = `${mode} ${isMobile ? 'phone' : 'desktop'} ${Date.now()}`;
		const post = async (path: string, data: object) => {
			const r = await page.request.post(`/api/v1/workspaces/${ws}${path}`, { headers: H, data });
			expect(r.ok(), await r.text()).toBeTruthy();
			return r.json();
		};
		const flow = await post('/workflows', {
			name: `Days off ${stamp}`,
			graph: {
				nodes: [
					{ id: 't', type: 'trigger.called', name: 'Asked', params: {}, position: { x: 0, y: 0 } },
					{ id: 'a', type: 'core.approval', name: 'Ask Bruno', params: { message: 'Days off for {{ $json.name }}?' }, position: { x: 400, y: 0 } }
				],
				edges: [{ id: '1', source: 't', sourcePort: 'main', target: 'a', targetPort: 'main' }]
			}
		});
		await post(`/workflows/${flow.id}/publish`, {});
		const app = await post('/apps', {
			name: `Days off ${stamp}`,
			access: 'public',
			pages: [
				{
					title: 'Days off',
					path: '',
					blocks: [
						{ type: 'form', x: 0, y: 0, w: 12, h: 5, props: { title: 'Ask for days off', workflow: flow.id, fields: [{ label: 'Name', column: 'name', type: 'text', required: true }] } },
						{ type: 'button', x: 0, y: 5, w: 6, h: 2, props: { label: 'Ask again', workflow: flow.id, success: 'Approved' } }
					]
				}
			]
		});
		await page.goto(`/apps/${app.id}`);
		await page.getByLabel('Name').fill('Ana');
		await page.getByRole('button', { name: 'Send' }).click();
		await expect(page.locator('form, section, main').getByText('The work goes on by itself.').first()).toBeVisible();
		await page.getByRole('button', { name: 'Ask again' }).click();
		// Not "Approved": nobody has approved anything yet.
		await expect(page.locator('[data-sonner-toast]').getByText('The work goes on by itself.')).toBeVisible();
		await expect(page.getByText('Approved')).toHaveCount(0);
		await noSidewaysScroll(page);
		if (shots) await page.screenshot({ path: `${shots}/app-run-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		const waits = await (await page.request.get(`/api/v1/workspaces/${ws}/waits`, { headers: H })).json();
		expect((waits.items ?? waits).filter((w: { workflowId: string }) => w.workflowId === flow.id)).toHaveLength(2);
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${app.id}`, { headers: H });
		await page.request.delete(`/api/v1/workspaces/${ws}/workflows/${flow.id}`, { headers: H });
	});
}
