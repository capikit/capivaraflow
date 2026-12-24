import { test, expect, workspace, noSidewaysScroll } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };
const TITLES = ['Home', 'Getting started', 'Automations and their steps', 'Apps', 'Infrastructure', 'Command line', 'Security', 'Reference'];
const pathOf = (t: string) => (t === 'Home' ? '' : t.toLowerCase().replace(/ /g, '-'));
const body = (t: string) =>
	Array.from({ length: 12 }, (_, i) => `## Part ${i + 1} of ${t}\n\nWhat this part explains, in a sentence or two that is long enough to wrap on a phone.\n\n\`\`\`sh\ncapi example ${i + 1}\n\`\`\``).join('\n\n');

// A site of many pages: the menu is at the side on a wide screen and behind a
// button on a phone, and texts link to pages and headings of the site.
test('a site of many pages is read through its menu and its links', async ({ page, isMobile }) => {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: {
			name: `Handbook ${Date.now()}`,
			pages: TITLES.map((t) => ({
				title: t,
				path: pathOf(t),
				sections: [
					{
						style: { width: 'narrow' },
						blocks: [
							{ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text: t } },
							{ type: 'text', x: 0, y: 1, w: 12, h: 1, props: { text: t === 'Home' ? 'Start at [the steps](/automations-and-their-steps#part-9-of-automations-and-their-steps), or read [the end](#the-end).\n\n' + body(t) + '\n\n## The end\n\nThat is all.' : body(t) } }
						]
					}
				]
			}))
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id, slug } = await r.json();
	try {
		await page.goto(`/apps/${id}`);
		await expect(page.getByRole('heading', { name: 'Home', exact: true })).toBeVisible();
		await noSidewaysScroll(page);
		if (process.env.SHOTS) {
			for (const scheme of ['dark', 'light']) {
				await page.evaluate((m) => localStorage.setItem('mode-watcher-mode', m), scheme);
				await page.reload();
				await expect(page.getByRole('heading', { name: 'Home', exact: true })).toBeVisible();
				await page.screenshot({ path: `${process.env.SHOTS}/site-${isMobile ? 'phone' : 'desktop'}-${scheme}.png` });
				if (isMobile) {
					await page.getByRole('navigation', { name: 'Pages' }).getByRole('button').click();
					await page.waitForTimeout(300);
					await page.screenshot({ path: `${process.env.SHOTS}/site-phone-${scheme}-menu.png` });
					await page.keyboard.press('Escape');
				}
			}
		}

		// The menu goes to another page.
		const menu = page.getByRole('navigation', { name: 'Pages' });
		if (isMobile) {
			await menu.getByRole('button', { name: 'Home' }).click();
			await page.getByRole('menuitem', { name: 'Security' }).click();
		} else {
			await menu.getByRole('link', { name: 'Security' }).click();
		}
		await expect(page).toHaveURL(new RegExp(`/apps/${id}/security$`));
		await expect(page.getByRole('heading', { name: 'Security', exact: true })).toBeVisible();

		// A link to a heading of the same page, then to one of another page,
		// in this tab; and that address opened directly.
		await page.goto(`/apps/${id}`);
		await page.getByRole('link', { name: 'the end' }).click();
		await expect(page.getByRole('heading', { name: 'The end' })).toBeInViewport();
		await page.getByRole('link', { name: 'the steps' }).click();
		const ninth = page.getByRole('heading', { name: 'Part 9 of Automations and their steps' });
		await expect(ninth).toBeInViewport();
		await page.reload();
		await expect(ninth).toBeInViewport();
	} finally {
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H });
	}
});
