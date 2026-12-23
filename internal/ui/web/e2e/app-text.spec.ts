import { test, expect, workspace, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };

// A long text in a block drawn two rows tall is shown whole: the block
// grows and what is under it moves down, with nothing scrolling inside.
test('a long text block grows with its content', async ({ page }) => {
	const ws = await workspace(page);
	const text = Array.from({ length: 30 }, (_, i) => `Paragraph ${i + 1} of a long guide that must be read to its end.`).join('\n\n');
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: {
			name: `Guide ${Date.now()}`,
			pages: [
				{
					title: 'Home',
					path: '',
					blocks: [
						{ type: 'text', x: 0, y: 0, w: 12, h: 2, props: { text } },
						{ type: 'heading', x: 0, y: 2, w: 12, h: 2, props: { text: 'After the text' } }
					]
				}
			]
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id, slug } = await r.json();
	try {
		await page.goto(`/apps/${id}`);
		const last = page.getByText('Paragraph 30 of a long guide', { exact: false });
		await expect(last).toBeVisible();
		const after = page.getByRole('heading', { name: 'After the text' });
		await expect(after).toBeVisible();
		// The heading is below the last paragraph, not over it.
		const [a, b] = [await last.boundingBox(), await after.boundingBox()];
		expect(b!.y).toBeGreaterThanOrEqual(a!.y + a!.height - 1);
		// Nothing of the text scrolls inside a box.
		const inner = await last.evaluate((el) => {
			for (let n: HTMLElement | null = el as HTMLElement; n && n !== document.body; n = n.parentElement) {
				if (n.scrollHeight > n.clientHeight + 1 && /auto|scroll|hidden/.test(getComputedStyle(n).overflowY)) return n.className;
			}
			return '';
		});
		expect(inner, 'the text is cut or scrolls inside its block').toBe('');
		await noSidewaysScroll(page);
	} finally {
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H });
	}
});
