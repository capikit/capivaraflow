import { test, expect } from './fixtures';

// v0.1.44, seen on a phone: the "New workflow" and "New project" buttons sat on
// two rows out of line, and the assistant's box was one line high.
test('the automations page: a box for a long request, tidy buttons', async ({ page, isMobile }) => {
	await page.goto('/');
	const box = page.getByRole('textbox', { name: 'Ask the assistant for an automation' });
	await expect(box).toBeVisible();
	// A text area that keeps several lines.
	expect(await box.evaluate((el) => el.tagName)).toBe('TEXTAREA');
	await box.fill('Every morning at 8\ncheck the status page');
	await expect(box).toHaveValue('Every morning at 8\ncheck the status page');
	expect((await box.boundingBox())!.height).toBeGreaterThanOrEqual(80);
	await expect(page.getByRole('button', { name: 'Build it' })).toBeEnabled();

	// On a touch screen Enter starts a new line instead of sending.
	if (isMobile) {
		await box.press('Enter');
		await expect(page).toHaveURL(/\/$/);
		await expect(box).toHaveValue(/\n$/);
	}

	// "New workflow" shares the filter's row and lines up with it.
	const filter = page.getByRole('group', { name: 'Status' });
	const create = page.getByRole('button', { name: 'New workflow' });
	const f = (await filter.boundingBox())!;
	const c = (await create.boundingBox())!;
	expect(Math.abs(f.y - c.y)).toBeLessThanOrEqual(1);
	expect(c.x + c.width).toBeLessThanOrEqual(page.viewportSize()!.width);

	// "New project" sits by the Projects heading.
	const heading = page.getByRole('heading', { name: 'Projects' });
	const project = page.getByRole('button', { name: 'New project' });
	const h = (await heading.boundingBox())!;
	const p = (await project.boundingBox())!;
	expect(Math.abs(h.y + h.height / 2 - (p.y + p.height / 2))).toBeLessThanOrEqual(6);
});
