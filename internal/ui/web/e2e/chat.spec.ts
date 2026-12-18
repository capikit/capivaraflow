import { test, expect, workspace, type Page } from './fixtures';

// A conversation opens at its newest message, follows new ones while the
// person is at the bottom, and offers a button back down when they scrolled
// up to read (the assistant's panel uses the same code: lib/chat).

const H = { 'X-Requested-With': 'capivaraflow' };

async function roomWithMessages(
	page: Page,
	n: number
): Promise<{ id: string; post: (text: string) => Promise<void> }> {
	const ws = await workspace(page);
	const r = await page.request.post(`/api/v1/workspaces/${ws}/rooms`, {
		headers: H,
		data: { name: `Scroll ${Date.now()}`, plainCalls: 'nobody' }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	const body = await r.json();
	const id = (body.room ?? body).id;
	const post = async (text: string) => {
		const m = await page.request.post(`/api/v1/workspaces/${ws}/rooms/${id}/messages`, {
			headers: H,
			data: { text, acknowledge: true }
		});
		expect(m.ok(), await m.text()).toBeTruthy();
	};
	for (let i = 1; i <= n; i++) await post(`Message number ${i}\nwith a second line to take room`);
	return { id, post };
}

const toBottom = (page: Page) => page.getByRole('button', { name: 'Go to the newest message' });

test('a room opens at its newest message and comes back with the button', async ({ page }) => {
	const room = await roomWithMessages(page, 30);
	await page.goto(`/rooms/${room.id}`);
	await expect(page.getByText('Message number 30')).toBeInViewport();
	await expect(toBottom(page)).toHaveCount(0);

	// Scrolling up to read shows the button and is not pulled back down.
	await page.getByText('Message number 30').hover();
	await page.mouse.wheel(0, -3000);
	await expect(toBottom(page)).toBeVisible();
	await expect(page.getByText('Message number 30')).not.toBeInViewport();
	await room.post('Message number 31');
	await expect(page.getByText('Message number 31')).toBeAttached();
	await expect(page.getByText('Message number 31')).not.toBeInViewport();

	await toBottom(page).click();
	await expect(page.getByText('Message number 31')).toBeInViewport();
	await expect(toBottom(page)).toHaveCount(0);

	// At the bottom, a new message stays in view.
	await room.post('Message number 32');
	await expect(page.getByText('Message number 32')).toBeInViewport();
});

test('sending a message while scrolled up goes to the bottom', async ({ page }) => {
	const room = await roomWithMessages(page, 30);
	await page.goto(`/rooms/${room.id}`);
	await expect(page.getByText('Message number 30')).toBeInViewport();
	await page.getByText('Message number 30').hover();
	await page.mouse.wheel(0, -3000);
	await expect(toBottom(page)).toBeVisible();
	await page.getByRole('textbox', { name: 'Message' }).fill('Written by the person');
	await page.getByRole('button', { name: 'Send' }).click();
	await expect(page.getByText('Written by the person')).toBeInViewport();
	await expect(toBottom(page)).toHaveCount(0);
});
