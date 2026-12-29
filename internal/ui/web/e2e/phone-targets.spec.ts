import { test, expect, createWorkflow, type Page } from './fixtures';
import { shop } from './apps';

// A finger needs 40 px: every control of the main screens has that much to
// touch on a phone, its own size or the space around it (touch-area). Left out
// are a link in the middle of a sentence, which would cover the lines beside
// it, and the points of the canvas: on a phone steps are joined in the list.

test.skip(({ isMobile }) => !isMobile, 'phone only');

/** The controls on the screen with less than 40 px to touch. */
const small = (page: Page) =>
	page.evaluate(() => {
		const least = 39.5;
		const out: string[] = [];
		const controls = 'a[href], button, input:not([type=hidden]), select, textarea, [role=button], [role=tab], [role=switch], [role=checkbox], [role=radio], [role=combobox], [role=menuitem], [role=option]';
		for (const el of document.querySelectorAll<HTMLElement>(controls)) {
			const box = el.getBoundingClientRect();
			const look = getComputedStyle(el);
			if (!box.width || !box.height || box.right <= 0 || box.left >= innerWidth) continue;
			if (look.visibility === 'hidden' || look.opacity === '0' || look.pointerEvents === 'none') continue;
			if (el.closest('.sr-only, [aria-hidden=true], .svelte-flow__attribution, .svelte-flow__handle')) continue;
			const around = el.parentElement!;
			if (el.matches('a') && look.display === 'inline' && around.textContent!.trim().length > el.textContent!.trim().length) continue;
			let { width, height } = box;
			for (const part of ['::before', '::after']) {
				const p = getComputedStyle(el, part);
				if (p.content === 'none' || p.position !== 'absolute' || p.pointerEvents === 'none') continue;
				width = Math.max(width, parseFloat(p.width) || 0);
				height = Math.max(height, parseFloat(p.height) || 0);
			}
			const label = el.closest('label') ?? (el.id ? document.querySelector(`label[for="${CSS.escape(el.id)}"]`) : null);
			if (label) {
				const l = label.getBoundingClientRect();
				width = Math.max(width, l.width);
				height = Math.max(height, l.height);
			}
			if (width < least || height < least)
				out.push(`${Math.round(width)}x${Math.round(height)} ${el.tagName.toLowerCase()} "${(el.getAttribute('aria-label') || el.textContent || el.getAttribute('placeholder') || '').trim().replace(/\s+/g, ' ').slice(0, 40)}" ${el.dataset.slot ?? ''}`);
		}
		return [...new Set(out)];
	});

/** Looks at a screen once what it loads is there. */
async function look(page: Page, name: string, found: string[]) {
	await expect(page.getByRole('button').first()).toBeVisible();
	await page.waitForTimeout(700);
	found.push(...(await small(page)).map((s) => `${name}: ${s}`));
}

test('the main screens', async ({ page }) => {
	const found: string[] = [];
	for (const path of ['/', '/data', '/apps', '/infra', '/infra/container', '/infra/domain', '/infra/job', '/rooms', '/executions', '/credentials', '/settings', '/settings/workspace', '/settings/server']) {
		await page.goto(path);
		await look(page, path, found);
	}
	expect(found).toEqual([]);
});

test('a project, a table, a workflow and an app being made', async ({ page }) => {
	const found: string[] = [];
	const it = await shop(page, (table) => [
		{ title: 'Home', path: '', blocks: [{ type: 'text', content: '# Orders' }, { type: 'table', table, title: 'Orders' }] },
		{ title: 'More', path: 'more' }
	]);
	const id = await createWorkflow(page, 'Targets', [
		{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
		{ id: 'b', type: 'core.set', name: 'Shape', params: {}, position: { x: 300, y: 0 } }
	]);
	try {
		const projects = await (await page.request.get(`${it.api}/projects`)).json();
		const list = Array.isArray(projects) ? projects : (projects.items ?? projects.projects);
		await page.goto(`/project/${list[0].id}`);
		await look(page, 'project', found);

		await page.goto(`/data?table=${it.table}`);
		await look(page, 'table', found);

		await page.goto(`/workflow/${id}`);
		await look(page, 'workflow', found);
		await page.getByRole('button', { name: 'Shape' }).last().click();
		await look(page, 'a step', found);

		await page.goto(`/apps/${it.id}/edit`);
		await look(page, 'app', found);
		await page.goto(`/apps/${it.id}`);
		await look(page, 'app as people see it', found);
	} finally {
		await it.remove();
	}
	expect(found).toEqual([]);
});
