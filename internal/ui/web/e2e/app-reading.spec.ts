import { test, expect, workspace, noSidewaysScroll, theme } from './fixtures';
import type { Locator, Page } from '@playwright/test';

const H = { 'X-Requested-With': 'capivaraflow' };
const text = (t: string, y = 0) => ({ type: 'text', x: 0, y, w: 12, h: 1, props: { text: t } });
const filler = (n: number) => Array.from({ length: n }, (_, i) => `Something worth saying, number ${i + 1}, in a line long enough to wrap on a phone.`).join('\n\n');

const OPENING = `# Opening the shop

What to do before the first customer.

## Turn on the machine

1. Press the button and wait ten minutes:

   \`\`\`yaml
   machine: on   # it warms up
   \`\`\`

![The machine, with its button lit](/icon-512.png)

2. Taste the first cup.

> [!TIP]
> Clean the filter first.

${filler(12)}

### If it does not start

Check the plug, then see [who delivers](/apps/SLUG/beans#suppliers).

## Count the till

Ask the assistant for it:

\`\`\`text
Every day at 6, add up what was sold in the shop today, by card and in cash, and send me an e-mail with the two totals.
\`\`\`

\`\`\`text
PAID BY   SOLD TODAY   SOLD YESTERDAY   SOLD THIS WEEK   SOLD THIS MONTH   SOLD THIS YEAR   SOLD SINCE WE OPENED
Card      120.00       98.50            610.20           2304.00           28110.40         91020.75
\`\`\`

| The till says | What it means | What to do |
|---|---|---|
| \`the drawer did not close after the last sale\` | A coin is in the way | Run \`till check --drawer --wait-for-the-light\` |

${filler(6)}`;

const BEANS = `Who sells to us.

${filler(12)}

## Suppliers

| Name | Day |
|---|---|
| Açaí Farm | Monday |

${filler(12)}`;

/** A handbook with a home page, two groups and three pages. */
async function handbook(page: Page) {
	const ws = await workspace(page);
	const slug = `handbook-${Date.now()}`;
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: {
			name: 'Harbor handbook',
			slug,
			theme: { layout: 'docs' },
			icon: '/icon-192.png',
			pages: [
				{
					title: 'Home',
					path: '',
					blocks: [
						{ type: 'heading', x: 0, y: 0, w: 12, h: 1, props: { text: 'How the shop works', subtitle: 'For who opens, sells and closes.' } },
						{ type: 'pages', x: 0, y: 1, w: 12, h: 1, props: { groups: [{ name: 'Every day', text: 'From the door to the till.' }, { name: 'Purchases' }] } }
					]
				},
				{ title: 'Opening the shop', path: 'opening', group: 'Every day', summary: 'Before the first customer.', blocks: [text(OPENING.replace('SLUG', slug))] },
				{ title: 'Buying beans', path: 'beans', group: 'Purchases', summary: 'Who sells and when they deliver.', blocks: [text(BEANS)] },
				{ title: 'Closing', path: 'closing', group: 'Every day', summary: 'After the last one.', blocks: [text('Lock the door.')] }
			]
		}
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const { id } = await r.json();
	return { id, remove: () => page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H }) };
}

const search = (page: Page) => page.getByRole('dialog', { name: 'Search the pages' });

for (const mode of ['light', 'dark'] as const) {
	test(`a site to read is found by its index, its menu and its search (${mode})`, async ({ page, isMobile }) => {
		await theme(page, mode);
		const { id, remove } = await handbook(page);
		try {
			await page.goto(`/apps/${id}`);
			await expect(page.getByRole('heading', { level: 1, name: 'How the shop works' })).toBeVisible();
			await noSidewaysScroll(page);
			// Its icon stands beside its name.
			const icon = page.getByRole('banner').getByRole('link', { name: 'Harbor handbook' }).locator('img');
			await expect.poll(() => icon.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBe(192);
			const shot = (name: string) => (process.env.SHOTS ? page.screenshot({ path: `${process.env.SHOTS}/reading-${isMobile ? 'phone' : 'desktop'}-${mode}-${name}.png`, animations: 'disabled' }) : null);
			await shot('home');

			// The index: the groups in the order the block gives, each page with its summary.
			const daily = page.getByRole('region', { name: 'Every day' });
			await expect(daily.getByText('From the door to the till.')).toBeVisible();
			await expect(daily.getByRole('link')).toHaveText([/Opening the shop\s*Before the first customer/, /Closing/]);
			await daily.getByRole('link', { name: /Closing/ }).click();
			await expect(page).toHaveURL(new RegExp(`/apps/${id}/closing$`));
			await expect(page.getByRole('heading', { level: 1, name: 'Closing' })).toBeVisible();

			// The menu: at the side, or in a window on a phone.
			if (isMobile) {
				await page.getByRole('banner').getByRole('button', { name: 'Pages', exact: true }).click();
				await expect(search(page).getByRole('option', { name: 'Closing' }).or(search(page).getByRole('link', { name: 'Closing' })).first()).toHaveAttribute('aria-current', 'page');
				await shot('menu');
				await search(page).getByText('Opening the shop').click();
			} else {
				const menu = page.getByRole('navigation', { name: 'Pages' });
				await expect(menu.getByRole('link', { name: 'Closing' })).toHaveAttribute('aria-current', 'page');
				await menu.getByRole('link', { name: 'Opening the shop' }).click();
			}
			await expect(page).toHaveURL(new RegExp(`/apps/${id}/opening$`));
			// The title is there once, though the text repeats it.
			await expect(page.getByRole('heading', { name: 'Opening the shop' })).toHaveCount(1);
			await noSidewaysScroll(page);
			await shot('page');

			// The search: a word without its accent leads to the heading that has it.
			if (isMobile) await page.getByRole('banner').getByRole('button', { name: 'Search the pages' }).click();
			else await page.keyboard.press('Control+k');
			await page.getByPlaceholder('Search the pages').fill('acai');
			await expect(search(page).getByText('Açaí', { exact: true })).toBeVisible();
			await shot('search');
			await page.keyboard.press('Enter');
			await expect(page).toHaveURL(/\/beans#h-suppliers$/);
			await expect(search(page)).toBeHidden();
			await expect(page.getByRole('heading', { name: 'Suppliers' })).toBeInViewport();
			if (isMobile) await page.getByRole('banner').getByRole('button', { name: 'Search the pages' }).click();
			else await page.keyboard.press('/');
			await page.getByPlaceholder('Search the pages').fill('zebra');
			await expect(search(page).getByText('No page has these words.', { exact: false })).toBeVisible();
			await search(page).getByRole('button', { name: 'Close' }).click();
			await expect(search(page)).toBeHidden();
		} finally {
			await remove();
		}
	});
}

test('a page to read shows its headings, code, notes and pictures', async ({ page, isMobile }) => {
	const { id, remove } = await handbook(page);
	try {
		await page.goto(`/apps/${id}/opening`);
		// On this page: at the side, or folded under the title.
		if (isMobile) await page.getByRole('button', { name: 'On this page' }).click();
		const parts = page.getByRole('navigation', { name: 'On this page' });
		await expect(parts.getByRole('link')).toHaveText(['Turn on the machine', 'If it does not start', 'Count the till']);
		await parts.getByRole('link', { name: 'If it does not start' }).click();
		const heading = page.getByRole('heading', { name: 'If it does not start' });
		// Under the bar at the top, not behind it, also once a phone's list has folded.
		if (isMobile) await expect(parts).toBeHidden();
		await expect(heading).toBeInViewport();
		const bar = (await page.getByRole('banner').boundingBox())!.height;
		const under = async () => (await heading.boundingBox())!.y - bar;
		await expect.poll(under).toBeGreaterThan(0);
		// What arrives late above it does not take it away, also in a browser that
		// does not keep the place by itself.
		const before = await under();
		await heading.evaluate((h) => {
			document.documentElement.style.overflowAnchor = 'none';
			const late = document.createElement('div');
			late.style.height = '400px';
			h.before(late);
		});
		await expect.poll(under).toBeLessThanOrEqual(before + 1);
		expect(await under()).toBeGreaterThan(0);
		if (!isMobile) await expect(parts.getByRole('link', { name: 'If it does not start' })).toHaveAttribute('aria-current', 'location');

		// Written with the address of the app itself, a link stays in the site.
		await page.getByRole('link', { name: 'who delivers' }).click();
		await expect(page).toHaveURL(new RegExp(`/apps/${id}/beans#h-suppliers$`));
		await expect(page.getByRole('heading', { name: 'Suppliers' })).toBeInViewport();

		await page.goto(`/apps/${id}/opening`);
		await expect(page.locator('.hljs-attr')).toHaveText('machine:');
		await expect(page.locator('.md-note')).toContainText('Clean the filter first.');
		await expect(page.locator('.md-note')).toContainText('Tip');
		// A request to copy is read whole; columns stay in place and scroll.
		const cut = (box: Locator) => box.evaluate((e) => e.scrollWidth > e.clientWidth);
		expect(await cut(page.locator('.md-code pre', { hasText: 'Every day at 6' }))).toBe(false);
		expect(await cut(page.locator('.md-code pre', { hasText: 'PAID BY' }))).toBe(true);
		// A table is seen whole: side by side, or row by row on a phone.
		const table = page.locator('.md-table', { hasText: 'A coin is in the way' });
		expect(await cut(table)).toBe(false);
		const cells = table.locator('td');
		const tops = await cells.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().top)));
		expect(new Set(tops).size).toBe(isMobile ? 3 : 1);
		const label = await cells.nth(2).evaluate((e) => getComputedStyle(e, '::before').content);
		expect(label).toBe(isMobile ? '"What to do: "' : 'none');
		// The steps go on counting after the picture.
		await expect(page.locator('.prose-app ol').nth(1)).toHaveAttribute('start', '2');
		const picture = page.getByRole('button', { name: 'Enlarge the picture: The machine, with its button lit' });
		await picture.focus();
		await page.keyboard.press('Enter');
		const large = page.getByRole('dialog', { name: 'The machine, with its button lit' });
		await expect(large.getByRole('img')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(large).toBeHidden();
		await picture.click();
		await expect(large).toBeVisible();
		await page.keyboard.press('Escape');

		// The next page follows the menu, and the last one has none.
		const beside = page.getByRole('navigation', { name: 'Previous and next page' });
		await expect(beside.getByRole('link')).toHaveText([/Next\s*Closing/]);
		await beside.getByRole('link', { name: /Closing/ }).click();
		await expect(beside.getByRole('link')).toHaveText([/Previous\s*Opening the shop/, /Next\s*Buying beans/]);
	} finally {
		await remove();
	}
});

test('a site to read changes its colours and helps who arrives at an old address', async ({ page }) => {
	const { id, remove } = await handbook(page);
	try {
		await page.goto(`/apps/${id}/moved`);
		await expect(page.getByText('Page not found')).toBeVisible();
		await page.getByRole('main').getByRole('button', { name: 'Search the pages' }).click();
		await expect(search(page)).toBeVisible();
		await page.keyboard.press('Escape');
		await page.goto(`/apps/${id}/closing`);
		const toggle = page.getByRole('button', { name: /^(Light|Dark) mode$/ });
		await expect(toggle).toBeVisible();
		const offered = await toggle.getAttribute('aria-label');
		await toggle.click();
		await expect(toggle).not.toHaveAccessibleName(offered!);
		const html = page.locator('html');
		if (offered === 'Dark mode') await expect(html).toHaveClass(/dark/);
		else await expect(html).not.toHaveClass(/dark/);
	} finally {
		await remove();
	}
});

test('the editor makes an app a site to read', async ({ page, isMobile }) => {
	test.skip(isMobile, 'the panels of the editor are tested on a desktop; a phone opens the same ones');
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: { name: `Manual ${Date.now()}`, pages: [{ title: 'Home', path: '', blocks: [{ type: 'pages', x: 0, y: 0, w: 12, h: 2 }] }, { title: 'Prices', path: 'prices', blocks: [text('What each thing costs.')] }] }
	});
	const { id, slug } = await r.json();
	try {
		await page.goto(`/apps/${id}/edit`);
		// The index of pages is drawn as visitors see it.
		await expect(page.locator('.app-root').getByRole('link', { name: 'Prices' })).toBeVisible();
		await page.getByRole('button', { name: 'Theme' }).click();
		const settings = page.getByRole('dialog', { name: 'App settings' });
		await settings.getByRole('radio', { name: 'Site to read' }).click();
		// A preset of colours changes the colours only.
		await settings.getByRole('button', { name: 'Slate' }).click();
		await expect(settings.getByRole('radio', { name: 'Site to read' })).toBeChecked();
		await page.keyboard.press('Escape');
		await page.getByRole('tab', { name: 'Prices' }).click();
		await page.getByLabel('Group in the menu').fill('What we sell');
		await page.getByLabel('What the page is about').fill('How much each cup costs.');
		await page.getByLabel('What the page is about').blur();
		const saved = async () => (await (await page.request.get(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: H })).json()) as { theme: { layout?: string; accent?: string }; pages: { group?: string; summary?: string }[] };
		await expect.poll(async () => (await saved()).pages[1].summary).toBe('How much each cup costs.');
		expect((await saved()).theme).toMatchObject({ layout: 'docs', accent: '#334155' });

		await page.goto(`/apps/${id}`);
		const index = page.getByRole('region', { name: 'What we sell' });
		await expect(index.getByRole('link', { name: 'Prices' })).toContainText('How much each cup costs.');
		await expect(page.getByRole('navigation', { name: 'Pages' }).getByText('What we sell')).toBeVisible();
	} finally {
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H });
	}
});

test('the pages of a long site are chosen from a list in the editor, and moved in the menu', async ({ page, isMobile }) => {
	const ws = await workspace(page);
	const titles = ['Home', 'Opening', 'Beans', 'Closing', 'Cups', 'Holidays', 'Machine', 'Till'];
	const r = await page.request.post(`/api/v1/workspaces/${ws}/apps`, {
		headers: H,
		data: {
			name: `Long manual ${Date.now()}`,
			theme: { layout: 'docs' },
			pages: titles.map((title, i) => ({ title, path: i ? title.toLowerCase() : '', group: i ? (i % 2 ? 'Every day' : 'Now and then') : '', blocks: [text(`About ${title}.`)] }))
		}
	});
	const { id, slug } = await r.json();
	try {
		await page.goto(`/apps/${id}/edit`);
		await page.getByRole('combobox', { name: 'Page' }).or(page.getByRole('button', { name: 'Page', exact: true }).first()).first().click();
		await expect(page.getByRole('group', { name: 'Every day' }).getByRole('option')).toHaveText(['Opening', 'Closing', 'Holidays', 'Till']);
		await page.getByRole('option', { name: 'Closing' }).click();
		await expect(page.getByRole('main').getByText('About Closing.')).toBeVisible();
		await noSidewaysScroll(page);
		await page.getByRole('button', { name: 'Page options' }).click();
		if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/reading-${isMobile ? 'phone' : 'desktop'}-editor.png`, animations: 'disabled' });
		await page.getByRole('menuitem', { name: 'Move up' }).click();
		// Above the other page of its group, and no further.
		await expect
			.poll(async () => ((await (await page.request.get(`/api/v1/workspaces/${ws}/apps/${id}`, { headers: H })).json()) as { pages: { title: string }[] }).pages.map((p) => p.title))
			.toEqual(['Home', 'Closing', 'Opening', 'Beans', 'Cups', 'Holidays', 'Machine', 'Till']);
		await page.getByRole('button', { name: 'Page options' }).click();
		await expect(page.getByRole('menuitem', { name: 'Move up' })).toBeDisabled();
	} finally {
		await page.request.delete(`/api/v1/workspaces/${ws}/apps/${slug}`, { headers: H });
	}
});
