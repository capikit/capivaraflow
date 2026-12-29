import { test, expect, createWorkflow, noSidewaysScroll, theme, workspace } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

for (const mode of ['dark', 'light'] as const) {
	test(`the step that applies a repository's files (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const shot = async (name: string) => {
			await noSidewaysScroll(page);
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/apply-files-${name}-${mode}-${isMobile ? 390 : 1280}.png` });
		};
		const id = await createWorkflow(page, 'Deploy the shop', [
			{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
			{ id: 'b', type: 'infra.apply', name: 'Apply files', params: { volume: 'shop-code' }, position: { x: 300, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		// The step says on the canvas which files it applies.
		await expect(page.getByText('shop-code/src/deploy').last()).toBeVisible();
		await shot('canvas');
		if (isMobile) await page.getByRole('button', { name: 'Apply files' }).last().click();
		else await page.getByText('Apply files', { exact: true }).first().dblclick();

		await expect(page.getByLabel('Volume')).toHaveValue('shop-code');
		await expect(page.getByLabel('Folder or file')).toHaveValue('src/deploy');
		await expect(page.getByLabel('Secrets the files may use')).toHaveValue('');
		await expect(page.getByLabel('Wait until it works')).toBeChecked();
		// It declares nothing of its own, so there is no resource to fill in.
		await expect(page.getByRole('button', { name: 'Fill in with a form' })).toHaveCount(0);
		await shot('settings');
		const dryRun = page.getByLabel('Only say what would change');
		await expect(dryRun).toBeHidden();
		await page.getByRole('button', { name: 'Advanced' }).click();
		await expect(dryRun).not.toBeChecked();
		await dryRun.scrollIntoViewIfNeeded();
		await shot('advanced');
	});
}

// A test run applies what the volume has: a wrong file is named with the
// reason, a right one says what changed, and the activity says for whom.
for (const mode of ['dark', 'light'] as const) {
	test(`applying the files of a volume (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const shot = async (name: string) => {
			await noSidewaysScroll(page);
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/apply-files-${name}-${mode}-${isMobile ? 390 : 1280}.png` });
		};
		const ws = await workspace(page);
		const infra = `/api/v1/workspaces/${ws}/infra`;
		const { engine } = await (await page.request.get(infra, { headers: H })).json();
		test.skip(engine !== 'built-in', 'only the built-in engine opens the files of a volume');

		const name = `shop-${mode}-${isMobile ? 'phone' : 'desktop'}`;
		const made = await page.request.post(`${infra}/volume`, { headers: H, data: { name } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const write = async (content: string) => {
			const r = await page.request.post(`${infra}/volume/${name}/actions/write`, { headers: H, data: { args: { path: 'src/deploy/shop.yaml', content } } });
			expect(r.ok(), await r.text()).toBeTruthy();
		};
		const table = `table: ${name.replaceAll('-', '_')}\ncolumns:\n  - { name: item, type: text }\n`;
		const r = await page.request.post(`/api/v1/workspaces/${ws}/workflows`, {
			headers: H,
			data: {
				name: `Deploy ${name}`,
				graph: {
					nodes: [
						{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
						{ id: 'b', type: 'infra.apply', name: 'Apply files', params: { volume: name }, position: { x: 400, y: 0 } }
					],
					edges: [{ id: '1', source: 'a', sourcePort: 'main', target: 'b', targetPort: 'main' }]
				}
			}
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		await page.goto(`/workflow/${(await r.json()).id}`);

		await write(`${table}---\nkind: config\nname: ${name}\nvalues: { GREETING: hello }\n`);
		await page.getByRole('button', { name: 'Test run' }).click();
		await expect(page.getByText(`shop.yaml, document 2 (config/${name}): values: unknown field`)).toBeVisible();
		await shot('refused');

		await write(`${table}---\nkind: config\nname: ${name}\ndata: { GREETING: hello }\n`);
		await page.getByRole('button', { name: 'Test run' }).click();
		if (isMobile) await page.getByRole('button', { name: 'Apply files' }).last().click();
		else await page.getByText('Apply files', { exact: true }).first().dblclick();
		await page.getByRole('tab', { name: 'Output' }).click();
		await expect(page.getByText('created', { exact: true })).toHaveCount(2);
		await expect(page.getByText('created', { exact: true }).first()).toBeVisible();
		await shot('output');

		await page.goto('/executions?view=activity');
		await expect(page.getByText('step Apply files').first()).toBeVisible();
		await expect(page.getByText('on behalf of Test person').first()).toBeVisible();
		await shot('activity');
	});
}
