import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect, type Page } from './fixtures';

// An assistant that says and does what a test wrote for it.

const H = { 'X-Requested-With': 'capivaraflow' };

export type Turn = { say?: string; call?: string; args?: object; hold?: boolean };

/** Makes the played provider the workspace's. */
export async function provide(page: Page, ws: string, url: string) {
	const r = await page.request.post(`/api/v1/workspaces/${ws}/providers`, {
		headers: H,
		data: { kind: 'openai_compat', name: 'Player', baseUrl: url, defaultModel: 'player' }
	});
	expect(r.ok(), await r.text()).toBeTruthy();
}

/** A provider that plays the turns given, one per request; a held one is
 *  answered when release is called. */
export function played(turns: Turn[]): Promise<{ server: Server; url: string; release: () => void }> {
	let n = 0;
	let release = () => {};
	const held = new Promise<void>((ok) => (release = ok));
	const server = createServer(async (req, res) => {
		if (!req.url!.includes('chat')) {
			res.end(JSON.stringify({ data: [{ id: 'player' }] }));
			return;
		}
		const turn = turns[n++] ?? { say: 'OK' };
		if (turn.hold) await held;
		res.setHeader('content-type', 'text/event-stream');
		const delta = turn.call
			? { tool_calls: [{ index: 0, id: `call-${n}`, type: 'function', function: { name: turn.call, arguments: JSON.stringify(turn.args ?? {}) } }] }
			: { content: turn.say };
		for (const choice of [{ delta, finish_reason: null }, { delta: {}, finish_reason: turn.call ? 'tool_calls' : 'stop' }])
			res.write(`data: ${JSON.stringify({ choices: [choice] })}\n\n`);
		res.end('data: [DONE]\n\n');
	});
	return new Promise((ok) =>
		server.listen(0, '127.0.0.2', () =>
			ok({ server, url: `http://127.0.0.2:${(server.address() as AddressInfo).port}/v1`, release: () => release() })
		)
	);
}
