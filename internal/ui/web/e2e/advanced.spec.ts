import { test, expect, createWorkflow, noSidewaysScroll, theme } from './fixtures';

const shots = process.env.SHOTS;

for (const mode of ['dark', 'light'] as const) {
	test(`a step shows the essential, the rest is under Advanced (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const shot = async (name: string) => {
			await noSidewaysScroll(page);
			await page.waitForTimeout(300);
			if (shots) await page.screenshot({ path: `${shots}/${name}-${mode}-${isMobile ? 390 : 1280}.png` });
		};
		const id = await createWorkflow(page, 'Advanced', [
			{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
			{ id: 'b', type: 'http.request', name: 'Ask', params: { url: 'https://api.example.com', timeout: 5 }, position: { x: 300, y: 0 } }
		]);
		await page.goto(`/workflow/${id}`);
		if (isMobile) await page.getByRole('button', { name: 'Ask' }).last().click();
		else await page.getByText('Ask', { exact: true }).first().dblclick();
		await expect(page.getByLabel('URL')).toBeVisible();
		const timeout = page.getByLabel('Timeout (seconds)');
		await expect(timeout).toBeHidden();
		const section = page.getByRole('button', { name: 'Advanced' });
		await expect(section).toContainText('1 changed'); // a closed section says what it hides
		await section.scrollIntoViewIfNeeded();
		await shot('closed');
		await section.click();
		await expect(timeout).toHaveValue('5');
		await timeout.fill('60'); // back to the default
		await timeout.blur();
		await expect(section).not.toContainText('changed');
		await timeout.scrollIntoViewIfNeeded();
		await shot('open');
	});
}
