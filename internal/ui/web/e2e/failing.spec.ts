import { test, expect, workspace, theme, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };

// A published workflow that keeps failing is said on the automations page and
// in the editor, and a test that works puts it back to normal.
for (const mode of ['light', 'dark'] as const) {
	test(`a workflow that keeps failing is said (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const base = `/api/v1/workspaces/${await workspace(page)}/workflows`;
		const path = `failing-${mode}-${isMobile ? 'phone' : 'desktop'}`;
		const name = `Exchange rates ${path}`;
		const graph = (fails: boolean) => ({
			nodes: [
				{ id: 'a', name: 'Start', type: 'trigger.webhook', position: { x: 0, y: 0 }, params: { path, method: 'POST' } },
				fails
					? { id: 'b', name: 'Read the rates', type: 'core.stop', position: { x: 260, y: 0 }, params: { message: 'The service answered 429: too many requests' } }
					: { id: 'b', name: 'Read the rates', type: 'core.set', position: { x: 260, y: 0 }, params: {} }
			],
			edges: [{ id: 'e', source: 'a', sourcePort: 'main', target: 'b', targetPort: 'main' }]
		});
		const made = await page.request.post(base, { headers: H, data: { name, graph: graph(true) } });
		expect(made.ok(), await made.text()).toBeTruthy();
		const { id } = await made.json();
		for (const [what, data] of [['publish', {}], ['activate', { active: true }]] as const) {
			const r = await page.request.post(`${base}/${id}/${what}`, { headers: H, data });
			expect(r.ok(), await r.text()).toBeTruthy();
		}
		for (let i = 0; i < 3; i++) await page.request.post(`/webhook/${path}`, { data: {} });
		await expect
			.poll(async () => (await (await page.request.get(`${base}/${id}`, { headers: H })).json()).failing?.runs)
			.toBe(3);

		// As if a schedule were waiting: it would take minutes to get there.
		const nextTry = new Date(Date.now() + 12.5 * 60_000).toISOString();
		await page.route(new RegExp(`${base}(/${id})?$`), async (route) => {
			const answer = await route.fetch();
			const body = await answer.json();
			for (const w of Array.isArray(body) ? body : [body]) if (w.id === id && w.failing) w.failing.nextTry = nextTry;
			await route.fulfill({ response: answer, json: body });
		});

		await page.goto('/');
		const notice = page.getByRole('alert').filter({ hasText: 'failing' });
		await expect(notice.getByRole('link', { name })).toBeVisible();
		await expect(notice).toContainText('Failed 3 times in a row, next try in 1');
		await expect(notice).toContainText('one hour at most');
		await noSidewaysScroll(page);
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/failing-home-${path}.png` });

		await notice.getByRole('link', { name }).click();
		const strip = page.getByRole('status').filter({ hasText: 'Failed 3 times in a row' });
		await expect(strip).toContainText('answered 429');
		await expect(strip.getByRole('button', { name: 'See the run' })).toBeVisible();
		await noSidewaysScroll(page);
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/failing-editor-${path}.png` });

		// A trigger that cannot look for news has no run to show.
		await page.route(new RegExp(`${base}/${id}$`), async (route) => {
			const answer = await route.fetch();
			const body = await answer.json();
			if (body.failing) body.failing = { runs: 5, check: true, since: nextTry, lastAt: nextTry, error: 'The mailbox refused the password' };
			await route.fulfill({ response: answer, json: body });
		});
		await page.reload();
		const news = page.getByRole('status').filter({ hasText: 'Could not check for news 5 times in a row' });
		await expect(news).toContainText('refused the password');
		await expect(news.getByRole('button', { name: 'See the run' })).toHaveCount(0);
		await noSidewaysScroll(page);
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/failing-news-${path}.png` });
		await page.unroute(new RegExp(`${base}/${id}$`));

		// Repaired and tested: nothing left to say.
		const draft = await (await page.request.get(`${base}/${id}`, { headers: H })).json();
		const saved = await page.request.put(`${base}/${id}/graph`, { headers: H, data: { revision: draft.revision, graph: graph(false) } });
		expect(saved.ok(), await saved.text()).toBeTruthy();
		await page.reload();
		await expect(strip).toBeVisible();
		await page.getByRole('button', { name: 'Test run' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Test run' }).click(); // with the example of a call
		await expect(strip).toBeHidden();
		await page.request.delete(`${base}/${id}`, { headers: H });
	});
}
