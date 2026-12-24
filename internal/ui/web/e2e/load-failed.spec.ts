import { test, expect, theme, workspace, noSidewaysScroll } from './fixtures';

// A page that could not load its data says so and tries again when asked;
// a delete the server refuses says why. The refusals are played here.
for (const mode of ['light', 'dark'] as const) {
	test(`a list that fails to load can be asked for again (${mode})`, async ({ page }) => {
		await theme(page, mode);
		let down = true;
		await page.route('**/api/v1/workspaces/*/executions*', (r) =>
			down ? r.fulfill({ status: 500, json: { error: { code: 'internal', message: 'made-up failure' } } }) : r.continue()
		);
		await page.goto('/executions');
		const alert = page.getByRole('alert').filter({ hasText: 'Part of this page could not be loaded' });
		await expect(alert).toContainText('made-up failure');
		await noSidewaysScroll(page);
		await page.screenshot({ path: `test-results/load-failed-${mode}-${test.info().project.name}.png` });
		down = false;
		await alert.getByRole('button', { name: 'Try again' }).click();
		await expect(alert).toHaveCount(0);
	});
}

test('a server that does not answer is said, and leaving the page clears it', async ({ page }) => {
	await page.route('**/api/v1/workspaces/*/executions*', (r) => r.abort());
	await page.goto('/executions');
	const alert = page.getByRole('alert').filter({ hasText: 'The server did not answer' });
	await expect(alert).toBeVisible();
	await page.goto('/apps');
	await expect(page.getByRole('heading').first()).toBeVisible();
	await expect(alert).toHaveCount(0);
});

test('a refused delete says why', async ({ page }) => {
	const id = await workspace(page);
	const name = 'refused_' + Date.now();
	const made = await page.request.post(`/api/v1/workspaces/${id}/tables`, {
		headers: { 'X-Requested-With': 'capivaraflow' },
		data: { name, columns: [{ name: 'coin', type: 'text' }] }
	});
	expect(made.ok(), await made.text()).toBeTruthy();
	await page.route(`**/api/v1/workspaces/*/tables/${name}`, (r) =>
		r.request().method() === 'DELETE'
			? r.fulfill({ status: 409, json: { error: { code: 'conflict', message: 'made-up refusal' } } })
			: r.continue()
	);
	await page.goto(`/data?table=${name}`);
	await page.getByRole('main').getByRole('button', { name: 'More', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Delete table' }).click();
	await page.getByRole('alertdialog').getByRole('button', { name: 'Delete table' }).click();
	await expect(page.getByText('made-up refusal')).toBeVisible();
	await expect(page).toHaveURL(new RegExp(name));
});

test('a published page can be enlarged, the panel stays as it is', async ({ page }) => {
	const viewport = page.locator('meta[name="viewport"]');
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: { 'X-Requested-With': 'capivaraflow' },
		data: { name: `Large ${Date.now()}`, pages: [{ title: 'Home', path: '', sections: [] }] }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id } = await r.json();
	await page.goto(`/apps/${id}`);
	await expect(viewport).not.toHaveAttribute('content', /maximum-scale/);
	await page.goto('/apps');
	await expect(viewport).toHaveAttribute('content', /maximum-scale=1/);
	await page.request.delete(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: { 'X-Requested-With': 'capivaraflow' } });
});
