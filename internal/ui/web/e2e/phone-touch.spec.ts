import { test, expect, createWorkflow, type Page } from './fixtures';

// Touch gestures on a phone: a finger dragged over a list scrolls that list,
// not what lies behind it.

test.skip(({ isMobile }) => !isMobile, 'phone only');

/** Drags a finger up over the element, as a person scrolling down does
 * (raw touch events: the browser turns them into a scroll, or not). */
async function swipeUp(page: Page, selector: string) {
	await swipe(page, selector, -1);
}

/** Drags a finger down over the element (to see what is above). */
async function swipeDown(page: Page, selector: string) {
	await swipe(page, selector, 1);
}

async function swipe(page: Page, selector: string, dir: 1 | -1) {
	const box = await page.locator(selector).first().boundingBox();
	expect(box, `${selector} is on screen`).toBeTruthy();
	const cdp = await page.context().newCDPSession(page);
	const x = Math.round(box!.x + box!.width / 2);
	let y = Math.round(box!.y + box!.height * (dir < 0 ? 0.8 : 0.2));
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
	for (let i = 0; i < 12; i++) {
		y += dir * Math.max(2, Math.round((box!.height * 0.5) / 12));
		await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y }] });
		await page.waitForTimeout(16);
	}
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

// Bug from a phone: in the step picker the canvas behind moved instead of the list.
test('the step picker list scrolls under a finger', async ({ page }) => {
	const id = await createWorkflow(page, 'Picker scroll', [
		{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Steps' }).click();
	await page.getByRole('button', { name: 'Add step' }).last().click();
	const list = page.locator('[data-slot="command-list"]');
	await expect(list).toBeVisible();
	const before = await list.evaluate((el) => el.scrollTop);
	await swipeUp(page, '[data-slot="command-list"]');
	await expect.poll(() => list.evaluate((el) => el.scrollTop)).toBeGreaterThan(before + 50);
});

// The same picker opened from the canvas view (the "More" menu), with the
// canvas behind it.
test('the step picker scrolls over the canvas, and the canvas stays still', async ({ page }) => {
	const id = await createWorkflow(page, 'Picker over canvas', [
		{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Canvas' }).click();
	const viewport = page.locator('.svelte-flow__viewport');
	const before = await viewport.getAttribute('style');
	await page.getByRole('button', { name: 'More' }).first().click();
	await page.getByRole('menuitem', { name: 'Add step' }).click();
	const list = page.locator('[data-slot="command-list"]');
	await expect(list).toBeVisible();
	await swipeUp(page, '[data-slot="command-list"]');
	await expect.poll(() => list.evaluate((el) => el.scrollTop)).toBeGreaterThan(50);
	expect(await viewport.getAttribute('style')).toBe(before);
});

// Safari on an iPhone gives a drag that the dialog does not use to the page
// behind it. The page's guard cancels those drags (Chrome then sees them as
// cancelled too, which is what this checks) and leaves the list's own scroll.
test('drags the dialog cannot use are cancelled, the list still scrolls', async ({ page }) => {
	const id = await createWorkflow(page, 'Picker guard', [
		{ id: 's', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Canvas' }).click();
	await page.getByRole('button', { name: 'More' }).first().click();
	await page.getByRole('menuitem', { name: 'Add step' }).click();
	await expect(page.locator('[data-slot="command-list"]')).toBeVisible();
	await page.evaluate(() => {
		const w = window as unknown as { cancelled: string[] };
		w.cancelled = [];
		window.addEventListener('touchmove', (e) => {
			const el = e.target as HTMLElement;
			const where = el.closest('[data-slot="picker-tool"]')
				? 'header'
				: el.closest('[data-slot="command-list"]')
					? 'list'
					: 'other';
			w.cancelled.push(`${where}:${e.defaultPrevented}`);
		});
	});
	const cancelled = () =>
		page.evaluate(() => (window as unknown as { cancelled: string[] }).cancelled.splice(0));

	// The row with the tool's name does not scroll up or down: the drag is cancelled.
	await page.getByRole('option', { name: 'Airtable' }).click();
	await swipeUp(page, '[data-slot="picker-tool"]');
	expect(new Set(await cancelled())).toEqual(new Set(['header:true']));
	await page.getByRole('button', { name: 'All steps' }).click();
	// The list at its top, finger going down: nothing to show, cancelled.
	await swipeDown(page, '[data-slot="command-list"]');
	expect(new Set(await cancelled())).toEqual(new Set(['list:true']));
	// Finger going up: the list scrolls.
	await swipeUp(page, '[data-slot="command-list"]');
	expect(await cancelled()).toContain('list:false');
	await expect
		.poll(() => page.locator('[data-slot="command-list"]').evaluate((el) => el.scrollTop))
		.toBeGreaterThan(50);
});

test('the test button of a step is not under the assistant', async ({ page, isMobile }) => {
	test.skip(!isMobile, 'the computer has the button on top');
	const id = await createWorkflow(page, 'Test a step', [
		{ id: 'a', type: 'trigger.manual', name: 'Start', params: {}, position: { x: 0, y: 0 } },
		{ id: 'b', type: 'core.set', name: 'Shape', params: {}, position: { x: 300, y: 0 } }
	]);
	await page.goto(`/workflow/${id}`);
	await page.getByRole('button', { name: 'Shape' }).last().click();
	const button = (await page.getByRole('button', { name: 'Test', exact: true }).boundingBox())!;
	const bubble = (await page.getByRole('button', { name: 'Open the assistant' }).boundingBox())!;
	expect(button.x + button.width).toBeLessThan(bubble.x);
});
