import { test, expect, workspace, theme, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const shots = process.env.SHOTS;

// A form asks for one of a few answers: whoever makes it types them one per
// line (the assistant writes a list), whoever visits picks one.
for (const mode of ['light', 'dark'] as const) {
	test(`a form with a choice (${mode})`, async ({ page, browser, baseURL, isMobile }) => {
		await theme(page, mode);
		const ws = await workspace(page);
		const table = `quotes_${mode}_${Date.now()}`;
		const shot = async (p: typeof page, what: string) => {
			if (shots) await p.screenshot({ path: `${shots}/form-${what}-${isMobile ? 'phone' : 'desktop'}-${mode}.png` });
		};
		const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
			headers: H,
			data: {
				name: `Quotes ${table}`,
				access: 'public',
				pages: [
					{
						title: 'Ask for a quote',
						path: '',
						sections: [
							{
								blocks: [
									{
										type: 'form',
										x: 0,
										y: 0,
										w: 12,
										h: 8,
										props: {
											title: 'What do you need?',
											table,
											success: 'We will call you',
											fields: [
												{ label: 'Name', column: 'name', type: 'text', required: true },
												{ label: 'Service', column: 'service', type: 'select', required: true, options: ['Site', 'Shop, with stock'] }
											]
										}
									}
								]
							}
						]
					}
				]
			}
		});
		expect(r.ok(), await r.text()).toBeTruthy();
		const { id } = await r.json();

		// The settings show the answers as people type them, and one more goes in.
		await page.goto(`/apps/${id}/edit`);
		await page.getByRole('button', { name: isMobile ? 'Select block' : /^Block form: drag to move/ }).click();
		const answers = page.getByLabel('Choices (one per line)');
		await expect(answers).toHaveValue('Site\nShop, with stock');
		await answers.scrollIntoViewIfNeeded();
		await shot(page, 'settings');
		await answers.fill('Site\nShop, with stock\nSupport');
		await answers.blur();
		await expect
			.poll(async () => {
				const a = await (await page.request.get(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: H })).json();
				return a.pages[0].sections[0].blocks[0].props.fields[1].options;
			})
			.toBe('Site\nShop, with stock\nSupport');

		const visitor = await browser.newContext({
			baseURL,
			storageState: { cookies: [], origins: [] },
			...(isMobile ? { viewport: { width: 390, height: 780 }, hasTouch: true, isMobile: true } : { viewport: { width: 1280, height: 800 } })
		});
		try {
			const site = await visitor.newPage();
			await theme(site, mode);
			await site.goto(`/apps/${id}`);
			const form = site.locator('form');
			await form.getByLabel('Name').fill('Ana');
			// Sent without choosing: the form says what is missing.
			await form.getByRole('button', { name: 'Send' }).click();
			await expect(form.getByText('Choose one of the answers.')).toBeVisible();
			await shot(site, 'missing');
			await form.getByLabel('Service').click();
			await expect(site.getByRole('option')).toHaveText(['Site', 'Shop, with stock', 'Support']);
			await site.waitForTimeout(250); // the list has finished opening
			await shot(site, 'visitor');
			await site.getByRole('option', { name: 'Shop, with stock' }).click();
			await noSidewaysScroll(site);
			await form.getByRole('button', { name: 'Send' }).click();
			await expect(site.getByText('We will call you')).toBeVisible();
		} finally {
			await visitor.close();
		}
		const rows = await (await page.request.get(`/api/v1/workspaces/${ws}/tables/${table}/rows`, { headers: H })).json();
		expect((rows.rows ?? rows.items ?? rows)[0]).toMatchObject({ name: 'Ana', service: 'Shop, with stock' });
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: H });
	});
}
