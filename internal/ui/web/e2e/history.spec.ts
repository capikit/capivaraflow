import { test, expect, workspace, noSidewaysScroll, theme, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

/** Makes a workflow of a start and one step, and runs it. */
async function ran(page: Page, name: string, step: object, check = false): Promise<string> {
	const on = `/api/v1/workspaces/${await workspace(page)}/workflows`;
	const made = await page.request.post(on, {
		headers: H,
		data: {
			name,
			graph: {
				nodes: [
					{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
					{ id: 'a', name: 'Do it', params: {}, position: { x: 400, y: 0 }, ...step }
				],
				edges: [{ id: '1', source: 's', sourcePort: 'main', target: 'a', targetPort: 'main' }]
			}
		}
	});
	expect(made.ok(), await made.text()).toBeTruthy();
	const { id } = await made.json();
	const run = await page.request.post(`${on}/${id}/run`, { headers: H, data: { check } });
	expect(run.ok(), await run.text()).toBeTruthy();
	return id;
}

// The history is asked for one workflow, or for the runs that wait for
// somebody, and tells a simulation from a run.
for (const mode of ['light', 'dark'] as const) {
	test(`the history of one workflow, and of what waits (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const at = `${mode} ${Date.now()}`;
		const waits = `Holiday request ${at}`;
		const tried = `Stock of cups ${at}`;
		await ran(page, waits, { type: 'core.approval', params: { title: 'Two weeks in July?' } });
		const id = await ran(page, tried, { type: 'core.noop' }, true);

		await page.goto('/executions');
		const row = (name: string) => page.getByRole(isMobile ? 'listitem' : 'row').filter({ hasText: name });
		await expect(row(tried)).toContainText('Simulation');
		await expect(row(waits)).toContainText('Waiting');

		const choose = async (label: string) => {
			if (!isMobile) return page.getByRole('radio', { name: label, exact: true }).click();
			await page.getByRole('combobox', { name: 'Status' }).click();
			await page.getByRole('option', { name: label, exact: true }).click();
		};
		await choose('Waiting');
		await expect(row(tried)).toHaveCount(0);
		await expect(row(waits)).toBeVisible();
		await choose('All');
		await expect(row(tried)).toBeVisible();

		await page.getByRole('combobox', { name: 'Workflow' }).click();
		await page.getByPlaceholder('Search').fill('Stock of cups ' + at);
		await page.getByRole('option', { name: tried }).click();
		await expect(row(waits)).toHaveCount(0);
		await expect(row(tried)).toBeVisible();
		await expect(page).toHaveURL(new RegExp(`workflow=${id}`));
		await noSidewaysScroll(page);
		if (shots) await page.screenshot({ path: `${shots}/history-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });

		// The address opens the same list, and a filter nothing fits says so.
		await page.reload();
		await expect(row(tried)).toBeVisible();
		await choose('Failed');
		await expect(page.getByText('No execution fits what you chose above.')).toBeVisible();
	});
}
