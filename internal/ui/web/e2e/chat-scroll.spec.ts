import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { test, expect, openDock, type Page } from './fixtures';

const H = { 'X-Requested-With': 'capivaraflow' };

/** A provider that writes a line every few milliseconds until told to end. */
function slowProvider(): Promise<{ server: Server; url: string; end: () => void }> {
	let ended = false;
	const server = createServer((req, res) => {
		if (!req.url!.includes('chat')) {
			res.end(JSON.stringify({ data: [{ id: 'talker' }] }));
			return;
		}
		res.setHeader('content-type', 'text/event-stream');
		let n = 0;
		const say = (delta: object, finish: string | null = null) =>
			res.write(`data: ${JSON.stringify({ choices: [{ delta, finish_reason: finish }] })}\n\n`);
		const timer = setInterval(() => {
			if (!ended && n < 3000) {
				say({ content: `Line ${++n} of a long answer.\n\n` });
				return;
			}
			clearInterval(timer);
			say({}, 'stop');
			res.end('data: [DONE]\n\n');
		}, 15);
		res.on('close', () => clearInterval(timer));
	});
	return new Promise((ok) =>
		server.listen(0, '127.0.0.2', () =>
			ok({ server, url: `http://127.0.0.2:${(server.address() as AddressInfo).port}/v1`, end: () => (ended = true) })
		)
	);
}

/** Moves the conversation the way the device does: a finger or a wheel. */
async function move(page: Page, mobile: boolean, at: { x: number; y: number }, dy: number) {
	if (!mobile) {
		await page.mouse.move(at.x, at.y);
		await page.mouse.wheel(0, dy);
		return;
	}
	const cdp = await page.context().newCDPSession(page);
	const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', y?: number) =>
		cdp.send('Input.dispatchTouchEvent', { type, touchPoints: y === undefined ? [] : [{ x: at.x, y }] });
	await touch('touchStart', at.y);
	const steps = 10;
	for (let i = 1; i <= steps; i++) {
		await touch('touchMove', at.y - (dy * i) / steps);
		await page.waitForTimeout(20);
	}
	await page.waitForTimeout(100); // held still at the end, so it does not glide
	await touch('touchEnd');
}

// While an answer is being written the conversation follows it, until the
// person moves up, even a little: then it stays where they are reading.
test('reading older messages while an answer arrives is not pulled down', async ({ page, isMobile }) => {
	// A workspace of its own: the others' tests count on which providers theirs has.
	const made = await page.request.post('/api/v1/workspaces', { headers: H, data: { name: `Scroll ${Date.now()}` } });
	expect(made.ok(), await made.text()).toBeTruthy();
	const ws = (await made.json()).id;
	await page.addInitScript((id) => localStorage.setItem('capivaraflow.ws', id), ws);
	const ai = await slowProvider();
	const r = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
		headers: H,
		data: { kind: 'openai_compat', name: 'Talker', baseUrl: ai.url, defaultModel: 'talker' }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
	try {
		await page.goto('/infra');
		await openDock(page);
		await page.getByRole('dialog').getByRole('textbox').fill('tell me');
		await page.getByRole('button', { name: 'Send', disabled: false }).click();
		await expect(page.getByText('Line 60 of a long answer.')).toBeAttached({ timeout: 15_000 });

		const line = page.getByText('Line 5 of a long answer.', { exact: true });
		const list = page.locator('.overflow-y-auto').filter({ has: line }).last();
		const box = (await list.boundingBox())!;
		const at = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
		const place = () => list.evaluate((el) => ({ top: el.scrollTop, left: el.scrollHeight - el.scrollTop - el.clientHeight }));
		expect((await place()).left, 'it follows the answer').toBeLessThan(120);

		// A small move up, less than the old 80 px of tolerance.
		await move(page, isMobile, at, -50);
		await page.waitForTimeout(300);
		const a = await place();
		await page.waitForTimeout(700);
		const b = await place();
		expect(Math.abs(b.top - a.top), 'the text stays under the eyes').toBeLessThan(3);
		expect(b.left, 'while more arrives below').toBeGreaterThan(a.left);

		// Further up, and the button brings the newest line back.
		await move(page, isMobile, at, -400);
		await page.waitForTimeout(300);
		expect((await place()).top).toBeLessThan(b.top - 200);
		await page.getByRole('button', { name: 'Go to the newest message' }).click();
		await expect.poll(async () => (await place()).left).toBeLessThan(120);
		await page.waitForTimeout(400);
		expect((await place()).left, 'and it follows again').toBeLessThan(120);
	} finally {
		ai.end();
		ai.server.closeAllConnections();
		ai.server.close();
	}
});
